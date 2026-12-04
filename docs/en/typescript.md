---
topic: typescript
title: TypeScript SDK
---

# TypeScript SDK

The `@pinsay/fahis-sdk` package lets a TypeScript or JavaScript program drive a device through Fahis. It starts the `fahis` binary as a child process and talks to it over the Model Context Protocol (MCP). The same tools that an agent uses are available as functions.

The SDK is built from `sdk/typescript` in this repository. It is not published to npm yet: npm publication comes with the release. Until then, install it from a checkout.

The SDK is in Phase 3 and is implemented on the integration branch (not released).

## Starting a client

```ts
import { FahisClient } from "@pinsay/fahis-sdk";

const client = await FahisClient.start();
// ... use the client ...
await client.close();
```

`FahisClient.start(options)` accepts these options:

| Option | Meaning |
|---|---|
| `bin` | The path to the `fahis` binary. Takes precedence over everything else. |
| `args` | More arguments for `fahis mcp`. |
| `cwd` | The working directory of the process. |
| `env` | Extra environment variables for the process. |
| `callTimeoutMs` | The timeout of one call. The default is 180000 ms. |
| `allowVersionMismatch` | Skips the version check. Use it only to debug. |

## Finding the binary

`start` looks for the binary in this order, and uses the first one it finds:

1. The `bin` option.
2. The `FAHIS_BIN` environment variable.
3. The `fahis` binary of the platform package `@pinsay/fahis-<platform>-<arch>`, when that package is installed.
4. `fahis` on the `PATH`.

## Version rule

After it finds the binary, the SDK runs `fahis version --json` and compares the version with its own. They must be equal. The one exception is a development build: an SDK at `0.0.0` accepts a binary whose version starts with `0.0.0-`. Any other difference fails `start` with `PREREQUISITE_MISSING`.

The SDK also checks the MCP protocol version. It needs `2025-11-25`.

## The API

The client has one generic method, `call`. The functions below wrap its tools. Each takes the client as its first argument.

| Function | Tool | What it does |
|---|---|---|
| `startSession(client, input)` | `start_session` | Opens a session on a target. Returns `sessionId`, `capabilities` and the first `snapshot`. |
| `getScreen(client, input)` | `get_screen` | Returns the current snapshot of the screen. |
| `executeBatch(client, input)` | `execute_batch` | Runs a list of actions (`tap`, `fill`, `swipe` and so on) in order. |
| `waitFor(client, input)` | `wait_for` | Waits until a predicate is true, or times out. |
| `assertState(client, input)` | `assert_state` | Checks a predicate against a fresh observation. |
| `pressDpad(client, input)` | `press_dpad` | Sends a remote-control key. |
| `saveTest(client, input)` | `save_test` | Saves the recorded session as a YAML or TypeScript test file. |
| `endSession(client, input)` | `end_session` | Closes the session. |
| `runTest(client, test, options)` | none | Runs an exported TypeScript test through an open client. |

`runTest` is exported from the package. It takes an exported test (see below) and `{ target, appId? }`. It starts its own session, runs every step, runs the cleanup steps, and ends the session. `appId` replaces `$app` in launch and terminate steps; a test that uses `$app` without it fails with `INVALID_INPUT`. Environment variables for secrets go to `FahisClient.start({ env })`.

The input and output types are generated from the tool schemas and exported from the package, so an editor can complete their fields.

## Errors

Every failure is a `FahisError`. It has these fields:

| Field | Meaning |
|---|---|
| `code` | The Fahis error code, such as `ELEMENT_NOT_FOUND` or `PREREQUISITE_MISSING`. |
| `message` | A readable message. |
| `retryable` | Whether the same call may succeed later. |
| `outcome` | `not_started` (the action did not run), `failed`, or `unknown`. |
| `completedCount` | For a batch, how many actions completed. |
| `failedIndex` | For a batch, the index of the action that failed. |
| `snapshotId` | The snapshot the error refers to, when there is one. |

Check `outcome` before retrying a state-changing call: `unknown` means the action may have happened.

## A short example

```ts
import { FahisClient, startSession, executeBatch, endSession } from "@pinsay/fahis-sdk";

const client = await FahisClient.start();
try {
  // "android-phone" is a target name from fahis.config.json.
  const session = await startSession(client, { target: "android-phone" });
  await executeBatch(client, {
    sessionId: session.sessionId,
    actions: [{ op: "tap", target: { selector: { accessibilityId: "login-submit" } } }],
  });
  await endSession(client, { sessionId: session.sessionId });
} finally {
  await client.close();
}
```

## Exporting a test to TypeScript

A test can be exported from a recorded session as a TypeScript file instead of YAML:

```
fahis save SESSION_ID --format typescript --out login.fahis.ts
```

The output must end in `.fahis.ts` and stay inside the project. It is refused if the file exists, unless `--overwrite` is given. The MCP tool `save_test` accepts `format: "typescript"` with a `.fahis.ts` path in the same way.

The exported file has the test as `export const test` and as the default export. Run it with the SDK:

```ts
import { FahisClient, runTest } from "@pinsay/fahis-sdk";
// The exported file; import it the way your project's module settings expect.
import test from "./login.fahis.ts";

const client = await FahisClient.start();
try {
  await runTest(client, test, { target: "android-phone" });
} finally {
  await client.close();
}
```

`runTest` does not expand variables (`${name}`). A test that uses variables must run with `fahis run`. Secrets are sent by the name of an environment variable only: the `fahis` process reads the value from its own environment.

The YAML format is canonical. The TypeScript file is an export of the same test. `fahis run` reads YAML, and the YAML file is the one to review and keep in the repository.

## See also

- [MCP Server](mcp.md) for the tools the SDK wraps.
- [YAML Tests](yaml-tests.md) for the test format that the export mirrors.
- [CLI Reference](cli.md) for `fahis save`.
