---
topic: workers
title: Remote Workers
---

# Remote Workers

## 1. What a Worker Is

A worker is a macOS or Linux host that owns devices. `fahis worker serve` runs on that host. A controller on any operating system can run tests on it with `fahis run`, list its devices with `fahis devices --worker`, and check the connection with `fahis worker check`.

Raw screen data stays on the worker. The worker matches and redacts what it observes locally, and only redacted results leave it: the distilled, paged MCP tool results that the worker policy allows.

Workers use mutual TLS (mTLS). Both sides present certificates from one certificate authority (CA) that you control. There is no mode without client certificates, and no unauthenticated development bypass.

## 2. Certificates

You need:

- one CA that you control;
- one server certificate for the worker's host name, on the worker;
- one client certificate per controller, on that controller. Its CommonName is the client's name in the policy file.

These commands use plain OpenSSL 1.1.1 or later and no other tools. Run them on a trusted machine and keep `ca-key.pem` off worker and controller hosts.

```sh
umask 077

# 1. Certificate authority
openssl ecparam -name prime256v1 -genkey -noout -out ca-key.pem
openssl req -x509 -new -key ca-key.pem -sha256 -days 365 \
  -subj "/CN=Fahis Worker CA" \
  -addext "basicConstraints=critical,CA:TRUE" \
  -addext "keyUsage=critical,keyCertSign,cRLSign" \
  -out ca.pem

# 2. Server certificate for the worker host name (subjectAltName must match the controller's url host)
openssl ecparam -name prime256v1 -genkey -noout -out server-key.pem
openssl req -new -key server-key.pem -subj "/CN=mac-ci.example" -out server.csr
printf 'subjectAltName=DNS:mac-ci.example\nextendedKeyUsage=serverAuth\n' > server.ext
openssl x509 -req -in server.csr -CA ca.pem -CAkey ca-key.pem -CAcreateserial \
  -sha256 -days 365 -extfile server.ext -out server.pem

# 3. Client certificate for one controller (CommonName = the client name in the policy)
openssl ecparam -name prime256v1 -genkey -noout -out client-key.pem
openssl req -new -key client-key.pem -subj "/CN=ci-linux-01" -out client.csr
printf 'extendedKeyUsage=clientAuth\n' > client.ext
openssl x509 -req -in client.csr -CA ca.pem -CAkey ca-key.pem -CAcreateserial \
  -sha256 -days 365 -extfile client.ext -out client.pem

# Private keys are readable only by their owner
chmod 600 ca-key.pem server-key.pem client-key.pem
```

If the worker is reached by an IP address, use `subjectAltName=IP:192.0.2.10` in `server.ext` instead of the DNS entry.

Copy only what each host needs. The worker gets `ca.pem`, `server.pem` and `server-key.pem`. Each controller gets `ca.pem`, its own `client.pem` and `client-key.pem`. Keep every private key at mode 600.

To get the value for a policy client's `sha256` field, hash the DER encoding of its certificate:

```sh
openssl x509 -in client.pem -outform DER | openssl dgst -sha256 | awk '{print $NF}'
```

## 3. Policy File

The worker reads its policy from the file passed with `--policy`. The file is JSON, decoded strictly (unknown fields fail), and limited to 64 KiB. One policy covers every listed client in version 1.

```json
{
  "schemaVersion": 1,
  "clients": [
    {
      "commonName": "ci-linux-01",
      "sha256": "9f2c0d6e1b7a4c5d8e3f0a1b2c3d4e5f60718293a4b5c6d7e8f901234567890a"
    }
  ],
  "devices": [
    { "id": "emulator-5554", "platform": "android" }
  ],
  "allowedApps": ["dev.pinsay.fahis.demo"],
  "allowedSecretEnv": ["FAHIS_DEMO_PASSWORD"],
  "operations": [
    "get_screen",
    "get_screen_diff",
    "execute_batch",
    "press_dpad",
    "wait_for",
    "assert_state",
    "get_focused_element",
    "capture_screenshot"
  ],
  "maxSessions": 1,
  "maxArtifactBytes": 268435456,
  "maxDeadlineMs": 120000,
  "screenshots": "off",
  "video": false,
  "sensitiveIds": ["password", "national_id"],
  "sensitiveLabels": []
}
```

