#!/usr/bin/env node
// A fake `fahis` for the SDK tests: speaks enough MCP over stdio. Behavior comes from FAKE_MODE
// (ok, error-envelope, jsonrpc-error, exit, slow, bad-protocol); FAKE_LOG is a file that receives every request.
import { appendFileSync } from "node:fs";
import { createInterface } from "node:readline";

const mode = process.env.FAKE_MODE ?? "ok";
const log = (entry) => {
  if (process.env.FAKE_LOG) appendFileSync(process.env.FAKE_LOG, JSON.stringify(entry) + "\n");
};

if (process.argv[2] === "version") {
  process.stdout.write(JSON.stringify({ version: process.env.FAKE_VERSION ?? "0.0.0-dev" }) + "\n");
  process.exit(0);
}

log({ argv: process.argv.slice(2) });
const send = (msg) => process.stdout.write(JSON.stringify(msg) + "\n");
const envelope = (id, env) =>
  send({ jsonrpc: "2.0", id, result: { structuredContent: env, content: [{ type: "text", text: JSON.stringify(env) }] } });

const rl = createInterface({ input: process.stdin });
rl.on("close", () => process.exit(0));
rl.on("line", (line) => {
  const msg = JSON.parse(line);
  log(msg);
  if (msg.method === "initialize") {
    if (mode === "no-init") return;
    send({
      jsonrpc: "2.0",
      id: msg.id,
      result: {
        protocolVersion: mode === "bad-protocol" ? "1999-01-01" : "2025-11-25",
        capabilities: { tools: {} },
        serverInfo: { name: "fake", version: "0" },
      },
    });
    return;
  }
  if (msg.method !== "tools/call") return;
  const { name } = msg.params;
  if (mode === "jsonrpc-error") {
    send({ jsonrpc: "2.0", id: msg.id, error: { code: -32602, message: "bad params" } });
  } else if (mode === "exit") {
    process.stderr.write("boom: the fake crashed\n");
    process.exit(3);
  } else if (mode === "slow") {
    setTimeout(() => envelope(msg.id, { ok: true, data: {} }), 5000);
  } else if (mode === "error-envelope" || process.env.FAKE_FAIL_TOOL === name) {
    envelope(msg.id, {
      ok: false,
      error: { code: "ELEMENT_NOT_FOUND", message: "no such element", retryable: true, outcome: "failed", failedIndex: 2, completedCount: 1, snapshotId: "snap_9" },
    });
  } else if (name === "start_session") {
    envelope(msg.id, { ok: true, data: { sessionId: "sess-1", capabilities: {}, snapshot: {} } });
  } else if (name === "end_session") {
    envelope(msg.id, { ok: true, data: { closed: true, warnings: [] } });
  } else {
    envelope(msg.id, { ok: true, data: { echoed: name } });
  }
});
