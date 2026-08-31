package dispatch

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/mcquillan/nomad-dispatcher/internal/config"
	"github.com/mcquillan/nomad-dispatcher/internal/nomad"
	"github.com/mcquillan/nomad-dispatcher/internal/stats"
)

type fakeClient struct {
	mu    sync.Mutex
	calls int
	fn    func(ctx context.Context, req nomad.DispatchRequest) (*nomad.DispatchResult, int, error)
}

func (f *fakeClient) DispatchJob(ctx context.Context, _ string, req nomad.DispatchRequest) (*nomad.DispatchResult, int, error) {
	f.mu.Lock()
	f.calls++
	fn := f.fn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return &nomad.DispatchResult{DispatchedJobID: "job/dispatch-1"}, 0, nil
}

func baseCfg() *config.Config {
	return &config.Config{
		Job:          "x",
		Rate:         3,
		Interval:     10 * time.Millisecond,
		MaxInflight:  16,
		DrainTimeout: time.Second,
	}
}

func TestCountLimitStopsRun(t *testing.T) {
	cfg := baseCfg()
	cfg.Count = 10
	agg := stats.NewAggregator()
	agg.Start()

	d := New(cfg, &fakeClient{}, agg)

	doneAt := make(chan struct{})
	go func() { d.Run(context.Background()); close(doneAt) }()

	select {
	case <-doneAt:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop after reaching --count")
	}

	if got := agg.Snapshot().Attempted; got != 10 {
		t.Fatalf("attempted = %d, want exactly 10", got)
	}
}

func TestDurationLimitStopsRun(t *testing.T) {
	cfg := baseCfg()
	cfg.Duration = 60 * time.Millisecond
	agg := stats.NewAggregator()
	agg.Start()
	d := New(cfg, &fakeClient{}, agg)

	start := time.Now()
	d.Run(context.Background())
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Run took %s, expected to stop shortly after --duration", elapsed)
	}
	if agg.Snapshot().Attempted == 0 {
		t.Fatal("expected some dispatches before the duration limit")
	}
}

func TestBackpressureSkips(t *testing.T) {
	release := make(chan struct{})
	fc := &fakeClient{fn: func(ctx context.Context, _ nomad.DispatchRequest) (*nomad.DispatchResult, int, error) {
		select {
		case <-release:
		case <-ctx.Done():
			return nil, 0, ctx.Err()
		}
		return &nomad.DispatchResult{}, 0, nil
	}}
	cfg := baseCfg()
	cfg.Rate = 5
	cfg.MaxInflight = 1
	cfg.DrainTimeout = 100 * time.Millisecond
	agg := stats.NewAggregator()
	agg.Start()
	d := New(cfg, fc, agg)

	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	d.Run(ctx) // ctx expires -> drain -> drain-timeout cancels the blocked worker

	close(release)
	s := agg.Snapshot()
	if s.Skipped == 0 {
		t.Fatalf("expected skipped > 0 under backpressure, got %+v", s)
	}
	if s.InFlight != 0 {
		t.Fatalf("in-flight should be drained to 0, got %d", s.InFlight)
	}
}

func TestNoSkipDoesNotSkip(t *testing.T) {
	cfg := baseCfg()
	cfg.Rate = 5
	cfg.MaxInflight = 1
	cfg.NoSkip = true
	agg := stats.NewAggregator()
	agg.Start()
	d := New(cfg, &fakeClient{}, agg) // instant success

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	d.Run(ctx)

	if got := agg.Snapshot().Skipped; got != 0 {
		t.Fatalf("skipped = %d, want 0 with --no-skip", got)
	}
}

func TestDrainCompletesInflight(t *testing.T) {
	fc := &fakeClient{fn: func(ctx context.Context, _ nomad.DispatchRequest) (*nomad.DispatchResult, int, error) {
		select {
		case <-time.After(30 * time.Millisecond):
			return &nomad.DispatchResult{DispatchedJobID: "late"}, 0, nil
		case <-ctx.Done():
			return nil, 0, ctx.Err()
		}
	}}
	cfg := baseCfg()
	cfg.Rate = 2
	cfg.MaxInflight = 8
	cfg.DrainTimeout = 500 * time.Millisecond
	agg := stats.NewAggregator()
	agg.Start()
	d := New(cfg, fc, agg)

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	d.Run(ctx)

	s := agg.Snapshot()
	if s.Succeeded == 0 {
		t.Fatalf("expected in-flight dispatches to finish during drain, got %+v", s)
	}
	if s.InFlight != 0 {
		t.Fatalf("in-flight = %d after drain, want 0", s.InFlight)
	}
}

func TestDrainTimeoutCancelsInflight(t *testing.T) {
	fc := &fakeClient{fn: func(ctx context.Context, _ nomad.DispatchRequest) (*nomad.DispatchResult, int, error) {
		select {
		case <-time.After(5 * time.Second):
			return &nomad.DispatchResult{}, 0, nil
		case <-ctx.Done():
			return nil, 0, context.Canceled
		}
	}}
	cfg := baseCfg()
	cfg.Rate = 2
	cfg.MaxInflight = 8
	cfg.DrainTimeout = 40 * time.Millisecond
	agg := stats.NewAggregator()
	agg.Start()
	d := New(cfg, fc, agg)

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()

	start := time.Now()
	d.Run(ctx)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Run blocked for %s; drain timeout should have cancelled workers", elapsed)
	}

	s := agg.Snapshot()
	if s.Failed == 0 || s.Errors[stats.ClassCancelled] == 0 {
		t.Fatalf("expected cancelled failures after drain timeout, got %+v", s)
	}
}

func TestBurstRateApproxThroughput(t *testing.T) {
	cfg := baseCfg()
	cfg.Rate = 3
	cfg.Interval = 20 * time.Millisecond
	cfg.MaxInflight = 32
	agg := stats.NewAggregator()
	agg.Start()
	d := New(cfg, &fakeClient{}, agg)

	ctx, cancel := context.WithTimeout(context.Background(), 110*time.Millisecond)
	defer cancel()
	d.Run(ctx)

	got := agg.Snapshot().Attempted
	if got < 6 || got > 60 {
		t.Fatalf("attempted = %d, expected roughly rate*ticks (3 per 20ms over ~100ms)", got)
	}
}

func TestIdempotencyTokenSequenced(t *testing.T) {
	var tokens []string
	var mu sync.Mutex
	fc := &fakeClient{fn: func(_ context.Context, req nomad.DispatchRequest) (*nomad.DispatchResult, int, error) {
		mu.Lock()
		tokens = append(tokens, req.IdempotencyToken)
		mu.Unlock()
		return &nomad.DispatchResult{}, 0, nil
	}}
	cfg := baseCfg()
	cfg.Rate = 2
	cfg.Count = 4
	cfg.IdempotencyPrefix = "soak"
	agg := stats.NewAggregator()
	agg.Start()
	New(cfg, fc, agg).Run(context.Background())

	mu.Lock()
	defer mu.Unlock()
	if len(tokens) != 4 {
		t.Fatalf("got %d tokens: %v", len(tokens), tokens)
	}
	seen := map[string]bool{}
	for _, tok := range tokens {
		seen[tok] = true
	}
	for _, want := range []string{"soak-1", "soak-2", "soak-3", "soak-4"} {
		if !seen[want] {
			t.Fatalf("missing idempotency token %q in %v", want, tokens)
		}
	}
}
