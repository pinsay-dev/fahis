import test from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { FahisClient, FahisError, runTest, type TestDefinition, type TestStep } from "../src/index.js";

const FAKE = process.cwd() + "/test/fake-mcp.mjs";

async function withClient(env: Record<string, string>, fn: (c: FahisClient, calls: () => { name: string; args: any }[]) => Promise<void>) {
  const log = mkdtempSync(tmpdir() + "/fahis-sdk-") + "/log.jsonl";
  const c = await FahisClient.start({ bin: FAKE, env: { ...env, FAKE_LOG: log } });
  const calls = () =>
    readFileSync(log, "utf8").trim().split("\n").map((l) => JSON.parse(l)).filter((e) => e.method === "tools/call")
      .map((e) => ({ name: e.params.name as string, args: e.params.arguments }));
  try {
    await fn(c, calls);
  } finally {
    await c.close();
  }
}

const sel = { selector: { accessibilityId: "x" } };
const pred = { kind: "exists", selector: { accessibilityId: "x" } } as const;
const base = { schemaVersion: 1 as const, name: "t", status: "validated" as const, platforms: ["android" as const], app: { android: "a.b" } };

test("runTest maps each op to the right tool", async () => {
  const t = {
    ...base,
    steps: [
      { id: "s1", tap: { target: sel } },
      { id: "s2", wait: { predicate: pred, timeoutMs: 1000, stableForMs: 100 } },
      { id: "s3", assert: { predicate: pred } },
      { id: "s4", press_dpad: { key: "DOWN", repeat: 2 } },
      { id: "s5", launch: { appId: "a.b" } },
    ],
  } satisfies TestDefinition;
  await withClient({}, async (c, calls) => {
    await runTest(c, t, { target: "phone" });
    const got = calls();
    assert.deepEqual(got.map((x) => x.name), ["start_session", "execute_batch", "wait_for", "assert_state", "press_dpad", "execute_batch", "end_session"]);
    assert.equal(got[0]?.args.target, "phone");
    assert.equal(got[0]?.args.launch, true);
    assert.deepEqual(got[1]?.args.actions, [{ op: "tap", target: sel }]);
    assert.equal(got[1]?.args.sessionId, "sess-1");
    assert.deepEqual(got[2]?.args, { sessionId: "sess-1", predicate: pred, timeoutMs: 1000, stableForMs: 100 });
    assert.deepEqual(got[3]?.args, { sessionId: "sess-1", predicate: pred });
    assert.equal(got[4]?.args.key, "DOWN");
    assert.deepEqual(got[5]?.args.actions, [{ op: "launch", appId: "a.b" }]);
  });
});

test("a secret fill sends secretEnv and the value never appears", async () => {
  const t = {
    ...base,
    secrets: { pw: "FAHIS_TEST_PW" },
    steps: [{ id: "s1", fill: { target: sel, secret: "pw", replace: true } }],
  } satisfies TestDefinition;
  await withClient({ FAHIS_TEST_PW: "hunter2-value" }, async (c, calls) => {
    await runTest(c, t, { target: "phone" });
    const fill = calls().find((x) => x.name === "execute_batch");
    assert.deepEqual(fill?.args.actions, [{ op: "fill", target: sel, replace: true, secretEnv: "FAHIS_TEST_PW" }]);
    assert.ok(!JSON.stringify(calls()).includes("hunter2-value"));
  });
});

test("variables are refused with INVALID_INPUT, but an escaped $${ is literal", async () => {
  const withVar = { ...base, steps: [{ id: "s1", fill: { target: sel, text: "${user}" } }] } satisfies TestDefinition;
  await withClient({}, async (c, calls) => {
    await assert.rejects(runTest(c, withVar, { target: "phone" }), (e) => {
      assert.ok(e instanceof FahisError);
      assert.equal(e.code, "INVALID_INPUT");
      assert.match(e.message, /variables need fahis run/);
      assert.match(e.message, /s1/);
      return true;
    });
    assert.equal(calls().at(-1)?.name, "end_session");
  });
  const escaped = { ...base, steps: [{ id: "s1", fill: { target: sel, text: "cost $${5}" } }] } satisfies TestDefinition;
  await withClient({}, async (c) => {
    await runTest(c, escaped, { target: "phone" });
  });
});

test("measure_response and measure_layers need fahis run", async () => {
  const cases: [string, TestStep][] = [
    ["measure_response", { id: "m1", measure_response: { keys: ["RIGHT"], limitMs: 100 } }],
    ["measure_layers", { id: "m1", measure_layers: { maxLayers: 40 } }],
  ];
  for (const [op, step] of cases) {
    const t: TestDefinition = { ...base, steps: [step] };
    await withClient({}, async (c, calls) => {
      await assert.rejects(runTest(c, t, { target: "phone" }), (e) => {
        assert.ok(e instanceof FahisError);
        assert.equal(e.code, "INVALID_INPUT");
        assert.equal(e.outcome, "not_started");
        assert.match(e.message, new RegExp(`${op} needs fahis run`));
        return true;
      });
      assert.equal(calls().at(-1)?.name, "end_session");
    });
  }
});

