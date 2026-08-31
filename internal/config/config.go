// Package config parses and validates the nomad-dispatcher command line and its
// environment-variable fallbacks. See openspec/changes/add-nomad-dispatcher/
// specs/cli-configuration/spec.md for the behaviour contract.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ErrExit signals that Parse produced terminal output (help or version text)
// and the process should exit 0 without running.
var ErrExit = errors.New("nothing to run")

// BuildInfo carries version metadata injected at build time.
type BuildInfo struct {
	Version string
	Commit  string
	Date    string
}

// Config is the fully-resolved runtime configuration.
type Config struct {
	// Connection.
	Address       string
	Namespace     string
	Region        string
	Token         string
	CACert        string
	ClientCert    string
	ClientKey     string
	TLSSkipVerify bool

	// Target job and dispatch inputs.
	Job     string
	Meta    map[string]string
	Payload []byte

	HasPayload       bool
	PayloadFromStdin bool

	// Rate control.
	Rate         int
	Interval     time.Duration
	MaxInflight  int
	Count        int64
	Duration     time.Duration
	Timeout      time.Duration
	DrainTimeout time.Duration
	NoSkip       bool

	// Retry.
	RetryMax int
	RetryCap time.Duration

	// Misc.
	IdempotencyPrefix string

	// Output.
	Plain       bool
	LogInterval time.Duration
	SummaryJSON string
	Strict      bool
}

// metaValue collects repeated --meta KEY=VALUE flags.
type metaValue struct{ m map[string]string }

