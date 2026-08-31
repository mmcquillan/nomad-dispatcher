package ui

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/mcquillan/nomad-dispatcher/internal/config"
	"github.com/mcquillan/nomad-dispatcher/internal/stats"
)

type plainUI struct {
	cfg *config.Config
	out io.Writer
}

func newPlainUI(cfg *config.Config, out io.Writer) *plainUI { return &plainUI{cfg: cfg, out: out} }

func (p *plainUI) Cleanup() {}

func (p *plainUI) Run(ctx context.Context, done <-chan struct{}, agg *stats.Aggregator) {
	iv := p.cfg.LogInterval
	if iv <= 0 {
		iv = 5 * time.Second
	}
	fmt.Fprintf(p.out, "%s starting job=%s addr=%s ns=%s rate=%d/%s target=%.2f/s max-inflight=%d\n",
		ts(time.Now()), p.cfg.Job, p.cfg.Address, p.cfg.Namespace,
		p.cfg.Rate, p.cfg.Interval, targetTP(p.cfg), p.cfg.MaxInflight)

	t := time.NewTicker(iv)
	defer t.Stop()

	ctxDone := ctx.Done()
	for {
		select {
		case <-done:
			p.emit(agg.Snapshot(), "final")
			return
		case <-ctxDone:
			ctxDone = nil // fire once
			fmt.Fprintf(p.out, "%s draining in-flight work\n", ts(time.Now()))
		case <-t.C:
			p.emit(agg.Snapshot(), "progress")
		}
	}
}

func (p *plainUI) emit(s stats.Snapshot, tag string) {
	fmt.Fprintf(p.out,
		"%s %-8s attempted=%d succeeded=%d failed=%d skipped=%d in-flight=%d tput=%.1f/s p95=%s\n",
		ts(time.Now()), tag, s.Attempted, s.Succeeded, s.Failed, s.Skipped, s.InFlight, s.TP10s, dur(s.LatP95))
}
