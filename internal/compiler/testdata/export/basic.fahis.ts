// Exported by fahis from a recorded session. The YAML test format is canonical; this file is a TypeScript export.
// Run it with @pinsay/fahis-sdk: runTest(client, test, { target: "<name>" }).
import type { TestDefinition } from "@pinsay/fahis-sdk";

export const test = {
  schemaVersion: 1,
  name: "basic",
  status: "validated",
  platforms: ["android"],
  app: {
    android: "dev.pinsay.fahis.demo",
  },
  secrets: {
    fahis_demo_password: "FAHIS_DEMO_PASSWORD",
  },
  setup: {
    reset: "none",
    launch: true,
  },
  steps: [
    {
      id: "step-001",
      tap: {
        target: {
          selector: {
            accessibilityId: "open-login",
          },
        },
      },
    },
    {
      id: "step-002",
      fill: {
        target: {
          selector: {
            accessibilityId: "password",
          },
        },
        secret: "fahis_demo_password",
        replace: true,
        inputMode: "auto",
      },
    },
    {
      id: "step-003",
      tap: {
        target: {
          selector: {
            role: "button",
            text: {
              value: "تسجيل الدخول",
              match: "ar-search",
            },
          },
        },
      },
    },
    {
      id: "step-004",
      wait: {
        predicate: {
          kind: "visible",
          selector: {
            accessibilityId: "home-title",
          },
        },
        timeoutMs: 5000,
        pollMs: 100,
        stableForMs: 300,
      },
    },
    {
      id: "step-005",
      assert: {
        predicate: {
          kind: "text",
          selector: {
            accessibilityId: "home-title",
          },
          expected: "مرحبًا",
          match: "exact",
        },
      },
    },
  ],
  fingerprints: {
    "step-001": {
      accessibilityId: "open-login",
      role: "button",
      match: "exact",
      order: 1,
      bounds: [0.1, 0.1, 0.9, 0.2],
    },
    "step-002": {
      accessibilityId: "password",
      role: "input",
      match: "exact",
      order: 2,
      bounds: [0.1, 0.3, 0.9, 0.35],
      redacted: true,
    },
    "step-003": {
      role: "button",
      text: "تسجيل الدخول",
      match: "ar-search",
      order: 3,
      bounds: [0.1, 0.4, 0.9, 0.47],
    },
  },
} satisfies TestDefinition;

export default test;
