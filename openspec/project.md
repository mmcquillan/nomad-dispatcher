# Project Context

## Purpose

`nomad-dispatcher` is a small command-line utility that drives load against a
HashiCorp Nomad cluster by repeatedly dispatching a **parameterized job**
through the Nomad HTTP API. It is used for load testing, soak testing, and
demoing dispatch-based workflows.

The operator controls how often bursts occur (**frequency / interval**) and how
many dispatches each burst issues (**rate**). A live terminal UI shows how the
run is progressing. The tool runs continuously until the operator quits with
`Ctrl-C`, unless an explicit count or duration limit is supplied.

## Tech Stack

- **Language:** Go (1.22+)
- **Nomad client:** `github.com/hashicorp/nomad/api`
- **CLI parsing:** standard `flag` package or `spf13/pflag` (POSIX flags)
- **Terminal UI:** a TUI library such as `charmbracelet/bubbletea` +
  `lipgloss`, or `rivo/tview`. Final choice recorded in the change `design.md`.
- **Build/dist:** single static binary; `go build ./...`, optionally
  GoReleaser for release archives.

## Project Conventions

### Code Style

- Standard `gofmt` / `go vet`; `golangci-lint` in CI.
- Package layout: `cmd/nomad-dispatcher` (main), `internal/dispatch`
  (scheduler + worker pool), `internal/nomad` (API wrapper), `internal/ui`
  (terminal UI), `internal/stats` (metrics aggregation).
- Errors are wrapped with `%w`; user-facing messages go through the UI/logger,
  not bare `fmt.Println`.

### Architecture

- A **scheduler** goroutine ticks on the configured interval and enqueues work.
- A bounded **worker pool** performs concurrent dispatch API calls.
- A **results channel** feeds a **stats aggregator**.
- The **UI renderer** reads aggregated stats on a fixed refresh cadence.
- A single `context.Context` cancelled by signal handling coordinates shutdown.

### Testing Strategy

- Unit tests for rate math, backpressure, and stats aggregation.
- Nomad API interactions tested against an `httptest` server that mimics the
  dispatch endpoint; optional integration test against `nomad agent -dev`.
- UI logic tested headless via the model/update layer (no real TTY).

### Git Workflow

- Trunk-based on `main`; feature branches; PRs required.
- OpenSpec change proposals live under `openspec/changes/` and are archived to
  `openspec/specs/` once implemented and merged.

## Domain Context

- A **parameterized job** in Nomad is a job template with
  `parameterized {}` stanza. Each **dispatch** creates a concrete child job
  instance, optionally passing `Meta` key/values and a `Payload` blob.
- Dispatch endpoint: `POST /v1/job/{job-id}/dispatch`. Response includes
  `DispatchedJobID` and `EvalID`.
- Standard env vars: `NOMAD_ADDR`, `NOMAD_NAMESPACE`, `NOMAD_REGION`,
  `NOMAD_TOKEN`, `NOMAD_CACERT`, `NOMAD_CLIENT_CERT`, `NOMAD_CLIENT_KEY`,
  `NOMAD_SKIP_VERIFY`.

## Important Constraints

- Must run cleanly in a non-interactive environment (CI, piped output): when
  stdout is not a TTY, fall back to periodic log lines instead of the TUI.
- Must not lose in-flight accounting on shutdown; the final summary must be
  accurate.
- Read-mostly on the cluster except for the dispatch calls it is explicitly
  asked to make; no other mutating API calls.

## External Dependencies

- A reachable Nomad API endpoint and, if ACLs are enabled, a token with
  `dispatch-job` capability on the target namespace.
- The target parameterized job must already be registered on the cluster.
