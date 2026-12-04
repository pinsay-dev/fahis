import { spawn, execFile, type ChildProcess } from "node:child_process";
import { createRequire } from "node:module";
import { compatible, resolveBinary } from "./binary.js";
import { FahisError, driverError } from "./errors.js";
import type { ToolMap, ToolName } from "./generated.js";

export const SDK_VERSION = "0.0.0";

const PROTOCOL_VERSION = "2025-11-25";
const MAX_LINE_BYTES = 64 * 1024 * 1024;
const STDERR_TAIL_BYTES = 2048;
const CLOSE_GRACE_MS = 5000;

export type ClientOptions = {
  bin?: string;
  args?: string[];
  cwd?: string;
  env?: Record<string, string>;
  callTimeoutMs?: number;
  allowVersionMismatch?: boolean;
};

type Pending = { resolve: (v: unknown) => void; reject: (e: FahisError) => void };

type Json = { [key: string]: unknown };

function binVersion(bin: string, opts: ClientOptions): Promise<string> {
  return new Promise((resolve, reject) => {
    execFile(
      bin,
      ["version", "--json"],
      { timeout: 10000, encoding: "utf8", windowsHide: true, cwd: opts.cwd, env: { ...process.env, ...opts.env } },
      (err, stdout) => {
        if (err) {
          reject(
            new FahisError({
              code: "PREREQUISITE_MISSING",
              message: `could not run "${bin} version --json": ${err.message}`,
              outcome: "not_started",
            }),
          );
          return;
        }
        try {
          const v = (JSON.parse(stdout) as Json)["version"];
          if (typeof v !== "string") throw new Error("no version field");
          resolve(v);
        } catch (e) {
          reject(
            new FahisError({
              code: "PREREQUISITE_MISSING",
              message: `"${bin} version --json" printed no version: ${(e as Error).message}`,
              outcome: "not_started",
            }),
          );
        }
      },
    );
  });
}

/** A fahis mcp child process spoken to over newline-delimited JSON-RPC on stdio. */
export class FahisClient {
  readonly #child: ChildProcess;
  readonly #callTimeoutMs: number;
  readonly #pending = new Map<number, Pending>();
  readonly #decoder = new TextDecoder();
  #buffer = "";
  #stderr = "";
  #nextId = 1;
  #failure: FahisError | undefined;
  #exited = false;
  #queue: Promise<unknown> = Promise.resolve();
  readonly #exitWaiters: (() => void)[] = [];

