# dispatch-rate-control

## ADDED Requirements

### Requirement: Burst scheduling

The utility SHALL run a scheduler that fires every `--interval` and, on each
tick, attempts to start up to `--rate` dispatches. The effective target
throughput SHALL be `rate / interval` and SHALL be reported to the user.

#### Scenario: Steady rate

- **WHEN** started with `--rate 5 --interval 1s`
- **THEN** the scheduler attempts 5 dispatches per second
- **AND** the reported target throughput is `5.0 dispatches/sec`

#### Scenario: Sub-second interval

- **WHEN** started with `--rate 2 --interval 250ms`
- **THEN** the reported target throughput is `8.0 dispatches/sec`

### Requirement: Non-drifting schedule

The scheduler SHALL align ticks to a fixed cadence (e.g. a `time.Ticker`) so
that slow ticks do not accumulate lag. A tick that is delayed SHALL NOT cause
the utility to "catch up" by bursting more than `--rate` on the next tick.

#### Scenario: Delayed tick does not compound

- **WHEN** one tick's dispatches take longer than `--interval` to enqueue
- **THEN** the following tick still attempts at most `--rate` dispatches
- **AND** the missed capacity is counted as `skipped`, not deferred

### Requirement: Backpressure

When the in-flight limit (`--max-inflight`) leaves fewer than `--rate` free
slots at tick time, the default behaviour SHALL be to start only as many
dispatches as there are free slots and increment a `skipped` counter for the
remainder. When `--no-skip` is set, the scheduler SHALL instead block until
slots free up, allowing actual throughput to fall below target.

#### Scenario: Pool saturated, default skip

- **WHEN** a tick fires with `--rate 10` but only 3 worker slots are free
- **THEN** 3 dispatches start and `skipped` increases by 7
- **AND** the schedule proceeds to the next tick on time

#### Scenario: Pool saturated with --no-skip

- **WHEN** a tick fires with `--rate 10`, only 3 slots free, and `--no-skip` set
- **THEN** the scheduler waits for slots and eventually starts all 10
- **AND** `skipped` is not incremented

### Requirement: Stop conditions

The utility SHALL support optional `--count` (total dispatches) and
`--duration` (wall-clock) stop conditions. When either limit is reached the
scheduler SHALL stop enqueuing new work and hand off to graceful shutdown. When
neither is set the scheduler SHALL run until interrupted.

#### Scenario: Count limit reached

- **WHEN** started with `--count 500`
- **THEN** after 500 dispatches have been attempted the scheduler stops enqueuing
- **AND** in-flight dispatches are allowed to finish
- **AND** the final summary is printed

#### Scenario: Duration limit reached

- **WHEN** started with `--duration 30s`
- **THEN** 30 seconds after the first tick the scheduler stops enqueuing new work

#### Scenario: No limits set

- **WHEN** started with neither `--count` nor `--duration`
- **THEN** the scheduler continues indefinitely until the user sends `SIGINT`
