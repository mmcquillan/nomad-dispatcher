# nomad-dispatcher

A small command-line utility that repeatedly dispatches a Nomad **parameterized
job** through the Nomad HTTP API at a controlled frequency and rate, with a live
terminal UI, until you quit with `Ctrl-C`.

Useful for load testing, soak testing, and demoing dispatch-based workflows.

The behaviour is specified under
[`openspec/`](openspec/changes/add-nomad-dispatcher/).


## Disclaimer

This was wholly produced via Claude (Sonnet 4.6) with the following prompts:

```
Create an openspec style specification for a small command line go utility that invokes a Nomad dispatch job through the Nomad API . The app will have command line options to adjust the frequency and rate in which jobs are dispatched. There will be a terminal UI to show user feedback on how the dispatching progresses. The app will continue until the user quits with control-C.

Implement this in go based on the provided spec
```


## Build

```bash
go build -o nomad-dispatcher ./cmd/nomad-dispatcher
```

No third-party dependencies — standard library only.

## Usage

```bash
nomad-dispatcher --job my-parameterized-job [flags]
```

The tool runs forever until interrupted with `Ctrl-C` unless `--count` or
`--duration` is given. The first `Ctrl-C` stops scheduling and drains in-flight
requests (up to `--drain-timeout`); a second `Ctrl-C` exits immediately.

### Common examples

Steady 10 dispatches/second:

```bash
nomad-dispatcher --job batch-runner --rate 10 --interval 1s
```

Bursts of 5 every 500ms (effective 10/s) with meta and a JSON payload:

```bash
nomad-dispatcher --job batch-runner \
  --rate 5 --interval 500ms \
  --meta env=load --meta owner=me \
  --payload @./payload.json
```

Capped run for CI, machine-readable summary, non-zero exit on any failure:

```bash
nomad-dispatcher --job batch-runner \
  --rate 20 --interval 1s --count 1000 \
  --plain --strict --summary-json ./run.json
```

### Key flags

| Flag | Meaning | Default |
|------|---------|---------|
| `--job`, `-j` | parameterized job ID (required; env `NOMAD_DISPATCH_JOB`) | — |
| `--rate` | dispatches started per interval (env `NOMAD_DISPATCH_RATE`) | `1` |
| `--interval` / `--frequency` | time between bursts (env `NOMAD_DISPATCH_INTERVAL`) | `1s` |
| `--max-inflight` | max concurrent dispatch requests | `--rate` |
| `--no-skip` | block instead of skipping when saturated | off (skip) |
| `--count` / `--duration` | stop conditions | unlimited |
| `--timeout` | per-request timeout | `10s` |
| `--drain-timeout` | grace period for in-flight work on shutdown | `15s` |
| `--retry-max` / `--retry-cap` | transient-failure retry budget | `4` / `30s` |
| `--meta KEY=VALUE` | dispatch meta (repeatable) | — |
| `--payload` | literal string, `@file`, or `-` for stdin | — |
| `--idempotency-prefix` | send idempotency token `PREFIX-<seq>` | — |
| `--plain` | disable the TUI; emit periodic log lines | auto on non-TTY |
| `--summary-json PATH` | also write the final summary as JSON | — |
| `--strict` | exit code 2 if any dispatch failed | off |

Connection flags mirror the standard Nomad environment variables: `--address`
(`NOMAD_ADDR`), `--namespace` (`NOMAD_NAMESPACE`), `--region` (`NOMAD_REGION`),
`--token` (`NOMAD_TOKEN`), `--ca-cert` (`NOMAD_CACERT`), `--client-cert`
(`NOMAD_CLIENT_CERT`), `--client-key` (`NOMAD_CLIENT_KEY`), `--tls-skip-verify`
(`NOMAD_SKIP_VERIFY`). Precedence is flag > environment > default.

Run `nomad-dispatcher --help` for the complete list.

### Exit codes

| Code | Meaning |
|------|---------|
| `0` | ran and stopped cleanly (`Ctrl-C` or a `--count` / `--duration` limit) |
| `1` | configuration or startup error (bad flags, unreachable Nomad, job not dispatchable) |
| `2` | `--strict` set and at least one dispatch failed |
| `130` | forced exit via a second interrupt |

## Layout

| Path | Responsibility |
|------|----------------|
| `cmd/nomad-dispatcher` | entrypoint / flag wiring |
| `internal/config` | flag + env parsing and validation |
| `internal/nomad` | minimal Nomad HTTP client (job read, dispatch, timeout, retry) |
| `internal/dispatch` | ticking scheduler + bounded worker pool + drain |
| `internal/stats` | concurrent metrics aggregation |
| `internal/ui` | terminal dashboard, plain logger, summary |
| `internal/app` | run wiring and signal handling |

## Test

```bash
go test ./...
```

## Note on the Nomad client

The project spec names `github.com/hashicorp/nomad/api`. This implementation
talks to the documented REST endpoints directly (`GET /v1/job/{id}`,
`POST /v1/job/{id}/dispatch`) to keep the tool a dependency-free single binary.
All behaviour contracts from the spec — status-code classification, transient
retry, per-request timeouts, namespace/region/TLS handling — are preserved.
