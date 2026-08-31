# lifecycle

## ADDED Requirements

### Requirement: Run until interrupted

In the absence of `--count` or `--duration`, the utility SHALL keep dispatching
indefinitely and SHALL only stop in response to an operating-system interrupt
(`SIGINT` from `Ctrl-C`) or `SIGTERM`.

#### Scenario: Idle-free continuous run

- **WHEN** the utility has been running for an extended period with no limits set
- **THEN** it is still issuing dispatches at the configured rate
- **AND** it has not exited on its own

### Requirement: Graceful shutdown

On the first `SIGINT` or `SIGTERM` the utility SHALL stop the scheduler
immediately, stop accepting new work, allow in-flight dispatches to complete
for up to `--drain-timeout`, then tear down the UI and print the final summary.

#### Scenario: Ctrl-C with work in flight

- **WHEN** the user presses `Ctrl-C` while 6 dispatches are in flight
- **THEN** no new dispatches are started
- **AND** the utility waits up to `--drain-timeout` for those 6 to finish
- **AND** their outcomes are included in the final counters

#### Scenario: Drain timeout exceeded

- **WHEN** in-flight dispatches do not all finish within `--drain-timeout`
- **THEN** their contexts are cancelled
- **AND** the still-unfinished attempts are counted as failures classified `cancelled`
- **AND** the summary is still printed

### Requirement: Forced exit on second interrupt

If a second `SIGINT` arrives before graceful shutdown completes, the utility
SHALL exit immediately with code 130 after restoring the terminal, without
waiting for in-flight work or printing the full summary.

#### Scenario: Double Ctrl-C

- **WHEN** the user presses `Ctrl-C` twice in quick succession
- **THEN** the process exits with code 130
- **AND** the terminal is left in a usable state

### Requirement: Final summary

On graceful shutdown the utility SHALL write a human-readable summary to stdout
containing: total attempted, succeeded, failed, skipped; overall success rate;
run duration; average and peak throughput; latency min/avg/p50/p95/max; and the
error breakdown by failure class. When `--summary-json PATH` is set, the same
data SHALL also be written to `PATH` as JSON.

#### Scenario: Human summary printed

- **WHEN** the run ends via `Ctrl-C` or a limit
- **THEN** a summary block with the fields above is printed to stdout

#### Scenario: JSON summary requested

- **WHEN** `--summary-json ./run.json` is set and the run ends
- **THEN** `./run.json` contains a JSON object with the same metrics
- **AND** it is valid JSON parseable without the human summary text

### Requirement: Exit codes

The process exit code SHALL communicate the outcome:

| Code | Condition |
|------|-----------|
| `0` | Ran and stopped cleanly (interrupt or limit reached); `--strict` not violated |
| `1` | Configuration or startup error (invalid flags, unreachable Nomad, job not dispatchable) |
| `2` | `--strict` set and at least one dispatch failed |
| `130` | Forced exit via a second interrupt |

#### Scenario: Strict mode with failures

- **WHEN** `--strict` is set and 3 dispatches failed during the run
- **THEN** after the summary the process exits with code 2

#### Scenario: Clean run without strict

- **WHEN** `--strict` is not set and some dispatches failed
- **THEN** the process exits with code 0
- **AND** the failures are still reported in the summary
