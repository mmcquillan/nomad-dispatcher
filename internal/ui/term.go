package ui

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/mcquillan/nomad-dispatcher/internal/config"
	"github.com/mcquillan/nomad-dispatcher/internal/stats"
)

const refreshInterval = 200 * time.Millisecond // 5 Hz

type termUI struct {
	cfg     *config.Config
	out     io.Writer
	mu      sync.Mutex
	cleaned bool
}

func newTermUI(cfg *config.Config, out io.Writer) *termUI { return &termUI{cfg: cfg, out: out} }

func (t *termUI) Cleanup() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cleaned {
		return
	}
	t.cleaned = true
	// Show cursor, leave the alternate screen.
	fmt.Fprint(t.out, "\x1b[?25h\x1b[?1049l")
}

func (t *termUI) Run(ctx context.Context, done <-chan struct{}, agg *stats.Aggregator) {
	// Enter the alternate screen, hide the cursor, clear.
	fmt.Fprint(t.out, "\x1b[?1049h\x1b[?25l\x1b[2J\x1b[H")
	defer t.Cleanup()

	ticker := time.NewTicker(refreshInterval)
	defer ticker.Stop()

	for {
		select {
		case <-done:
			t.render(agg, ctx.Err() != nil)
			return
		case <-ticker.C:
			t.render(agg, ctx.Err() != nil)
		}
	}
}

func (t *termUI) render(agg *stats.Aggregator, draining bool) {
	s := agg.Snapshot()
	w, h, ok := terminalSize(fdOf(t.out))
	if !ok || w < 20 {
		w = 100
	}
	if h < 12 {
		h = 40
	}
	// Home, paint frame, reset attributes, clear anything below.
	fmt.Fprint(t.out, "\x1b[H"+t.frame(s, w, h, draining)+"\x1b[0m\x1b[J")
}

func (t *termUI) frame(s stats.Snapshot, w, h int, draining bool) string {
	cfg := t.cfg
	region := cfg.Region
	if region == "" {
		region = "-"
	}

	var lines []string
	add := func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) }

	add("\x1b[1mnomad-dispatcher\x1b[0m  %s  ns=%s  region=%s  job=\x1b[1m%s\x1b[0m",
		cfg.Address, cfg.Namespace, region, cfg.Job)
	add("rate=%d/%s  target=%.2f/s  max-inflight=%d  elapsed=%s",
		cfg.Rate, cfg.Interval, targetTP(cfg), cfg.MaxInflight, clock(s.Elapsed))
	add("")
	add("\x1b[1mattempted\x1b[0m %-9d \x1b[32msucceeded\x1b[0m %-9d \x1b[31mfailed\x1b[0m %-7d skipped %-7d in-flight %d",
		s.Attempted, s.Succeeded, s.Failed, s.Skipped, s.InFlight)
	add("throughput  %5.1f/s 1s   %5.1f/s 10s   %5.1f/s avg   %4.0f/s peak",
		s.TPInstant, s.TP10s, s.TPAvg, s.TPPeak)
	add("latency     min %s  avg %s  p50 %s  p95 %s  max %s",
		dur(s.LatMin), dur(s.LatAvg), dur(s.LatP50), dur(s.LatP95), dur(s.LatMax))
	add("success     %.1f%%   retries %d", s.SuccessRate, s.Retries)
	add("")
	if len(s.Errors) > 0 {
		add("errors      %s", errbreak(s.Errors))
		add("")
	}
	add("recent")

	footer := "Press Ctrl-C to stop"
	if draining {
		footer = "Draining in-flight work…  press Ctrl-C again to force quit"
	}

	// Fill the recent-events pane with whatever height is left above the footer.
	reserved := len(lines) + 2 // + blank line + footer
	avail := h - reserved
	if avail < 1 {
		avail = 1
	}
	n := avail
	if n > len(s.Recent) {
		n = len(s.Recent)
	}
	for i := 0; i < n; i++ {
		ev := s.Recent[i]
		mark := "\x1b[32m✓\x1b[0m"
		if !ev.Success {
			mark = "\x1b[31m✗\x1b[0m"
		}
		txt := ev.Text
		if txt == "" {
			txt = "(no dispatched id returned)"
		}
		add("  %s  %s  %s", ev.Time.Format("15:04:05.000"), mark, txt)
	}

	// Pad so the footer sits at the bottom of the screen.
	for len(lines) < h-1 {
		add("")
	}
	add("\x1b[2m%s\x1b[0m", footer)

	var b strings.Builder
	for i, ln := range lines {
		if i >= h {
			break
		}
		b.WriteString(clip(ln, w))
		b.WriteString("\x1b[K")
		if i < len(lines)-1 && i < h-1 {
			b.WriteString("\r\n")
		}
	}
	return b.String()
}

func fdOf(w io.Writer) uintptr {
	if f, ok := w.(*os.File); ok {
		return f.Fd()
	}
	return os.Stdout.Fd()
}
