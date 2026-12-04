---
topic: scheduling
title: Scheduling and Resources
---

# Scheduling and Resources

`fahis run` admits test units through a resource scheduler. The scheduler decides how many units run at the same time, using the memory and CPU the host reports. It is implemented on the integration branch (Phase 3, not released).

In this release the runner only uses devices and sessions that already exist. It never starts virtual devices (emulators or simulators) for a run, so the `androidEmulatorMiB` and `appleSimulatorMiB` values below are not used by `fahis run` yet.

## Units

A unit is one test on one target, written `<test path>@<target>`. `fahis run` builds the units in run order: each test, in discovery order, against each selected target, in order.

Two units that use the same device never run at the same time. A device is identified by its name, or by `worker/device` when the target names a worker. While a unit holds a device, the other units on that device wait.

## Slots

`--workers auto|N` sets the maximum number of units that run at once. The default is `auto`. The number of slots is the smallest of four limits:

| Limit | How it is computed |
|---|---|
| `memory` | (available memory minus `resources.reserveHostMiB`) divided by `resources.existingSessionMiB`, rounded down |
| `cpu` | Effective logical CPUs, including cgroup CPU limits when the host is inside a cgroup |
| `device capacity` | The number of distinct devices among the units |
| `requested workers` | The `N` of `--workers N`. Not counted when the value is `auto` |

Two rules then override the result:

- If the host telemetry is unavailable, slots are `1`.
- If less than 3 GiB (3072 MiB) of memory is available, slots are `1`.

Slots are never less than `1`. When a requested `N` is larger than the computed slots, the run records the cap as a decision and uses the computed value.

The `--workers` flag wins over `resources.workers` in the configuration. When the flag is not given, the configuration value is used, and the default is `auto`.

## Admission and memory pressure

- Units are admitted in the order they wait. The scheduler starts the earliest waiting unit that can run now.
- Each running unit reserves `resources.existingSessionMiB` (256 MiB by default). A unit is admitted when a slot and its device are free and the free memory covers its reservation. If no unit is running, a unit on an existing device is admitted even when memory is below its reservation, so a run never stalls with nothing active.
- When the free memory is too low, admission **pauses**, and the run records a `paused` decision. The scheduler samples again on every release of a unit and on a short timer while paused.
- Pressure only pauses admission. It never cancels a test that is already running.
- `--fail-fast` stops the admission of new tests after the first test that does not pass. Tests that are already running finish. Units that never started are reported as skipped.
- Results keep the original unit order, whatever order the tests finish in.

## Configuration

The `resources` object of `fahis.config.json` has these keys. The schema is `schemas/config.v1.schema.json`.

| Key | Type | Default | Meaning |
|---|---|---|---|
| `workers` | `"auto"` or `1` to `64` | `"auto"` | Default concurrency. The `--workers` flag overrides it. |
| `reserveHostMiB` | integer, 0 or more | `2048` | Memory kept free for the host before any unit is admitted. |
| `existingSessionMiB` | integer, 0 or more | `256` | Memory reserved for one unit on an existing device. |
| `androidEmulatorMiB` | integer, 0 or more | `2560` | Reservation for a new Android emulator. Not used by `fahis run` in this release. |
| `appleSimulatorMiB` | integer, 0 or more | `2048` | Reservation for a new Apple simulator. Not used by `fahis run` in this release. |

```json fahis-config
{
  "schemaVersion": 1,
  "resources": {
    "workers": "auto",
    "reserveHostMiB": 2048,
    "existingSessionMiB": 256
  }
}
```

Example run with a fixed concurrency and fail-fast:

```
fahis run tests/ --workers 2 --fail-fast
```

## The scheduling record

Every run writes a `scheduling` object into its `run.json`:

- `workers`: `"auto"`, or the requested number as a string.
- `slots`: the computed number of slots.
- `telemetry`: the planning sample. It holds `known`, `memTotalMiB`, `memAvailableMiB`, `logicalCpus`, the cgroup fields when present, and `sources`, the places the values came from.
- `decisions`: the ordered list of decisions. Each has `seq`, `unit` (when it concerns a unit), `action`, `reason`, `reserveMiB`, `budgetMiB`, `activeMiB`, `active`, `slots` and `sources`.

The `action` values are:

| Action | Meaning |
|---|---|
| `plan` | The slot count and the limit that set it. |
| `capped` | The requested workers were larger than the slots. |
| `admitted` | A unit started, with the memory it reserved. |
| `paused` | Admission waits for free memory. |
| `released` | A unit ended and freed its device and reservation. |
| `refused` | A new virtual device could not be admitted. This does not happen in this release, because the runner starts no virtual devices. |

Read the `decisions` list to see why a run ran at a given concurrency or waited.

## See also

- [CLI Reference](cli.md) for the `run` flags.
- [Configuration](configuration.md) for the full configuration file.
