# progress-tui

## ADDED Requirements

### Requirement: Live dashboard on a TTY

When stdout is an interactive terminal and `--plain` is not set, the utility
SHALL render a continuously updating dashboard for the duration of the run.

The dashboard SHALL show:

- a header with the target Nomad address, namespace/region, and job ID;
- a configuration line with `rate`, `interval`, target throughput, and
  `max-inflight`;
- cumulative counters: attempted, succeeded, failed, skipped, in-flight;
- rolling throughput over a short window (e.g. last 1s and last 10s);
- latency statistics: min, average, p50, p95, max;
- success rate as a percentage;
- a scrolling pane of the most recent events (dispatched job IDs and errors);
- an error breakdown grouped by failure class;
- elapsed time and a footer hint: `Press Ctrl-C to stop`.

#### Scenario: Counters update as dispatches complete

- **WHEN** dispatches succeed and fail during the run
- **THEN** the attempted / succeeded / failed / in-flight counters reflect the latest totals within one refresh cycle

#### Scenario: Recent events pane

- **WHEN** a dispatch succeeds
- **THEN** its `DispatchedJobID` appears at the top of the recent-events pane
- **WHEN** a dispatch fails
- **THEN** a line with the failure class and message appears in the same pane

### Requirement: Refresh behaviour

The dashboard SHALL refresh on a fixed cadence between 4 and 10 Hz, SHALL not
flicker or scroll the terminal history, and SHALL redraw correctly after a
terminal resize.

#### Scenario: Terminal resized mid-run

- **WHEN** the terminal window is resized while the dashboard is active
- **THEN** the next refresh redraws the full layout at the new dimensions without corruption

### Requirement: Non-interactive fallback

When stdout is not a TTY, or `--plain` is set, or stdin was consumed for the
payload, the utility SHALL NOT start the TUI and SHALL instead emit a summary
log line every `--log-interval` (default `5s`) containing attempted, succeeded,
failed, skipped, in-flight, current throughput, and p95 latency.

#### Scenario: Output piped to a file

- **WHEN** the utility's stdout is redirected to a file
- **THEN** no terminal control sequences are written
- **AND** a plain progress line is written every `--log-interval`

### Requirement: Terminal restoration

The utility SHALL restore the terminal to its normal state (cursor visible,
alternate screen exited, echo restored) on every exit path, including a panic
or a forced second interrupt.

#### Scenario: Panic during render

- **WHEN** the render loop panics
- **THEN** the deferred cleanup restores the terminal before the process exits
- **AND** the panic and a partial summary are written to stderr
