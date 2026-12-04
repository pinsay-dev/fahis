import type { Capabilities, Snapshot } from "./generated.js";

export { FahisClient, SDK_VERSION } from "./client.js";
export type { ClientOptions } from "./client.js";
export { FahisError } from "./errors.js";
export { resolveBinary, compatible } from "./binary.js";
export { startSession, getScreen, executeBatch, waitFor, assertState, pressDpad, saveTest, endSession } from "./tools.js";
export { runTest } from "./run.js";
export type Session = {
  readonly sessionId: string;
  readonly capabilities: Capabilities;
  readonly snapshot: Snapshot;
};
export * from "./generated.js";
