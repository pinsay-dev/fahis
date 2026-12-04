import test from "node:test";
import assert from "node:assert/strict";
import { compatible, resolveBinary } from "../src/binary.js";

const resolveOk = (id: string): string => `/resolved/${id}`;
const resolveFail = (): string => {
  throw new Error("not found");
};
const base = { env: {}, platform: "linux", arch: "x64", resolve: resolveOk };

test("resolution order: bin, FAHIS_BIN, platform package, PATH", () => {
  assert.equal(resolveBinary({ ...base, bin: "/x/fahis", env: { FAHIS_BIN: "/y/fahis" } }), "/x/fahis");
  assert.equal(resolveBinary({ ...base, env: { FAHIS_BIN: "/y/fahis" } }), "/y/fahis");
  assert.equal(resolveBinary(base), "/resolved/@pinsay/fahis-linux-x64/bin/fahis");
  assert.equal(resolveBinary({ ...base, resolve: resolveFail }), "fahis");
  assert.equal(resolveBinary({ ...base, platform: "freebsd", resolve: resolveOk }), "fahis");
});

test("every platform key maps to its package", () => {
  for (const [platform, arch] of [
    ["darwin", "arm64"], ["darwin", "x64"], ["linux", "arm64"], ["linux", "x64"], ["win32", "arm64"], ["win32", "x64"],
  ] as const) {
    const exe = platform === "win32" ? "fahis.exe" : "fahis";
    assert.equal(resolveBinary({ ...base, platform, arch }), `/resolved/@pinsay/fahis-${platform}-${arch}/bin/${exe}`);
  }
});

test("compatible: equal, or a 0.0.0 SDK with a 0.0.0-* dev build", () => {
  assert.equal(compatible("1.2.3", "1.2.3"), true);
  assert.equal(compatible("1.2.3", "1.2.4"), false);
  assert.equal(compatible("0.0.0", "0.0.0-dev"), true);
  assert.equal(compatible("0.0.0", "0.0.1"), false);
  assert.equal(compatible("1.0.0", "0.0.0-dev"), false);
});
