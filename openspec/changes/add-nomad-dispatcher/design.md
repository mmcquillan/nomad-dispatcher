# Design

## Context

The utility is a single-purpose load driver. The hard parts are (a) keeping the
dispatch schedule steady and honest under backpressure, (b) accurate accounting
across a concurrent worker pool and a signal-driven shutdown, and (c) a UI that
is useful on a terminal but harmless in CI.

## Goals / Non-Goals

**Goals**

- Predictable, documented throughput model: `rate` dispatches every `interval`.
- Accurate live and final accounting, including work in flight at shutdown.
- Works both interactively (TUI) and headless (log lines / JSON summary).
- Small, dependency-light, single static binary.

**Non-Goals**

- Orchestrating or inspecting the dispatched child jobs beyond capturing their
  IDs. No follow-up polling of allocation status.
- Distributed / multi-process coordination. One process, one schedule.
- A general Nomad CLI. Only the dispatch path is in scope.

## Decisions

### Throughput model

Every `--interval` the scheduler attempts to start `--rate` dispatches.
Effective target throughput is `rate / interval` (e.g. `--rate 5
--interval 500ms` → 10 dispatches/sec). This is a *target*; actual throughput is
bounded by `--max-inflight` and by API latency. Chosen over a token-bucket
rate limiter because operators think in "N every T" bursts and the spec asks
specifically for a frequency knob and a rate knob.

### Backpressure

If the worker pool has no free slot when a tick fires, the excess for that tick
is **skipped** and counted (`skipped`), keeping the schedule non-drifting and
the timeline truthful. `--no-skip` switches to blocking (the tick waits for a
slot), which lets throughput sag below target but issues every requested
dispatch eventually.

### Concurrency structure

```
signal ──► context.CancelFunc
scheduler(ticker) ──chan work──► workerpool[N] ──chan result──► aggregator ──► ui
```

- Scheduler owns the ticker and stop conditions.
- Worker pool size = `--max-inflight` (default: derived from rate, min 1).
- Aggregator is the single writer of stats; UI reads a snapshot copy.
- Shutdown: cancel context → scheduler stops enqueuing → workers finish or
  time out on `--drain-timeout` → aggregator flushes → UI tears down → summary.

### TUI library

Prefer `charmbracelet/bubbletea` + `lipgloss`: clean model/update/view split
that is testable headless, good resize handling, active maintenance.
Alternative considered: `rivo/tview` (more widgets out of the box, heavier).
Plain mode does not import the TUI lib path at runtime.

### Retry policy

Retries apply only to transient failures (dial errors, `429`, `5xx`):
exponential backoff `base * 2^n` with full jitter, capped at `--retry-max`
attempts and `--retry-cap` delay. `4xx` other than `429` (e.g. `400` bad meta,
`403` ACL, `404` job gone) are terminal and counted as failures immediately.

### Exit codes

| Code | Meaning                                             |
|------|----------------------------------------------------|
| 0    | Ran and stopped cleanly (Ctrl-C or limit reached)  |
| 1    | Config or startup error (bad flags, job not found) |
| 2    | `--strict` set and at least one dispatch failed    |
| 130  | Forced exit via second interrupt                   |

## Risks / Trade-offs

- **Skip vs block** default (skip) can under-report intended load if the cluster
  is slow; mitigated by showing `skipped` prominently in the UI and summary.
- **Latency reservoir** is sampled (fixed-size) to bound memory on very long
  runs; percentiles are approximate for multi-hour soaks.
- **Nomad API version drift**: pin `hashicorp/nomad/api` and gate the
  parameterized-job check so a schema change fails loudly at startup.

## Open Questions

- Should `--payload` support templating per dispatch (e.g. sequence number
  substitution)? Deferred; `--meta` already carries `${SEQ}` if we add it.
- Should the tool optionally wait for each dispatched job to reach `running`
  before counting success? Out of scope for v1 (non-goal above).
