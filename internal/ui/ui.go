// Package ui renders run progress. On an interactive terminal it draws a live
// dashboard; otherwise (or with --plain, or when stdin was consumed for the
// payload) it emits periodic log lines. See specs/progress-tui/spec.md.
package ui

import (
	"context"
	"io"
	"os"

	"github.com/mcquillan/nomad-dispatcher/internal/config"
	"github.com/mcquillan/nomad-dispatcher/internal/stats"
)

// UI renders progress until done is closed, then performs one final render.
// Cleanup restores terminal state and is safe to call repeatedly and from a
// signal handler.
type UI interface {
	Run(ctx context.Context, done <-chan struct{}, agg *stats.Aggregator)
	Cleanup()
}

// New selects the dashboard or the plain logger based on cfg and out.
func New(cfg *config.Config, out io.Writer) UI {
	if usePlain(cfg, out) {
		return newPlainUI(cfg, out)
	}
	return newTermUI(cfg, out)
}

func usePlain(cfg *config.Config, out io.Writer) bool {
	if cfg.Plain || cfg.PayloadFromStdin {
		return true
	}
	f, ok := out.(*os.File)
	if !ok {
		return true
	}
	fi, err := f.Stat()
	if err != nil {
		return true
	}
	return fi.Mode()&os.ModeCharDevice == 0
}
