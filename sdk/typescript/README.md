# @pinsay/fahis-sdk

TypeScript SDK for Fahis. It starts a `fahis mcp` child process and drives it over stdio (JSON-RPC, MCP 2025-11-25),
with types generated from the MCP schemas. No runtime dependencies.

```ts
import { FahisClient, startSession, getScreen, endSession } from "@pinsay/fahis-sdk";

const client = await FahisClient.start();
try {
  const session = await startSession(client, { target: "phone", launch: true });
  const screen = await getScreen(client, { sessionId: session.sessionId });
  await endSession(client, { sessionId: session.sessionId });
} finally {
  await client.close();
}
```

The binary is found from `bin`, then `FAHIS_BIN`, then the `@pinsay/fahis-<platform>-<arch>` package, then `fahis` on
PATH. Its version must equal the SDK's version unless `allowVersionMismatch` is set.

Tests exported with `fahis save --format typescript` (a `.fahis.ts` file) run with
`runTest(client, test, { target: "phone" })`. The YAML test format stays canonical; `${var}` variables need
`fahis run`.

See the Fahis documentation in `docs/` of the repository.
