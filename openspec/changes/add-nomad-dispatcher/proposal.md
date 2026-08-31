# Change: Add nomad-dispatcher CLI utility

## Why

We need a repeatable way to generate dispatch load against a Nomad cluster:
drive a parameterized job at a controlled frequency and rate, watch the run
progress live, and stop cleanly on `Ctrl-C`. No existing tool in this repo does
this. This change specifies the initial implementation.

## What Changes

- **NEW** `cli-configuration` capability: POSIX-style flags plus
  Nomad-compatible environment variable fallbacks, with validation and
  `--help` / `--version`.
- **NEW** `nomad-connection` capability: build a Nomad API client from the
  provided address / namespace / region / token / TLS settings, verify the
  target job exists and is parameterized, apply per-request timeouts, and retry
  transient failures with bounded backoff.
- **NEW** `job-dispatch` capability: issue `POST /v1/job/{id}/dispatch` calls
  with configured meta and payload, bounded by a max-in-flight concurrency
  limit, recording per-attempt outcome and latency.
- **NEW** `dispatch-rate-control` capability: a ticking scheduler that issues up
  to `rate` dispatches every `interval`, with backpressure when the in-flight
  cap is reached, and optional total-count / run-duration stop conditions.
- **NEW** `progress-tui` capability: a live terminal dashboard (counters,
  rolling throughput, latency percentiles, success rate, recent-events pane,
  error breakdown) that degrades to periodic log lines on a non-TTY and always
  restores terminal state on exit.
- **NEW** `lifecycle` capability: run until interrupted, drain in-flight work
  on `SIGINT`/`SIGTERM` within a grace period, force-exit on a second
  interrupt, print a final summary (human and optional JSON), and set a
  meaningful exit code.

## Impact

- Affected specs: `cli-configuration`, `nomad-connection`, `job-dispatch`,
  `dispatch-rate-control`, `progress-tui`, `lifecycle` (all added).
- Affected code (new): `cmd/nomad-dispatcher/`, `internal/dispatch/`,
  `internal/nomad/`, `internal/ui/`, `internal/stats/`, `go.mod`.
- New dependencies: `github.com/hashicorp/nomad/api`, a TUI library, and
  optionally `spf13/pflag`.
- No changes to existing behaviour (greenfield repo).
