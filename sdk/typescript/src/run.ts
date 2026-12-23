import { FahisError } from "./errors.js";
import { FahisClient } from "./client.js";
import type { TestCleanupStep, TestDefinition, TestStep } from "./generated.js";
import { assertState, endSession, executeBatch, pressDpad, startSession, waitFor } from "./tools.js";

type AnyStep = TestStep | TestCleanupStep;
type Body = { [key: string]: unknown };

const META = new Set(["id", "description", "optional", "platforms"]);

function opOf(step: AnyStep): string {
  const key = Object.keys(step).find((k) => !META.has(k));
  if (!key) throw new FahisError({ code: "INVALID_INPUT", message: `step ${step.id} has no operation`, outcome: "not_started" });
  return key;
}

function needsVariables(step: AnyStep): boolean {
  return JSON.stringify(step).replaceAll("$${", "").includes("${");
}

/**
 * Deep-copies a body: `$${` becomes `${` at every depth, and `$app` becomes the appId option only in the body's own
 * top-level `appId` (depth 1 is the body's direct keys), never in a nested key such as a launch argument named `appId`.
 */
function prepare(v: unknown, appId: string | undefined, stepId: string, key?: string, depth = 0): unknown {
  if (typeof v === "string") {
    if (key === "appId" && depth === 1 && v === "$app") {
      if (appId === undefined) {
        throw new FahisError({
          code: "INVALID_INPUT",
          message: `step ${stepId} uses $app: pass runTest's appId option`,
          outcome: "not_started",
        });
      }
      return appId;
    }
    return v.replaceAll("$${", "${");
  }
  if (Array.isArray(v)) return v.map((x) => prepare(x, appId, stepId, undefined, depth + 1));
  if (v !== null && typeof v === "object") {
    return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, prepare(x, appId, stepId, k, depth + 1)]));
  }
  return v;
}

async function runStep(
  c: FahisClient,
  sessionId: string,
  test: TestDefinition,
  step: AnyStep,
  appId: string | undefined,
): Promise<void> {
  if (needsVariables(step)) {
    throw new FahisError({ code: "INVALID_INPUT", message: "variables need fahis run", outcome: "not_started" });
  }
  const op = opOf(step);
  const body = prepare((step as unknown as Body)[op] ?? {}, appId, step.id) as Body;
  switch (op) {
    case "measure_response":
    case "measure_layers":
      throw new FahisError({ code: "INVALID_INPUT", message: `${op} needs fahis run`, outcome: "not_started" });
    case "wait":
      await waitFor(c, { sessionId, ...body } as Parameters<typeof waitFor>[1]);
      return;
    case "assert":
      await assertState(c, { sessionId, predicate: body["predicate"] } as Parameters<typeof assertState>[1]);
      return;
    case "press_dpad":
      await pressDpad(c, { sessionId, ...body } as Parameters<typeof pressDpad>[1]);
      return;
    default: {
      if (op === "launch" && body["arguments"] !== null && typeof body["arguments"] === "object") {
        body["arguments"] = Object.fromEntries(
          Object.entries(body["arguments"] as Body).map(([name, value]) => {
            if (value !== null && typeof value === "object" && typeof (value as Body)["secret"] === "string") {
              const secret = (value as Body)["secret"] as string;
              const env = test.secrets?.[secret];
              if (env === undefined) {
                throw new FahisError({
                  code: "INVALID_INPUT",
                  message: `secret ${secret} is not declared in secrets`,
                  outcome: "not_started",
                });
              }
              return [name, { secretEnv: env }];
            }
            return [name, value];
          }),
        );
      }
      const action: Body = { op, ...body };
      if (op === "fill" && typeof body["secret"] === "string") {
        const env = test.secrets?.[body["secret"]];
        if (env === undefined) {
          throw new FahisError({
            code: "INVALID_INPUT",
            message: `secret ${body["secret"]} is not declared in secrets`,
            outcome: "not_started",
          });
        }
        const { secret: _secret, ...rest } = action;
        await executeBatch(c, { sessionId, actions: [{ ...rest, secretEnv: env }] } as Parameters<typeof executeBatch>[1]);
        return;
      }
      await executeBatch(c, { sessionId, actions: [action] } as Parameters<typeof executeBatch>[1]);
    }
  }
}

/**
 * Runs a test (the TypeScript export of a Fahis YAML test) through the tools of an open client.
 * Variables (${name}) are not expanded here: use `fahis run` for tests that use them.
 * `appId` replaces `$app` in launch and terminate steps (without it such a step fails with INVALID_INPUT);
 * an escaped `$${` is sent as `${`.
 * Secrets are sent by environment variable name only; the fahis process reads the value from its own environment.
 */
export async function runTest(
  c: FahisClient,
  test: TestDefinition,
  opts: { target: string; appId?: string },
): Promise<void> {
  const setupLaunch = test.setup?.launch;
  const launch =
    setupLaunch !== null && typeof setupLaunch === "object"
      ? (prepare(setupLaunch, opts.appId, "setup") as typeof setupLaunch)
      : (setupLaunch ?? true);
  const session = await startSession(c, { target: opts.target, launch });
  const sessionId = session.sessionId;
  let failure: unknown;
  const attempt = async (step: AnyStep): Promise<boolean> => {
    try {
      await runStep(c, sessionId, test, step, opts.appId);
      return true;
    } catch (e) {
      failure ??= e instanceof FahisError ? wrapStep(e, step.id) : e;
      return false;
    }
  };
  try {
    for (const step of test.steps) {
      if (!(await attempt(step))) break;
    }
    for (const step of test.finally ?? []) await attempt(step);
  } finally {
    try {
      await endSession(c, { sessionId });
    } catch (e) {
      failure ??= e;
    }
  }
  if (failure) throw failure;
}

function wrapStep(e: FahisError, id: string): FahisError {
  return new FahisError({
    code: e.code,
    message: `step ${id}: ${e.message}`,
    retryable: e.retryable,
    outcome: e.outcome,
    ...(e.completedCount !== undefined ? { completedCount: e.completedCount } : {}),
    ...(e.failedIndex !== undefined ? { failedIndex: e.failedIndex } : {}),
    ...(e.snapshotId !== undefined ? { snapshotId: e.snapshotId } : {}),
  });
}
