// Exported by fahis from a recorded session. The YAML test format is canonical; this file is a TypeScript export.
// Run it with @pinsay/fahis-sdk: runTest(client, test, { target: "<name>" }).
import type { TestDefinition } from "@pinsay/fahis-sdk";

export const test = {
  schemaVersion: 1,
  name: "draft",
  status: "draft",
  platforms: ["android"],
  app: {
    android: "dev.pinsay.fahis.demo",
  },
  secrets: {
    unresolved_1: "FAHIS_UNRESOLVED_1",
  },
  setup: {
    reset: "none",
    launch: true,
  },
  steps: [
    {
      id: "step-001",
      fill: {
        target: {
          selector: {
            accessibilityId: "password",
          },
        },
        secret: "unresolved_1",
        replace: true,
        inputMode: "auto",
      },
    },
    {
      id: "step-002",
      assert: {
        predicate: {
          kind: "exists",
          selector: {
            accessibilityId: "home-title",
          },
        },
      },
    },
  ],
  fingerprints: {
    "step-001": {
      accessibilityId: "password",
      role: "input",
      match: "exact",
      order: 3,
      bounds: [0.1, 0.3, 0.9, 0.35],
      redacted: true,
    },
  },
} satisfies TestDefinition;

export default test;