| Field | Required | Default | Meaning |
|---|---|---|---|
| `schemaVersion` | Yes | none | Must be `1`. |
| `clients` | Yes | none | Client identities allowed to connect. Each entry has `commonName` and an optional `sha256`. A certificate that verifies but is not listed gets `POLICY_DENIED` (HTTP 403) on every route. When `sha256` is set, the DER certificate must also hash to it. |
| `devices` | Yes | none | Devices this worker exposes, each as `{id, platform}`. Only these appear in `GET /v1/devices` and only these can be targeted. |
| `allowedApps` | Yes | none | Application IDs that sessions may open. Each one also becomes a worker target. |
| `allowedSecretEnv` | No | empty (no secrets) | Environment variable names whose values the worker may read for `secretEnv`. |
| `operations` | Yes | none | Command tools that clients may call. A command for a tool not listed here gets `POLICY_DENIED`. The names are listed under [Limits in This Version](#8-limits-in-this-version). |
| `maxSessions` | No | `1` | Integer from 1 to 4. The effective limit is the lowest of this value, `--max-sessions`, and the MCP server's own limit. A session beyond it gets `RESOURCE_LIMIT`. |
| `maxArtifactBytes` | No | `268435456` (256 MiB) | Largest accepted app upload in bytes. At most `2147483648` (2 GiB). |
| `maxDeadlineMs` | No | `120000` | Integer from 1000 to 3600000. The upper bound on a command's deadline. Longer requests are clamped to it. |
| `screenshots` | No | `off` | `off`, `masked` or `explicit`. Controls whether screenshots may leave the worker. |
| `video` | No | `false` | Must be `false`. Video is not supported on workers in this version. |
| `sensitiveIds` | No | not set | Element IDs whose values are redacted before results leave the worker. |
| `sensitiveLabels` | No | not set | Element labels whose values are redacted before results leave the worker. |

**Effective permission is the intersection of the worker policy and the controller config.** Both sides check every request:

- The worker enforces its policy: devices, apps, operations, secret environment names, screenshots, sizes and deadlines.
- The controller enforces its own configuration before it sends anything: the target's app must be in the controller's `allowedApps`, and every `secretEnv` name must be in the controller's `allowedSecretEnv`.

A request goes through only when both sides allow it.

## 4. Starting a Worker

```sh
fahis worker serve --listen 0.0.0.0:7443 \
  --tls-cert server.pem --tls-key server-key.pem \
  --client-ca ca.pem --policy worker-policy.json
```

`--tls-cert`, `--tls-key`, `--client-ca` and `--policy` are all required. The command refuses to start without them. There is no mode without client certificates.

The worker builds its targets from the policy: for each device and each allowed app, it creates a target with that device's platform and ID and that app. The worker therefore needs no `targets` section in its own configuration. `--max-sessions` lowers the session limit further (see the [CLI Reference](cli.md)).

## 5. Controller Configuration

On the controller, add the worker under `workers` and point a target at it with `worker`:

```json
{
  "schemaVersion": 1,
  "targets": {
    "android-remote": {
      "platform": "android",
      "worker": "mac-ci",
      "device": "emulator-5554",
      "app": "dev.pinsay.fahis.demo"
    }
  },
  "workers": {
    "mac-ci": {
      "url": "https://mac-ci.example:7443",
      "caFile": ".fahis/certs/ca.pem",
      "certFile": ".fahis/certs/client.pem",
      "keyFile": ".fahis/certs/client-key.pem"
    }
  },
  "allowedApps": ["dev.pinsay.fahis.demo"]
}
```

The target's `device` and `app` must match an entry in the worker policy. See [Configuration](configuration.md#workers) for every worker field.

Then check the connection, list the devices, and run a test:

```sh
fahis worker check mac-ci
fahis devices --worker mac-ci
fahis run --target android-remote tests/
```

`fahis worker check` verifies the TLS handshake, the client identity, and that the clocks differ by no more than 5 seconds.

## 6. Secrets

A `fill` step with `secretEnv` names a variable. The value is read on the worker, from the worker process's own environment, and only for names in the worker policy's `allowedSecretEnv`. The controller also requires the name to be in its own `allowedSecretEnv`.

Controllers never send secret values. A controller does not need the variable set in its own environment for worker targets. Set the variable on the worker host instead.

## 7. Leases

A session's lease is renewed by heartbeats. Clients send a heartbeat every 15 seconds. A lease expires 60 seconds after its last renewal.

When a lease expires, the worker:

- closes the session, so later commands and heartbeats get `SESSION_NOT_FOUND`;
- cancels in-flight commands where possible;
- removes the session's files.

Closing a session with `DELETE` runs the same cleanup. Closing is idempotent for the owning client.

## 8. Limits in This Version

Remote workers in this release have these limits:

- **No MCP sessions on worker targets.** `start_session` on a worker target returns `UNAVAILABLE_FEATURE` (exit code `3`). To drive an app with an AI agent, run `fahis mcp` on the worker host itself.
- **No app installation or device start through a worker.** `fahis app install|launch|stop --target` with a worker target and `fahis device start|stop --worker` return `UNAVAILABLE_FEATURE` (exit code `3`) with a message naming the alternative. Run the command on the worker host itself instead.
- **No visual baselines and no `setup.reset: clear_data` on worker targets.** Remote capabilities report screenshots as unsupported, and `clear_data` is not available.
- **Uploads are limited.** The worker accepts an upload only when it is an APK whose package is an allowed app. It stores the APK but does not install it yet.
- **Operations.** A command's `tool` must be one of `get_screen`, `get_screen_diff`, `execute_batch`, `press_dpad`, `wait_for`, `assert_state`, `get_focused_element` or `capture_screenshot`, and also listed in the policy's `operations`. A command's `args` must not contain `sessionId` or `requestId`; the worker sets them. `start_session`, `end_session` and `save_test` are not commands.

Worker targets also report the `app_reset` and `app_install` capabilities as unsupported, so a test that requires them is refused before it starts.

## 9. Error Codes

| Code | Exit code | When you see it |
|---|---|---|
| `POLICY_DENIED` | `5` | The worker policy or the controller configuration does not allow the client, device, app, operation or secret name. An unlisted client gets it with HTTP 403. |
| `SESSION_NOT_FOUND` | `4` | The session is unknown or its lease expired. Heartbeats and commands get HTTP 404 after the lease has expired, so open a new session. |
| `RESOURCE_LIMIT` | `4` | The worker is at its session limit. No session was opened (HTTP 429). |
| `WORKER_ERROR` | `4` | The connection failed, the TLS handshake failed, or the clocks differ by more than 5 seconds. |

When you see `WORKER_ERROR`, run `fahis worker check` first.