test("finally steps and endSession run after a failing step, and the error names the step", async () => {
  const t = {
    ...base,
    steps: [
      { id: "s1", tap: { target: sel } },
      { id: "s2", assert: { predicate: pred } },
      { id: "s3", tap: { target: sel } },
    ],
    finally: [{ id: "f1", terminate: { appId: "a.b" } }],
  } satisfies TestDefinition;
  await withClient({ FAKE_FAIL_TOOL: "assert_state" }, async (c, calls) => {
    await assert.rejects(runTest(c, t, { target: "phone" }), (e) => {
      assert.ok(e instanceof FahisError);
      assert.equal(e.code, "ELEMENT_NOT_FOUND");
      assert.match(e.message, /step s2/);
      return true;
    });
    assert.deepEqual(calls().map((x) => x.name), ["start_session", "execute_batch", "assert_state", "execute_batch", "end_session"]);
    assert.deepEqual(calls()[3]?.args.actions, [{ op: "terminate", appId: "a.b" }]);
  });
});

test("$app in a launch step becomes the appId option", async () => {
  const t = { ...base, steps: [{ id: "s1", launch: { appId: "$app" } }] } satisfies TestDefinition;
  await withClient({}, async (c, calls) => {
    await runTest(c, t, { target: "phone", appId: "dev.x" });
    assert.deepEqual(calls().find((x) => x.name === "execute_batch")?.args.actions, [{ op: "launch", appId: "dev.x" }]);
  });
});

test("$app without the appId option fails with INVALID_INPUT and sends no action", async () => {
  const t = { ...base, steps: [{ id: "s1", launch: { appId: "$app" } }] } satisfies TestDefinition;
  await withClient({}, async (c, calls) => {
    await assert.rejects(runTest(c, t, { target: "phone" }), (e) => {
      assert.ok(e instanceof FahisError);
      assert.equal(e.code, "INVALID_INPUT");
      assert.match(e.message, /s1/);
      return true;
    });
    assert.equal(calls().filter((x) => x.name === "execute_batch").length, 0);
  });
});

test("launch argument secrets are sent as secretEnv and other values pass unchanged", async () => {
  const t = {
    ...base,
    secrets: { tok: "TOKEN_ENV" },
    steps: [{ id: "s1", launch: { appId: "a.b", arguments: { n: 42, f: true, s: "x", token: { secret: "tok" } } } }],
  } as unknown as TestDefinition;
  await withClient({ TOKEN_ENV: "tok-value" }, async (c, calls) => {
    await runTest(c, t, { target: "phone" });
    assert.deepEqual(calls().find((x) => x.name === "execute_batch")?.args.actions, [
      { op: "launch", appId: "a.b", arguments: { n: 42, f: true, s: "x", token: { secretEnv: "TOKEN_ENV" } } },
    ]);
    assert.ok(!JSON.stringify(calls()).includes("tok-value"));
  });
});

test("an undeclared launch argument secret fails with INVALID_INPUT and sends no action", async () => {
  const t = {
    ...base,
    steps: [{ id: "s1", launch: { appId: "a.b", arguments: { token: { secret: "tok" } } } }],
  } as unknown as TestDefinition;
  await withClient({}, async (c, calls) => {
    await assert.rejects(runTest(c, t, { target: "phone" }), (e) => {
      assert.ok(e instanceof FahisError);
      assert.equal(e.code, "INVALID_INPUT");
      assert.match(e.message, /secret tok is not declared in secrets/);
      return true;
    });
    assert.equal(calls().filter((x) => x.name === "execute_batch").length, 0);
  });
});

test("$app is replaced only in the launch body's own appId, never in an argument named appId", async () => {
  const t = {
    ...base,
    steps: [{ id: "s1", launch: { appId: "$app", arguments: { appId: "$app" } } }],
  } as unknown as TestDefinition;
  await withClient({}, async (c, calls) => {
    await runTest(c, t, { target: "phone", appId: "a.b" });
    assert.deepEqual(calls().find((x) => x.name === "execute_batch")?.args.actions, [
      { op: "launch", appId: "a.b", arguments: { appId: "$app" } },
    ]);
  });
  await withClient({}, async (c, calls) => {
    await assert.rejects(runTest(c, t, { target: "phone" }), (e) => {
      assert.ok(e instanceof FahisError);
      assert.equal(e.code, "INVALID_INPUT");
      assert.match(e.message, /s1/);
      return true;
    });
    assert.equal(calls().filter((x) => x.name === "execute_batch").length, 0);
  });
  const literal = {
    ...base,
    steps: [{ id: "s1", launch: { appId: "a.b", arguments: { appId: "$app" } } }],
  } as unknown as TestDefinition;
  await withClient({}, async (c, calls) => {
    await runTest(c, literal, { target: "phone" });
    assert.deepEqual(calls().find((x) => x.name === "execute_batch")?.args.actions, [
      { op: "launch", appId: "a.b", arguments: { appId: "$app" } },
    ]);
  });
});

test("an escaped $${ is sent as ${", async () => {
  const t = { ...base, steps: [{ id: "s1", fill: { target: sel, text: "a$${b}" } }] } satisfies TestDefinition;
  await withClient({}, async (c, calls) => {
    await runTest(c, t, { target: "phone" });
    assert.equal(calls().find((x) => x.name === "execute_batch")?.args.actions[0].text, "a${b}");
  });
});
