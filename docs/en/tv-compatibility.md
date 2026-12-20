---
topic: tv-compatibility
title: TV Compatibility
---

# TV Compatibility

This table shows the status of the two TV paths in Phase 5: Samsung Tizen and LG webOS. For the setup steps see [TV Setup](tv-setup.md),
and for the meaning of each status see [Release Policy](release-policy.md).

## Table by vendor

| Item | Samsung Tizen | LG webOS |
|---|---|---|
| Target TV OS | Tizen 7.0 | webOS TV 6.0 (SPEC §5.5) |
| Host tools | `sdb` and `tizen` from Tizen Studio CLI; the lock entry `tizen-studio-cli` records 6.1 as the baseline (unqualified: the TV Extension build is not recorded). Fahis has version-probe functions, but connections and reports do not record tool versions yet (pending integration work). `tizen.bat` on Windows is not qualified | `@webos-tools/cli` 3.2.6: `ares-install`, `ares-launch`, `ares-inspect`, `ares-setup-device`, `ares-device`. On Windows, `.cmd` shims run through Node and the package's JavaScript entry point (not yet run on Windows) |
| Status | Unqualified on hardware (D49) | Unqualified on hardware (D49). webOS automation is not available: the stock 3.2.6 inspector tunnel listens on all network interfaces, so Fahis refuses it (`PolicyDenied`) until a loopback-bound transport is qualified |
| What is tested | Fake-CLI tests for `sdb` and `tizen` commands, `.wgt` parsing, and session tests | Fake-CLI tests for tool commands, recorded `--help` and `--version` output from 3.2.6, recorded `ares-setup-device --list` table, refusal of the inspector tunnel (`PolicyDenied`), and `.ipk` parsing |
| BACK key | `XF86Back` (10009) | `GoBack` (461) |
| Browser test | `demo-web` in headless Chrome over CDP when `FAHIS_CHROME` is set | `demo-web` in headless Chrome over CDP when `FAHIS_CHROME` is set |

Neither path has been run on a real TV or vendor tool. The fake-CLI tests check how Fahis behaves when the tools run;
they do not check how the tools themselves behave.

In this version `fahis run` and MCP sessions refuse Tizen targets (`UNSUPPORTED_CAPABILITY`: `platform tizen is not
supported yet`); `fahis app install|launch|stop` on a Tizen target and `fahis device start --platform tizen` fail with
`UNAVAILABLE_FEATURE`, and `fahis devices --platform tizen` lists no devices, with a note that it is not available in
this version. Only `fahis doctor --platform tizen` uses the Tizen code. The driver and browser tests above are Fahis's
own Go tests, not runs of `fahis run` or MCP.

## Capabilities as Fahis detects them

Fahis runs real tests against the web app (SPEC §5.6) and does not rely on the system version alone. The table below
describes the result the probe returns in the code. It is shared by both vendors.

| Capability | Result when the feature is present | Note |
|---|---|---|
| `tree` | Supported | Needs `Runtime.evaluate`; unsupported when it is missing |
| `dom` | Supported | Needs `Runtime.evaluate` |
| `focus` | Supported | Needs `Runtime.evaluate` |
| `layout_direction` | Supported | Needs `Runtime.evaluate` |
| `fill` | Supported | Editing field values through the DOM |
| `unicode_input` | Limited | DOM value editing only; no full keyboard simulation |
| `dpad` | Supported | Needs `Input.dispatchKeyEvent` and a configured BACK key; limited when BACK is not configured |
| `screenshot` | Supported | Needs `Page.captureScreenshot` |
| `tap` and `long_press` | Unsupported | Touch is not supported on TV web |
| `physical_swipe` and `logical_navigation` | Unsupported | Swipes and navigation by swiping are not supported |
| `video` | Unsupported | Not available on TV web |
| `app_install` and `app_reset` | Unsupported | App lifecycle is handled by the vendor tool |

## Coverage limits

- Native overlays, system UI, and TV system dialogs are never covered, by tests or by this description.
- HOME is not supported on TV web.
- The table describes the code and its tests. It is not proof of a run on a device. Physical TVs stay unqualified until the tests run on them.
