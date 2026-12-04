export type ResolveOptions = {
  bin?: string;
  env: Record<string, string | undefined>;
  platform: string;
  arch: string;
  resolve: (id: string) => string;
};

// The platform packages of @pinsay/fahis, keyed as the wrapper keys them.
const PLATFORMS: Record<string, string> = {
  "darwin-arm64": "@pinsay/fahis-darwin-arm64",
  "darwin-x64": "@pinsay/fahis-darwin-x64",
  "linux-arm64": "@pinsay/fahis-linux-arm64",
  "linux-x64": "@pinsay/fahis-linux-x64",
  "win32-arm64": "@pinsay/fahis-win32-arm64",
  "win32-x64": "@pinsay/fahis-win32-x64",
};

/** Finds the fahis binary: explicit bin, FAHIS_BIN, the platform package, then "fahis" on PATH. */
export function resolveBinary(opts: ResolveOptions): string {
  if (opts.bin) return opts.bin;
  const fromEnv = opts.env["FAHIS_BIN"];
  if (fromEnv) return fromEnv;
  const pkg = PLATFORMS[`${opts.platform}-${opts.arch}`];
  if (pkg) {
    const exe = opts.platform === "win32" ? "fahis.exe" : "fahis";
    try {
      return opts.resolve(`${pkg}/bin/${exe}`);
    } catch {
      // not installed: fall through to PATH
    }
  }
  return "fahis";
}

/** The SDK is pinned to the binary: equal versions, or a 0.0.0 SDK with a 0.0.0-* development build. */
export function compatible(sdk: string, bin: string): boolean {
  return sdk === bin || (sdk === "0.0.0" && bin.startsWith("0.0.0-"));
}
