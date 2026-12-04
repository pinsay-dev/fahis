import test from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { FahisClient, FahisError, SDK_VERSION, startSession, getScreen, type ClientOptions } from "../src/index.js";

const FAKE = process.cwd() + "/test/fake-mcp.mjs";

function logPath(): string {
  return mkdtempSync(tmpdir() + "/fahis-sdk-") + "/log.jsonl";
}
function readLog(path: string): Record<string, any>[] {
  return readFileSync(path, "utf8").trim().split("\n").map((l) => JSON.parse(l));
}
function opts(env: Record<string, string>, extra: Partial<ClientOptions> = {}): ClientOptions {
  return { bin: FAKE, env, ...extra };
}

test("handshake sends protocol 2025-11-25 and notifications/initialized; ok envelope returns data", async () => {
  const log = logPath();
  const c = await FahisClient.start(opts({ FAKE_LOG: log }, { args: ["--target", "phone"] }));
  const data = await c.call("get_screen", { sessionId: "sess-1" });
  assert.deepEqual(data, { echoed: "get_screen" });
  await c.close();
  const entries = readLog(log);
  assert.deepEqual(entries[0]?.["argv"], ["mcp", "--target", "phone"]);
  const init = entries.find((e) => e["method"] === "initialize");
  assert.equal(init?.["params"].protocolVersion, "2025-11-25");
  assert.equal(init?.["params"].clientInfo.name, "fahis-sdk");
  assert.equal(init?.["id"], 1);
  assert.ok(entries.some((e) => e["method"] === "notifications/initialized"));
});

test("error envelope becomes a FahisError with its fields", async () => {
  const c = await FahisClient.start(opts({ FAKE_MODE: "error-envelope" }));
  await assert.rejects(c.call("get_screen", { sessionId: "s" }), (e) => {
    assert.ok(e instanceof FahisError);
    assert.equal(e.code, "ELEMENT_NOT_FOUND");
    assert.equal(e.retryable, true);
    assert.equal(e.outcome, "failed");
    assert.equal(e.failedIndex, 2);
    assert.equal(e.completedCount, 1);
    assert.equal(e.snapshotId, "snap_9");
    return true;
  });
  await c.close();
});

test("JSON-RPC error is a DRIVER_ERROR with unknown outcome", async () => {
  const c = await FahisClient.start(opts({ FAKE_MODE: "jsonrpc-error" }));
  await assert.rejects(c.call("get_screen", { sessionId: "s" }), (e) => {
    assert.ok(e instanceof FahisError);
    assert.equal(e.code, "DRIVER_ERROR");
    assert.equal(e.outcome, "unknown");
    assert.equal(e.retryable, false);
    assert.match(e.message, /bad params/);
    return true;
  });
  await c.close();
});

test("the child exiting rejects the call and carries its stderr", async () => {
  const c = await FahisClient.start(opts({ FAKE_MODE: "exit" }));
  await assert.rejects(c.call("get_screen", { sessionId: "s" }), (e) => {
    assert.ok(e instanceof FahisError);
    assert.equal(e.code, "DRIVER_ERROR");
    assert.equal(e.outcome, "unknown");
    assert.match(e.message, /boom/);
    return true;
  });
  await c.close();
});

test("a call that outlasts callTimeoutMs is a DRIVER_ERROR", async () => {
  const c = await FahisClient.start(opts({ FAKE_MODE: "slow" }, { callTimeoutMs: 1500 }));
  await assert.rejects(c.call("get_screen", { sessionId: "s" }), (e) => {
    assert.ok(e instanceof FahisError);
    assert.equal(e.code, "DRIVER_ERROR");
    assert.equal(e.outcome, "unknown");
    assert.match(e.message, /timed out/);
    return true;
  });
  await c.close();
});

test("a server speaking another protocol version is UNSUPPORTED_CAPABILITY", async () => {
  await assert.rejects(FahisClient.start(opts({ FAKE_MODE: "bad-protocol" })), (e) => {
    assert.ok(e instanceof FahisError);
    assert.equal(e.code, "UNSUPPORTED_CAPABILITY");
    return true;
  });
});

test("a binary of another version is PREREQUISITE_MISSING unless allowVersionMismatch", async () => {
  await assert.rejects(FahisClient.start(opts({ FAKE_VERSION: "9.9.9" })), (e) => {
    assert.ok(e instanceof FahisError);
    assert.equal(e.code, "PREREQUISITE_MISSING");
    assert.equal(e.message, `fahis 9.9.9 is not compatible with @pinsay/fahis-sdk ${SDK_VERSION}`);
    return true;
  });
  const c = await FahisClient.start(opts({ FAKE_VERSION: "9.9.9" }, { allowVersionMismatch: true }));
  await c.close();
});

test("a generated requestId is a UUID and an explicit one is kept", async () => {
  const log = logPath();
  const c = await FahisClient.start(opts({ FAKE_LOG: log }));
  await startSession(c, { target: "phone" });
  await startSession(c, { target: "phone", requestId: "my-request" });
  await getScreen(c, { sessionId: "sess-1" });
  await c.close();
  const calls = readLog(log).filter((e) => e["method"] === "tools/call" && e["params"].name === "start_session");
  assert.match(calls[0]?.["params"].arguments.requestId, /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
  assert.equal(calls[1]?.["params"].arguments.requestId, "my-request");
});

test("SDK_VERSION equals package.json version", () => {
  const pkg = JSON.parse(readFileSync(process.cwd() + "/package.json", "utf8")) as { version: string };
  assert.equal(SDK_VERSION, pkg.version);
});

test("start resolves the binary from opts.env FAHIS_BIN", async () => {
  const c = await FahisClient.start({ env: { FAHIS_BIN: FAKE } });
  assert.deepEqual(await c.call("get_screen", { sessionId: "s" }), { echoed: "get_screen" });
  await c.close();
});

test("start rejects within the call timeout when initialize is never answered", async () => {
  const t0 = Date.now();
  await assert.rejects(FahisClient.start(opts({ FAKE_MODE: "no-init" }, { callTimeoutMs: 200 })));
  assert.ok(Date.now() - t0 < 4000);
});