func (v metaValue) String() string {
	if len(v.m) == 0 {
		return ""
	}
	parts := make([]string, 0, len(v.m))
	for k, val := range v.m {
		parts = append(parts, k+"="+val)
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func (v metaValue) Set(s string) error {
	k, val, ok := strings.Cut(s, "=")
	if !ok || k == "" {
		return fmt.Errorf("meta must be KEY=VALUE, got %q", s)
	}
	v.m[k] = val
	return nil
}

// Parse resolves flags, then environment fallbacks, then defaults, validates the
// result, and returns a Config. getenv is injected for testability; pass
// os.Getenv in production. On --help or --version it returns (nil, text, ErrExit).
func Parse(args []string, getenv func(string) string, bi BuildInfo) (*Config, string, error) {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}

	fs := flag.NewFlagSet("nomad-dispatcher", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var (
		address       = fs.String("address", "http://127.0.0.1:4646", "Nomad HTTP API address")
		namespace     = fs.String("namespace", "default", "Nomad namespace")
		region        = fs.String("region", "", "Nomad region")
		token         = fs.String("token", "", "Nomad ACL token")
		caCert        = fs.String("ca-cert", "", "path to a PEM CA certificate for TLS verification")
		clientCert    = fs.String("client-cert", "", "path to a PEM client certificate")
		clientKey     = fs.String("client-key", "", "path to a PEM client key")
		tlsSkipVerify = fs.Bool("tls-skip-verify", false, "do not verify the Nomad TLS certificate")

		job         string
		payloadFlag = fs.String("payload", "", "dispatch payload: literal string, @file, or - for stdin")

		intervalStr  = fs.String("interval", "1s", "duration between dispatch bursts (e.g. 500ms, 2s)")
		frequencyStr = fs.String("frequency", "", "alias for --interval")
		rate         = fs.Int("rate", 1, "dispatches to start per interval")
		maxInflight  = fs.Int("max-inflight", 0, "max concurrent dispatch requests (0 = derive from --rate)")
		count        = fs.Int64("count", 0, "stop after N dispatches (0 = unlimited)")
		duration     = fs.Duration("duration", 0, "stop after this wall-clock duration (0 = unlimited)")
		timeout      = fs.Duration("timeout", 10*time.Second, "per-request timeout")
		drainTimeout = fs.Duration("drain-timeout", 15*time.Second, "grace period for in-flight work on shutdown")
		noSkip       = fs.Bool("no-skip", false, "block instead of skipping when the in-flight limit is reached")

		retryMax = fs.Int("retry-max", 4, "max attempts for a transient (connection/429/5xx) failure")
		retryCap = fs.Duration("retry-cap", 30*time.Second, "max backoff delay between retries")

		idempotencyPrefix = fs.String("idempotency-prefix", "", "send idempotency token PREFIX-<seq> per dispatch")

		plain       = fs.Bool("plain", false, "disable the TUI; emit periodic log lines")
		logInterval = fs.Duration("log-interval", 5*time.Second, "plain-mode progress line cadence")
		summaryJSON = fs.String("summary-json", "", "write the final run summary as JSON to this path")
		strict      = fs.Bool("strict", false, "exit with code 2 if any dispatch failed")

		showVersion = fs.Bool("version", false, "print version information and exit")
	)
	fs.StringVar(&job, "job", "", "parameterized job ID to dispatch (required)")
	fs.StringVar(&job, "j", "", "shorthand for --job")

	meta := metaValue{m: map[string]string{}}
	fs.Var(meta, "meta", "dispatch meta KEY=VALUE (repeatable)")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, usage(), ErrExit
		}
		return nil, "", err
	}
	if *showVersion {
		return nil, versionText(bi), ErrExit
	}

	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	envStr := func(flagName, env string, target *string) {
		if !set[flagName] {
			if v := getenv(env); v != "" {
				*target = v
			}
		}
	}
	envStr("address", "NOMAD_ADDR", address)
	envStr("namespace", "NOMAD_NAMESPACE", namespace)
	envStr("region", "NOMAD_REGION", region)
	envStr("token", "NOMAD_TOKEN", token)
	envStr("ca-cert", "NOMAD_CACERT", caCert)
	envStr("client-cert", "NOMAD_CLIENT_CERT", clientCert)
	envStr("client-key", "NOMAD_CLIENT_KEY", clientKey)

	if !set["tls-skip-verify"] {
		if v := getenv("NOMAD_SKIP_VERIFY"); v != "" {
			b, err := strconv.ParseBool(v)
			if err != nil {
				return nil, "", fmt.Errorf("NOMAD_SKIP_VERIFY: %v", err)
			}
			*tlsSkipVerify = b
		}
	}
	if !set["job"] && !set["j"] {
		if v := getenv("NOMAD_DISPATCH_JOB"); v != "" {
			job = v
		}
	}
	if !set["rate"] {
		if v := getenv("NOMAD_DISPATCH_RATE"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				return nil, "", fmt.Errorf("NOMAD_DISPATCH_RATE: %v", err)
			}
			*rate = n
		}
	}

	// Resolve the interval, honouring the --frequency alias and the
	// NOMAD_DISPATCH_INTERVAL fallback, with a friendly error message.
	if set["frequency"] && set["interval"] {
		return nil, "", errors.New("use --interval or --frequency, not both")
	}
	ivSource := *intervalStr
	switch {
	case set["frequency"]:
		ivSource = *frequencyStr
	case !set["interval"]:
		if v := getenv("NOMAD_DISPATCH_INTERVAL"); v != "" {
			ivSource = v
		}
	}
	interval, err := time.ParseDuration(ivSource)
	if err != nil {
		return nil, "", fmt.Errorf("interval must be a positive duration such as 500ms (got %q)", ivSource)
	}

	// Validation.
	if *rate < 1 {
		return nil, "", errors.New("rate must be at least 1")
	}
	if interval <= 0 {
		return nil, "", errors.New("interval must be a positive duration such as 500ms")
	}
	if *maxInflight < 0 {
		return nil, "", errors.New("max-inflight must not be negative")
	}
	if *count < 0 {
		return nil, "", errors.New("count must not be negative")
	}
	if *duration < 0 {
		return nil, "", errors.New("duration must not be negative")
	}
	if *timeout <= 0 {
		return nil, "", errors.New("timeout must be positive")
	}
	if *drainTimeout < 0 {
		return nil, "", errors.New("drain-timeout must not be negative")
	}
	if *retryMax < 1 {
		return nil, "", errors.New("retry-max must be at least 1")
	}
	if *logInterval <= 0 {
		return nil, "", errors.New("log-interval must be positive")
	}
	if (*clientCert != "") != (*clientKey != "") {
		return nil, "", errors.New("--client-cert and --client-key must be provided together")
	}
	if strings.TrimSpace(job) == "" {
		return nil, "", errors.New("a target job is required: pass --job/-j or set NOMAD_DISPATCH_JOB")
	}

	mi := *maxInflight
	if mi == 0 {
		mi = *rate
	}
	if mi < 1 {
		mi = 1
	}

	cfg := &Config{
		Address:           strings.TrimRight(*address, "/"),
		Namespace:         *namespace,
		Region:            *region,
		Token:             *token,
		CACert:            *caCert,
		ClientCert:        *clientCert,
		ClientKey:         *clientKey,
		TLSSkipVerify:     *tlsSkipVerify,
		Job:               job,
		Meta:              meta.m,
		Rate:              *rate,
		Interval:          interval,
		MaxInflight:       mi,
		Count:             *count,
		Duration:          *duration,
		Timeout:           *timeout,
		DrainTimeout:      *drainTimeout,
		NoSkip:            *noSkip,
		RetryMax:          *retryMax,
		RetryCap:          *retryCap,
		IdempotencyPrefix: *idempotencyPrefix,
		Plain:             *plain,
		LogInterval:       *logInterval,
		SummaryJSON:       *summaryJSON,
		Strict:            *strict,
	}

	// Resolve the payload source. Reading from stdin is deferred to the app so
	// tests and --help never block; @file is read here so an unreadable path is
	// rejected during validation.
	if *payloadFlag != "" {
		switch {
		case *payloadFlag == "-":
			cfg.PayloadFromStdin = true
			cfg.HasPayload = true
		case strings.HasPrefix(*payloadFlag, "@"):
			data, err := os.ReadFile((*payloadFlag)[1:])
			if err != nil {
				return nil, "", fmt.Errorf("payload file: %v", err)
			}
			cfg.Payload = data
			cfg.HasPayload = true
		default:
			cfg.Payload = []byte(*payloadFlag)
			cfg.HasPayload = true
		}
	}

	return cfg, "", nil
}

