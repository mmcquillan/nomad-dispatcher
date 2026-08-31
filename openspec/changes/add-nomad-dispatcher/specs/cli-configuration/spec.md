# cli-configuration

## ADDED Requirements

### Requirement: Command-line flags

The utility SHALL accept POSIX-style command-line flags to configure the Nomad
connection, the target job, the dispatch rate and frequency, run limits, and
output mode.

The flag set SHALL include at least:

| Flag | Purpose | Default |
|------|---------|---------|
| `--address` | Nomad HTTP API address | `http://127.0.0.1:4646` |
| `--namespace` | Nomad namespace | `default` |
| `--region` | Nomad region | client default |
| `--token` | ACL token | none |
| `--ca-cert`, `--client-cert`, `--client-key`, `--tls-skip-verify` | TLS options | none |
| `--job`, `-j` | parameterized job ID to dispatch (required) | — |
| `--meta KEY=VALUE` | dispatch meta, repeatable | none |
| `--payload` | payload: inline string, `@path`, or `-` for stdin | none |
| `--rate` | dispatches issued per interval | `1` |
| `--interval` / `--frequency` | duration between bursts (e.g. `500ms`, `2s`) | `1s` |
| `--max-inflight` | max concurrent dispatch requests | derived from rate, min 1 |
| `--count` | stop after N total dispatches (0 = unlimited) | `0` |
| `--duration` | stop after this wall-clock duration (0 = unlimited) | `0` |
| `--timeout` | per-request timeout | `10s` |
| `--drain-timeout` | grace period to finish in-flight work on shutdown | `15s` |
| `--plain` | disable the TUI; emit periodic log lines | auto (non-TTY) |
| `--summary-json PATH` | write the final summary as JSON | none |
| `--strict` | non-zero exit if any dispatch failed | off |

#### Scenario: Required job flag missing

- **WHEN** the utility is started without `--job` and without `NOMAD_DISPATCH_JOB`
- **THEN** it exits with code 1
- **AND** prints an error naming the missing job identifier
- **AND** does not open a connection to Nomad

#### Scenario: Help and version

- **WHEN** the utility is invoked with `--help`
- **THEN** it prints grouped usage for all flags and exits 0
- **WHEN** invoked with `--version`
- **THEN** it prints the version, git commit, and build date and exits 0

### Requirement: Environment variable fallbacks

The utility SHALL fall back to environment variables when a flag is not
provided, using the standard Nomad variables where they exist:
`NOMAD_ADDR`, `NOMAD_NAMESPACE`, `NOMAD_REGION`, `NOMAD_TOKEN`,
`NOMAD_CACERT`, `NOMAD_CLIENT_CERT`, `NOMAD_CLIENT_KEY`, `NOMAD_SKIP_VERIFY`,
and tool-specific `NOMAD_DISPATCH_JOB`, `NOMAD_DISPATCH_RATE`,
`NOMAD_DISPATCH_INTERVAL`.

Precedence SHALL be: explicit flag > environment variable > built-in default.

#### Scenario: Flag overrides environment

- **WHEN** `NOMAD_ADDR=http://a:4646` is set and `--address http://b:4646` is passed
- **THEN** the utility connects to `http://b:4646`

#### Scenario: Environment used when flag absent

- **WHEN** `NOMAD_TOKEN` is set and `--token` is not passed
- **THEN** the utility authenticates with the value of `NOMAD_TOKEN`

### Requirement: Configuration validation

The utility SHALL validate all resolved configuration before contacting Nomad
and SHALL exit with code 1 and a descriptive message on any invalid value.

Validation SHALL reject: `--rate` less than 1; `--interval` that does not parse
as a positive Go duration; `--max-inflight` less than 1; negative `--count` or
`--duration`; `--meta` entries not of the form `KEY=VALUE`; a `--payload`
`@path` that does not exist or is unreadable.

#### Scenario: Non-positive rate

- **WHEN** the utility is started with `--rate 0`
- **THEN** it exits with code 1
- **AND** the message states that rate must be at least 1

#### Scenario: Unparseable interval

- **WHEN** the utility is started with `--interval fast`
- **THEN** it exits with code 1
- **AND** the message states that interval must be a positive duration such as `500ms`
