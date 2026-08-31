// Package dispatch contains the ticking scheduler and bounded worker pool that
// drive dispatch load. See specs/dispatch-rate-control/spec.md and
// specs/job-dispatch/spec.md.
package dispatch

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/mcquillan/nomad-dispatcher/internal/config"
	"github.com/mcquillan/nomad-dispatcher/internal/nomad"
	"github.com/mcquillan/nomad-dispatcher/internal/stats"
)

// Client is the slice of *nomad.Client that the dispatcher needs. It is an
// interface so tests can substitute a fake.
type Client interface {
	DispatchJob(ctx context.Context, jobID string, req nomad.DispatchRequest) (*nomad.DispatchResult, int, error)
}

// Dispatcher owns a run.
type Dispatcher struct {
	cfg    *config.Config
	client Client
	agg    *stats.Aggregator
}

// New builds a Dispatcher.
func New(cfg *config.Config, client Client, agg *stats.Aggregator) *Dispatcher {
	return &Dispatcher{cfg: cfg, client: client, agg: agg}
}

// Run drives the schedule until ctx is cancelled or a --count / --duration stop
// condition is reached, then drains in-flight work within --drain-timeout. It
// returns only once every worker has settled.
func (d *Dispatcher) Run(ctx context.Context) {
	cfg := d.cfg

	// Workers run on their own context so that cancelling the caller's ctx
	// (Ctrl-C) begins graceful shutdown while in-flight requests keep going
	// until the drain deadline.
	workerCtx, cancelWorkers := context.WithCancel(context.Background())
	defer cancelWorkers()

	sem := make(chan struct{}, cfg.MaxInflight)
	var wg sync.WaitGroup
	var seq, started int64

	launch := func() {
		seq++
		started++
		s := seq
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			d.dispatchOne(workerCtx, s)
		}()
	}

	ticker := time.NewTicker(cfg.Interval)
	defer ticker.Stop()

	var deadline <-chan time.Time
	if cfg.Duration > 0 {
		t := time.NewTimer(cfg.Duration)
		defer t.Stop()
		deadline = t.C
	}

schedule:
	for {
		select {
		case <-ctx.Done():
			break schedule
		case <-deadline:
			break schedule
		case <-ticker.C:
			want := cfg.Rate
			if cfg.Count > 0 {
				remaining := cfg.Count - started
				if remaining <= 0 {
					break schedule
				}
				if int64(want) > remaining {
					want = int(remaining)
				}
			}

		inner:
			for i := 0; i < want; i++ {
				if cfg.NoSkip {
					select {
					case sem <- struct{}{}:
						launch()
					case <-ctx.Done():
						break schedule
					}
					continue
				}
				select {
				case sem <- struct{}{}:
					launch()
				default:
					d.agg.AddSkipped(want - i)
					break inner
				}
			}

			if cfg.Count > 0 && started >= cfg.Count {
				break schedule
			}
		}
	}

	// Drain.
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()

	if cfg.DrainTimeout <= 0 {
		cancelWorkers()
		<-done
		return
	}
	select {
	case <-done:
	case <-time.After(cfg.DrainTimeout):
		cancelWorkers()
		<-done
	}
}

func (d *Dispatcher) dispatchOne(ctx context.Context, seq int64) {
	cfg := d.cfg
	d.agg.IncInflight()
	defer d.agg.DecInflight()

	req := nomad.DispatchRequest{Meta: cfg.Meta, Payload: cfg.Payload}
	if cfg.IdempotencyPrefix != "" {
		req.IdempotencyToken = fmt.Sprintf("%s-%d", cfg.IdempotencyPrefix, seq)
	}

	startedAt := time.Now()
	res, retries, err := d.client.DispatchJob(ctx, cfg.Job, req)
	latency := time.Since(startedAt)

	r := stats.Result{Seq: seq, Start: startedAt, Latency: latency, Retries: retries}
	if err != nil {
		r.Success = false
		r.Class = stats.ParseClass(nomad.ErrorClass(err))
		r.Message = err.Error()
	} else {
		r.Success = true
		if res != nil {
			r.DispatchedJobID = res.DispatchedJobID
			r.EvalID = res.EvalID
		}
	}
	d.agg.Record(r)
}
