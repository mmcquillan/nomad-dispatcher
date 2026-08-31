package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func noEnv(string) string { return "" }

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestRequiredJobMissing(t *testing.T) {
	_, _, err := Parse([]string{}, noEnv, BuildInfo{})
	if err == nil {
		t.Fatal("expected error when --job and NOMAD_DISPATCH_JOB are absent")
	}
	if !strings.Contains(err.Error(), "job") {
		t.Fatalf("error should mention the job identifier, got: %v", err)
	}
}

func TestFlagOverridesEnv(t *testing.T) {
	cfg, _, err := Parse(
		[]string{"--job", "x", "--address", "http://b:4646"},
		envMap(map[string]string{"NOMAD_ADDR": "http://a:4646"}),
		BuildInfo{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Address != "http://b:4646" {
		t.Fatalf("flag should win over env, got %q", cfg.Address)
	}
}

func TestEnvUsedWhenFlagAbsent(t *testing.T) {
	cfg, _, err := Parse(
		[]string{"--job", "x"},
		envMap(map[string]string{"NOMAD_TOKEN": "sekret"}),
		BuildInfo{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Token != "sekret" {
		t.Fatalf("expected token from env, got %q", cfg.Token)
	}
}

func TestJobFromEnv(t *testing.T) {
	cfg, _, err := Parse(nil, envMap(map[string]string{"NOMAD_DISPATCH_JOB": "batch-job"}), BuildInfo{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Job != "batch-job" {
		t.Fatalf("expected job from env, got %q", cfg.Job)
	}
}

func TestNonPositiveRate(t *testing.T) {
	_, _, err := Parse([]string{"--job", "x", "--rate", "0"}, noEnv, BuildInfo{})
	if err == nil || !strings.Contains(err.Error(), "at least 1") {
		t.Fatalf("expected rate validation error, got: %v", err)
	}
}

func TestUnparseableInterval(t *testing.T) {
	_, _, err := Parse([]string{"--job", "x", "--interval", "fast"}, noEnv, BuildInfo{})
	if err == nil || !strings.Contains(err.Error(), "positive duration") {
		t.Fatalf("expected interval validation error, got: %v", err)
	}
}

func TestFrequencyAlias(t *testing.T) {
	cfg, _, err := Parse([]string{"--job", "x", "--frequency", "250ms"}, noEnv, BuildInfo{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Interval != 250*time.Millisecond {
		t.Fatalf("expected --frequency to set interval, got %s", cfg.Interval)
	}
}

func TestFrequencyAndIntervalConflict(t *testing.T) {
	_, _, err := Parse([]string{"--job", "x", "--frequency", "1s", "--interval", "1s"}, noEnv, BuildInfo{})
	if err == nil {
		t.Fatal("expected error when both --interval and --frequency are set")
	}
}

func TestMetaParsing(t *testing.T) {
	cfg, _, err := Parse([]string{"--job", "x", "--meta", "env=load", "--meta", "run=42"}, noEnv, BuildInfo{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Meta["env"] != "load" || cfg.Meta["run"] != "42" {
		t.Fatalf("unexpected meta: %#v", cfg.Meta)
	}
}

func TestMetaBadFormat(t *testing.T) {
	_, _, err := Parse([]string{"--job", "x", "--meta", "bogus"}, noEnv, BuildInfo{})
	if err == nil {
		t.Fatal("expected error for meta without '='")
	}
}

func TestMaxInflightDerivedFromRate(t *testing.T) {
	cfg, _, err := Parse([]string{"--job", "x", "--rate", "7"}, noEnv, BuildInfo{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxInflight != 7 {
		t.Fatalf("expected max-inflight to default to rate (7), got %d", cfg.MaxInflight)
	}
}

func TestPayloadFileMissing(t *testing.T) {
	_, _, err := Parse([]string{"--job", "x", "--payload", "@/no/such/file"}, noEnv, BuildInfo{})
	if err == nil || !strings.Contains(err.Error(), "payload file") {
		t.Fatalf("expected payload file error, got: %v", err)
	}
}

func TestPayloadFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "body.json")
	if err := os.WriteFile(p, []byte(`{"hi":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Parse([]string{"--job", "x", "--payload", "@" + p}, noEnv, BuildInfo{})
	if err != nil {
		t.Fatal(err)
	}
	if string(cfg.Payload) != `{"hi":true}` || !cfg.HasPayload {
		t.Fatalf("payload not loaded from file: %q", cfg.Payload)
	}
}

func TestPayloadStdinSentinel(t *testing.T) {
	cfg, _, err := Parse([]string{"--job", "x", "--payload", "-"}, noEnv, BuildInfo{})
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.PayloadFromStdin {
		t.Fatal("expected PayloadFromStdin for --payload -")
	}
}

func TestVersionShortCircuits(t *testing.T) {
	cfg, out, err := Parse([]string{"--version"}, noEnv, BuildInfo{Version: "1.2.3", Commit: "abc", Date: "today"})
	if !errors.Is(err, ErrExit) {
		t.Fatalf("expected ErrExit, got %v", err)
	}
	if cfg != nil {
		t.Fatal("expected nil config for --version")
	}
	if !strings.Contains(out, "1.2.3") {
		t.Fatalf("version text missing version: %q", out)
	}
}

func TestHelpShortCircuits(t *testing.T) {
	_, out, err := Parse([]string{"--help"}, noEnv, BuildInfo{})
	if !errors.Is(err, ErrExit) {
		t.Fatalf("expected ErrExit for --help, got %v", err)
	}
	if !strings.Contains(out, "Usage:") {
		t.Fatalf("help text missing usage: %q", out)
	}
}

func TestSkipVerifyFromEnv(t *testing.T) {
	cfg, _, err := Parse([]string{"--job", "x"}, envMap(map[string]string{"NOMAD_SKIP_VERIFY": "true"}), BuildInfo{})
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.TLSSkipVerify {
		t.Fatal("expected TLSSkipVerify from NOMAD_SKIP_VERIFY=true")
	}
}
