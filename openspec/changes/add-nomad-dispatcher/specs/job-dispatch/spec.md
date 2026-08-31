# job-dispatch

## ADDED Requirements

### Requirement: Dispatch request

For each scheduled unit of work the utility SHALL issue a dispatch of the
target parameterized job via the Nomad dispatch endpoint
(`POST /v1/job/{job-id}/dispatch`), passing the configured meta key/values and
payload.

#### Scenario: Successful dispatch

- **WHEN** a dispatch request returns HTTP 200 with a `DispatchedJobID` and `EvalID`
- **THEN** the attempt is counted as a success
- **AND** the `DispatchedJobID`, `EvalID`, and measured latency are recorded on the result record
- **AND** the `DispatchedJobID` is added to the recent-events buffer

#### Scenario: Configured meta forwarded

- **WHEN** the utility was started with `--meta env=load --meta run=42`
- **THEN** each dispatch request body carries `Meta` `{"env":"load","run":"42"}`

### Requirement: Payload resolution

The utility SHALL resolve the `--payload` value once at startup: an inline
string is used verbatim, `@path` reads the file contents, and `-` reads all of
stdin. The resolved bytes SHALL be base64-encoded as required by the dispatch
API. If no payload is configured, the request SHALL omit the payload field.

#### Scenario: Payload from file

- **WHEN** `--payload @./body.json` is configured and the file is readable
- **THEN** every dispatch request sends the base64 encoding of that file's bytes

#### Scenario: Payload from stdin

- **WHEN** `--payload -` is configured
- **THEN** stdin is read fully at startup and reused for every dispatch
- **AND** the TUI is disabled (plain mode) because stdin is consumed

### Requirement: Concurrency limit

Concurrent in-flight dispatch requests SHALL never exceed `--max-inflight`.
Work that cannot start because the limit is reached SHALL be handled by the
rate-control backpressure rules, not by unbounded goroutine growth.

#### Scenario: Limit respected under load

- **WHEN** `--max-inflight 8` is configured and the scheduler enqueues 100 units
- **THEN** at most 8 dispatch requests are ever outstanding at once

### Requirement: Optional idempotency token

When `--idempotency-prefix P` is configured, each dispatch SHALL send an
idempotency token of `P-<sequence>` where `<sequence>` is a monotonically
increasing per-run counter.

#### Scenario: Idempotency token attached

- **WHEN** `--idempotency-prefix soak` is configured
- **THEN** the first dispatch sends idempotency token `soak-1` and the second `soak-2`

### Requirement: Per-attempt result record

The utility SHALL emit exactly one result record for every dispatch attempt,
whether it succeeded or failed, carrying: sequence number, start time, latency,
outcome (`success` or `failure`), failure class when applicable, and the
`DispatchedJobID` / `EvalID` on success.

#### Scenario: Failure recorded

- **WHEN** a dispatch attempt fails after retries are exhausted
- **THEN** one result record is emitted with outcome `failure` and a populated failure class
- **AND** the in-flight count is decremented
