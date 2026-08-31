# nomad-connection

## ADDED Requirements

### Requirement: Nomad API client construction

The utility SHALL construct a Nomad HTTP API client from the resolved
configuration, applying address, region, namespace, ACL token, and TLS
settings (CA certificate, client certificate/key, and skip-verify).

#### Scenario: TLS material applied

- **WHEN** `--ca-cert`, `--client-cert`, and `--client-key` are supplied
- **THEN** the client uses them for the TLS handshake with the Nomad API
- **AND** a handshake failure is reported as a startup error with exit code 1

#### Scenario: Namespace scoping

- **WHEN** `--namespace batch` is configured
- **THEN** every dispatch request and the startup job lookup target the `batch` namespace

### Requirement: Target job precondition check

Before starting the dispatch loop, the utility SHALL look up the target job and
SHALL abort with exit code 1 if the job does not exist, is not accessible with
the supplied token, or does not declare a `parameterized` stanza.

#### Scenario: Job not found

- **WHEN** the configured `--job` does not exist in the target namespace
- **THEN** the utility exits with code 1 before issuing any dispatch
- **AND** the message names the job and namespace that were checked

#### Scenario: Job is not parameterized

- **WHEN** the configured `--job` exists but has no `parameterized` stanza
- **THEN** the utility exits with code 1
- **AND** the message explains that only parameterized jobs can be dispatched

#### Scenario: Token lacks permission

- **WHEN** the lookup returns HTTP 403
- **THEN** the utility exits with code 1
- **AND** the message states that the ACL token is missing the required capability

### Requirement: Per-request timeout

Every Nomad API call SHALL be bounded by the configured `--timeout`. A call
that exceeds the timeout SHALL be cancelled and recorded as a `timeout`
failure.

#### Scenario: Slow dispatch call

- **WHEN** a dispatch request does not complete within `--timeout`
- **THEN** the request context is cancelled
- **AND** the attempt is counted as a failure classified `timeout`
- **AND** the dispatch loop continues

### Requirement: Transient failure retry

The utility SHALL retry transient failures — connection/dial errors, HTTP 429,
and HTTP 5xx — using exponential backoff with jitter, capped by `--retry-max`
attempts and `--retry-cap` maximum delay. Non-429 4xx responses SHALL NOT be
retried.

#### Scenario: Retry then succeed

- **WHEN** a dispatch call returns HTTP 503 and a subsequent retry returns 200
- **THEN** the attempt is ultimately counted as a success
- **AND** the retry count is included in the run statistics

#### Scenario: Retries exhausted

- **WHEN** a dispatch call returns HTTP 503 on every attempt up to `--retry-max`
- **THEN** the attempt is counted as a failure classified `5xx`

#### Scenario: Client error not retried

- **WHEN** a dispatch call returns HTTP 400
- **THEN** no retry is attempted
- **AND** the attempt is counted as a failure classified `4xx`