  private constructor(child: ChildProcess, callTimeoutMs: number) {
    this.#child = child;
    this.#callTimeoutMs = callTimeoutMs;
    child.stdout.on("data", (chunk) => this.#onData(chunk));
    child.stderr.on("data", (chunk) => {
      this.#stderr = (this.#stderr + new TextDecoder().decode(chunk)).slice(-STDERR_TAIL_BYTES);
    });
    child.stdin.on("error", () => {});
    child.stdout.on("error", () => {});
    child.stderr.on("error", () => {});
    child.on("error", (err) => this.#fail(driverError(`could not run fahis: ${err.message}`, this.#stderr)));
    child.on("exit", (code, signal) => {
      this.#exited = true;
      this.#fail(driverError(`fahis exited (code ${code}, signal ${signal})`, this.#stderr));
      for (const w of this.#exitWaiters.splice(0)) w();
    });
  }

  /** Spawns fahis mcp, runs the initialize handshake and checks the binary version. */
  static async start(opts: ClientOptions = {}): Promise<FahisClient> {
    const bin = resolveBinary({
      ...(opts.bin !== undefined ? { bin: opts.bin } : {}),
      env: { ...process.env, ...opts.env },
      platform: process.platform,
      arch: process.arch,
      resolve: (id) => createRequire(import.meta.url).resolve(id),
    });
    const version = await binVersion(bin, opts);
    if (!opts.allowVersionMismatch && !compatible(SDK_VERSION, version)) {
      throw new FahisError({
        code: "PREREQUISITE_MISSING",
        message: `fahis ${version} is not compatible with @pinsay/fahis-sdk ${SDK_VERSION}`,
        outcome: "not_started",
      });
    }
    const child = spawn(bin, ["mcp", ...(opts.args ?? [])], {
      ...(opts.cwd !== undefined ? { cwd: opts.cwd } : {}),
      env: { ...process.env, ...opts.env },
      stdio: ["pipe", "pipe", "pipe"],
      shell: false,
      windowsHide: true,
    });
    const client = new FahisClient(child, opts.callTimeoutMs ?? 180000);
    try {
      const init = (await client.#request("initialize", {
        protocolVersion: PROTOCOL_VERSION,
        capabilities: {},
        clientInfo: { name: "fahis-sdk", version: SDK_VERSION },
      }, opts.callTimeoutMs ?? 180000)) as Json;
      if (init["protocolVersion"] !== PROTOCOL_VERSION) {
        throw new FahisError({
          code: "UNSUPPORTED_CAPABILITY",
          message: `fahis speaks MCP ${String(init["protocolVersion"])}, the SDK needs ${PROTOCOL_VERSION}`,
          outcome: "not_started",
        });
      }
      client.#send({ jsonrpc: "2.0", method: "notifications/initialized" });
    } catch (e) {
      await client.close();
      throw e;
    }
    return client;
  }

  /** Calls one tool and returns its data, or throws the FahisError of its error envelope. */
  call<N extends ToolName>(name: N, input: ToolMap[N]["input"]): Promise<ToolMap[N]["data"]> {
    const run = this.#queue.then(() => this.#callNow(name, input));
    this.#queue = run.catch(() => undefined);
    return run as Promise<ToolMap[N]["data"]>;
  }

  async #callNow(name: string, input: unknown): Promise<never> {
    const res = (await this.#request("tools/call", { name, arguments: input }, this.#callTimeoutMs)) as Json;
    let envelope: unknown = res["structuredContent"];
    if (envelope === undefined) {
      const content = res["content"];
      const text = Array.isArray(content) ? (content[0] as Json | undefined)?.["text"] : undefined;
      try {
        envelope = JSON.parse(String(text));
      } catch {
        throw driverError(`fahis returned an unreadable result for ${name}`, this.#stderr);
      }
    }
    const env = envelope as Json | null;
    if (env && env["ok"] === true) return env["data"] as never;
    if (env && env["ok"] === false && typeof env["error"] === "object" && env["error"] !== null) {
      const e = env["error"] as Json;
      throw new FahisError({
        code: String(e["code"]),
        message: String(e["message"]),
        retryable: e["retryable"] === true,
        outcome: (e["outcome"] as "not_started" | "failed" | "unknown" | undefined) ?? "unknown",
        ...(typeof e["completedCount"] === "number" ? { completedCount: e["completedCount"] } : {}),
        ...(typeof e["failedIndex"] === "number" ? { failedIndex: e["failedIndex"] } : {}),
        ...(typeof e["snapshotId"] === "string" ? { snapshotId: e["snapshotId"] } : {}),
      });
    }
    throw driverError(`fahis returned no envelope for ${name}`, this.#stderr);
  }

  /** Ends stdin, waits 5 seconds for the child to exit, then sends SIGTERM. */
  async close(): Promise<void> {
    if (this.#exited) return;
    const exited = new Promise<void>((resolve) => this.#exitWaiters.push(resolve));
    try {
      this.#child.stdin.end();
    } catch {
      // already closed
    }
    let timer: ReturnType<typeof setTimeout> | undefined;
    const timedOut = new Promise<boolean>((resolve) => {
      timer = setTimeout(() => resolve(true), CLOSE_GRACE_MS);
    });
    const late = await Promise.race([exited.then(() => false), timedOut]);
    clearTimeout(timer);
    if (late) {
      this.#child.kill("SIGTERM");
      await exited;
    }
  }

  #send(msg: Json): void {
    this.#child.stdin.write(JSON.stringify(msg) + "\n");
  }

  #request(method: string, params: unknown, timeoutMs?: number): Promise<unknown> {
    if (this.#failure) return Promise.reject(this.#failure);
    const id = this.#nextId++;
    return new Promise((resolve, reject) => {
      let timer: ReturnType<typeof setTimeout> | undefined;
      const done = <T>(fn: (v: T) => void) => (v: T) => {
        clearTimeout(timer);
        this.#pending.delete(id);
        fn(v);
      };
      this.#pending.set(id, { resolve: done(resolve), reject: done(reject) });
      if (timeoutMs !== undefined) {
        timer = setTimeout(() => {
          const p = this.#pending.get(id);
          p?.reject(driverError(`${method} timed out after ${timeoutMs} ms`, this.#stderr));
        }, timeoutMs);
      }
      this.#send({ jsonrpc: "2.0", id, method, params: params as Json });
    });
  }

  #fail(err: FahisError): void {
    if (!this.#failure) this.#failure = err;
    for (const p of [...this.#pending.values()]) p.reject(this.#failure);
  }

  #onData(chunk: Uint8Array): void {
    this.#buffer += this.#decoder.decode(chunk, { stream: true });
    let nl: number;
    while ((nl = this.#buffer.indexOf("\n")) >= 0) {
      const line = this.#buffer.slice(0, nl).trim();
      this.#buffer = this.#buffer.slice(nl + 1);
      if (line) this.#onLine(line);
    }
    if (this.#buffer.length > MAX_LINE_BYTES) {
      this.#fail(driverError("fahis wrote a line over 64 MiB", this.#stderr));
      this.#child.kill("SIGTERM");
    }
  }

  #onLine(line: string): void {
    let msg: Json;
    try {
      msg = JSON.parse(line) as Json;
    } catch {
      this.#fail(driverError(`fahis wrote output that is not JSON: ${line.slice(0, 200)}`, this.#stderr));
      return;
    }
    // Notifications and requests from the server carry a method: ignored.
    if (typeof msg["method"] === "string" || typeof msg["id"] !== "number") return;
    const p = this.#pending.get(msg["id"]);
    if (!p) return;
    if (msg["error"] !== undefined) {
      const e = msg["error"] as Json;
      p.reject(driverError(`JSON-RPC error ${String(e["code"])}: ${String(e["message"])}`, this.#stderr));
      return;
    }
    p.resolve(msg["result"]);
  }
}