func versionText(bi BuildInfo) string {
	v, c, d := bi.Version, bi.Commit, bi.Date
	if v == "" {
		v = "dev"
	}
	if c == "" {
		c = "none"
	}
	if d == "" {
		d = "unknown"
	}
	return fmt.Sprintf("nomad-dispatcher %s (commit %s, built %s)\n", v, c, d)
}

func usage() string {
	return `nomad-dispatcher — drive a Nomad parameterized job at a controlled rate.

Usage:
  nomad-dispatcher --job JOB [flags]

Connection:
  --address STRING        Nomad HTTP API address (env NOMAD_ADDR) (default http://127.0.0.1:4646)
  --namespace STRING      Nomad namespace (env NOMAD_NAMESPACE) (default "default")
  --region STRING         Nomad region (env NOMAD_REGION)
  --token STRING          Nomad ACL token (env NOMAD_TOKEN)
  --ca-cert PATH          PEM CA certificate for TLS verification (env NOMAD_CACERT)
  --client-cert PATH      PEM client certificate (env NOMAD_CLIENT_CERT)
  --client-key PATH       PEM client key (env NOMAD_CLIENT_KEY)
  --tls-skip-verify       do not verify the Nomad TLS certificate (env NOMAD_SKIP_VERIFY)

Job:
  --job, -j STRING        parameterized job ID to dispatch (required) (env NOMAD_DISPATCH_JOB)
  --meta KEY=VALUE        dispatch meta, repeatable
  --payload STRING        payload: literal string, @file, or - for stdin
  --idempotency-prefix S  send idempotency token S-<seq> per dispatch

Rate control:
  --rate INT              dispatches per interval (env NOMAD_DISPATCH_RATE) (default 1)
  --interval DURATION     time between bursts; alias --frequency (env NOMAD_DISPATCH_INTERVAL) (default 1s)
  --max-inflight INT      max concurrent dispatch requests (default: --rate)
  --no-skip               block instead of skipping when the in-flight limit is reached
  --count INT             stop after N dispatches (default 0 = unlimited)
  --duration DURATION     stop after this wall-clock duration (default 0 = unlimited)
  --timeout DURATION      per-request timeout (default 10s)
  --drain-timeout DUR     grace period for in-flight work on shutdown (default 15s)
  --retry-max INT         attempts for a transient failure (default 4)
  --retry-cap DURATION    max backoff delay between retries (default 30s)

Output:
  --plain                 disable the TUI; emit periodic log lines
  --log-interval DUR      plain-mode progress line cadence (default 5s)
  --summary-json PATH     also write the final summary as JSON
  --strict                exit with code 2 if any dispatch failed
  --version               print version information and exit
  -h, --help              show this help

The tool runs until interrupted with Ctrl-C unless --count or --duration is set.
`
}
