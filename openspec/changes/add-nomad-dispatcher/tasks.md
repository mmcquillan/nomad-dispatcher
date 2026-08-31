# Implementation Tasks

## 1. Project scaffolding

- [x] 1.1 Initialise `go.mod` (`module github.com/mcquillan/nomad-dispatcher`).
- [x] 1.2 Add `cmd/nomad-dispatcher/main.go` entrypoint.
- [x] 1.3 Add `internal/` packages: `config`, `nomad`, `dispatch`, `stats`, `ui`, `app`.
- [ ] 1.4 Wire `golangci-lint` + `go test` into CI.

## 2. cli-configuration

- [x] 2.1 Define flag set (connection, job, rate/interval, limits, output).
- [x] 2.2 Layer env-var fallbacks (`NOMAD_*` and tool-specific).
- [x] 2.3 Implement precedence: flag > env > default.
- [x] 2.4 Validate: rate > 0, interval parseable & > 0, job non-empty,
      meta entries are `KEY=VALUE`, limits non-negative.
- [x] 2.5 `--help` (grouped usage) and `--version` (version, commit, date).

## 3. nomad-connection

- [x] 3.1 Build the HTTP client from resolved config (address, region, namespace,
      token, TLS files, skip-verify). *(Direct REST client rather than the Nomad
      SDK — see design.md / README.)*
- [x] 3.2 Startup check: read the target job; error if missing, forbidden, or not
      parameterized.
- [x] 3.3 Apply per-request HTTP timeout via context.
- [x] 3.4 Retry wrapper: bounded exponential backoff with jitter on connection
      errors and 5xx / 429; give up after N attempts and surface as a failure.

## 4. job-dispatch

- [x] 4.1 Resolve payload source (inline string, `@file`, or `-` for stdin);
      base64-encode for the API.
- [x] 4.2 Implement `DispatchJob(ctx, jobID, req)` returning
      `{DispatchedJobID, EvalID}` + retries, or error; latency measured by caller.
- [x] 4.3 Bounded worker pool honouring `--max-inflight`.
- [x] 4.4 Emit a result record for every attempt to the aggregator.
- [x] 4.5 Optional `--idempotency-prefix` → `prefix-<seq>` per dispatch.

## 5. dispatch-rate-control

- [x] 5.1 Ticker on `--interval`; each tick enqueue up to `--rate` items.
- [x] 5.2 Backpressure: if the pool is saturated, drop the tick's excess and
      increment a `skipped` counter (or block if `--no-skip`).
- [x] 5.3 Stop conditions: `--count` total dispatches and/or `--duration`
      wall-clock; whichever hits first triggers graceful stop.
- [x] 5.4 Compute and expose effective target throughput = rate / interval.
- [x] 5.5 Non-drifting schedule (align to a `time.Ticker`, no sleep accumulation).

## 6. stats aggregation

- [x] 6.1 Mutex-guarded aggregator folding in result records.
- [x] 6.2 Counters: attempted, succeeded, failed, skipped, in-flight.
- [x] 6.3 Rolling throughput (1s / 10s windows) + average + peak.
- [x] 6.4 Bounded latency reservoir → min / avg / p50 / p95 / max.
- [x] 6.5 Error breakdown keyed by class (timeout, 4xx, 5xx, connection,
      cancelled, other).
- [x] 6.6 Ring buffer of the last N events for the UI.

## 7. progress-tui

- [x] 7.1 TTY detection; select TUI renderer vs plain line logger (also plain when
      `--plain` or stdin was consumed for the payload).
- [x] 7.2 Dashboard layout: header (target/job), config line, counters grid,
      throughput + latency, success rate, recent-events pane, error breakdown,
      footer hint.
- [x] 7.3 Fixed 5 Hz refresh via alternate screen + cursor-home redraw (no
      history scroll); re-reads terminal size each frame for resize.
- [x] 7.4 Plain mode: a progress line every `--log-interval` + a final line.
- [x] 7.5 Terminal restore via deferred `Cleanup()`, also invoked from the signal
      handler before a forced exit.

## 8. lifecycle

- [x] 8.1 Signal handling: `SIGINT` / `SIGTERM` cancels the root context.
- [x] 8.2 Graceful stop: halt scheduler, drain pool within `--drain-timeout`,
      then cancel stragglers (counted `cancelled`).
- [x] 8.3 Second `Ctrl-C` → immediate exit (code 130) after terminal restore.
- [x] 8.4 Final human summary to stdout; `--summary-json` writes JSON.
- [x] 8.5 Exit codes: 0 clean; 1 runtime/config error; 2 with `--strict` when
      any dispatch failed; 130 on forced interrupt.

## 9. Docs & release

- [x] 9.1 `README.md` with usage examples (steady rate, burst, capped run, CI).
- [x] 9.2 `--help` text reviewed against this spec.
- [ ] 9.3 Archive this change to `openspec/specs/` after merge.

## 10. Tests

- [x] 10.1 `config`: precedence, validation, aliases, payload, help/version.
- [x] 10.2 `nomad`: success, retry-then-succeed, retries-exhausted (5xx),
      4xx-not-retried, per-request timeout, parameterized detection,
      payload/meta encoding — via `httptest`.
- [x] 10.3 `dispatch`: count/duration limits, skip vs `--no-skip` backpressure,
      drain completes in-flight, drain-timeout cancels, burst rate, idempotency
      sequencing — with a fake client.
- [x] 10.4 `stats`: counters, success rate, latency percentiles, error
      breakdown, recent-events ordering. `go test -race ./...` clean.
