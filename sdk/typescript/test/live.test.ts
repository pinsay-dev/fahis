// Live test against an emulator. Skipped unless FAHIS_E2E_SERIAL is set; it refuses emulator-5554 (the owner's own
// device) and any AVD outside the Fahis allowlist (tests/e2e/avd_allowlist.go).
import test from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { FahisClient, assertState, endSession, getScreen, startSession, waitFor } from "../src/index.js";

const serial = process.env["FAHIS_E2E_SERIAL"];
const DEMO = "dev.pinsay.fahis.demo.nativeapp";
const ALLOWED = ["Medium_Phone_API_37.0", "fahis-api-34"];

test("live: session against the native demo", { skip: serial ? false : "FAHIS_E2E_SERIAL is not set" }, async () => {
  assert.ok(serial);
  assert.notEqual(serial, "emulator-5554", "emulator-5554 is the owner's own device: never run a live test on it");
  const avd = execFileSync("adb", ["-s", serial, "emu", "avd", "name"], { encoding: "utf8" }).replaceAll("\r", "").split("\n")[0]?.trim() ?? "";
  assert.ok(ALLOWED.includes(avd), `AVD ${JSON.stringify(avd)} is not in the allowlist ${ALLOWED.join(",")}`);
  const packages = execFileSync("adb", ["-s", serial, "shell", "pm", "list", "packages", DEMO], { encoding: "utf8" });
  assert.ok(packages.includes(DEMO), `the demo app ${DEMO} must be installed on ${serial} first`);

  const root = process.cwd() + "/../..";
  const tmp = mkdtempSync(tmpdir() + "/fahis-sdk-live-");
  execFileSync("go", ["build", "-o", tmp + "/fahis", "./cmd/fahis"], { cwd: root });
  writeFileSync(
    tmp + "/fahis.config.json",
    JSON.stringify(
      { schemaVersion: 1, targets: { demo: { platform: "android", device: serial, app: DEMO } }, allowedApps: [DEMO] },
      null,
      2,
    ),
  );
  const c = await FahisClient.start({ bin: tmp + "/fahis", cwd: tmp, env: { FAHIS_BIN: tmp + "/fahis" } });
  try {
    const s = await startSession(c, { target: "demo", launch: true });
    const screen = await getScreen(c, { sessionId: s.sessionId });
    assert.ok(screen.elements.length > 0);
    const first = screen.elements.find((e) => e.accessibilityId !== undefined);
    assert.ok(first?.accessibilityId, "the demo screen has an element with an accessibility id");
    const id = first.accessibilityId;
    const predicate = { kind: "visible", selector: { accessibilityId: id } } as const;
    await waitFor(c, { sessionId: s.sessionId, predicate, timeoutMs: 10000 });
    await assertState(c, { sessionId: s.sessionId, predicate });
    await endSession(c, { sessionId: s.sessionId });
  } finally {
    await c.close();
  }
});
