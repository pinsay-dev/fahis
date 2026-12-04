// Hand-written ambient declarations for the few Node members this package uses (no @types/node dependency).
// Internal: index.ts never re-exports these, so consumers do not need this file.

declare module "node:child_process" {
  export type ReadableLike = {
    on(event: "data", listener: (chunk: Uint8Array) => void): unknown;
    on(event: "end" | "close", listener: () => void): unknown;
    on(event: "error", listener: (err: Error) => void): unknown;
  };
  export type WritableLike = {
    write(data: string, cb?: (err?: Error | null) => void): boolean;
    end(): void;
    on(event: "error", listener: (err: Error) => void): unknown;
  };
  export type ChildProcess = {
    readonly stdin: WritableLike;
    readonly stdout: ReadableLike;
    readonly stderr: ReadableLike;
    kill(signal?: string): boolean;
    on(event: "exit", listener: (code: number | null, signal: string | null) => void): unknown;
    on(event: "error", listener: (err: Error) => void): unknown;
  };
  export type SpawnOptions = {
    cwd?: string;
    env?: Record<string, string | undefined>;
    stdio?: string[];
    shell?: boolean;
    windowsHide?: boolean;
  };
  export function spawn(command: string, args: string[], options: SpawnOptions): ChildProcess;
  export type ExecFileOptions = {
    cwd?: string;
    env?: Record<string, string | undefined>;
    timeout?: number;
    encoding?: "utf8";
    windowsHide?: boolean;
  };
  export function execFile(
    file: string,
    args: string[],
    options: ExecFileOptions,
    callback: (err: Error | null, stdout: string, stderr: string) => void,
  ): ChildProcess;
  export function execFileSync(file: string, args: string[], options?: { encoding?: "utf8"; cwd?: string }): string;
}

declare module "node:crypto" {
  export function randomUUID(): string;
}

declare module "node:module" {
  export function createRequire(url: string): { resolve(id: string): string };
}

declare module "node:fs" {
  export function readFileSync(path: string, encoding: "utf8"): string;
  export function writeFileSync(path: string, data: string): void;
  export function mkdtempSync(prefix: string): string;
  export function existsSync(path: string): boolean;
  export function rmSync(path: string, options?: { recursive?: boolean; force?: boolean }): void;
}

declare module "node:os" {
  export function tmpdir(): string;
}

declare module "node:test" {
  export type TestContext = { skip(message?: string): void };
  export type TestOptions = { skip?: boolean | string; timeout?: number };
  export function test(name: string, fn: (t: TestContext) => unknown | Promise<unknown>): Promise<void>;
  export function test(name: string, options: TestOptions, fn: (t: TestContext) => unknown | Promise<unknown>): Promise<void>;
  export default test;
}

declare module "node:assert/strict" {
  type Assert = {
    equal(actual: unknown, expected: unknown, message?: string): void;
    deepEqual(actual: unknown, expected: unknown, message?: string): void;
    notEqual(actual: unknown, expected: unknown, message?: string): void;
    ok(value: unknown, message?: string): asserts value;
    match(value: string, regexp: RegExp, message?: string): void;
    rejects(promiseOrFn: Promise<unknown> | (() => Promise<unknown>), check?: (err: any) => boolean | void): Promise<void>;
    throws(fn: () => unknown, check?: (err: any) => boolean | void): void;
  };
  const assert: Assert;
  export default assert;
}

declare var process: {
  readonly env: Record<string, string | undefined>;
  readonly platform: string;
  readonly arch: string;
  readonly execPath: string;
  cwd(): string;
};
