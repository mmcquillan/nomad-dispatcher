package stats

import (
	"testing"
	"time"
)

func TestRecordCountersAndSuccessRate(t *testing.T) {
	a := NewAggregator()
	a.Start()

	for i := 0; i < 8; i++ {
		a.Record(Result{Success: true, Latency: 10 * time.Millisecond, DispatchedJobID: "j"})
	}
	for i := 0; i < 2; i++ {
		a.Record(Result{Success: false, Latency: 5 * time.Millisecond, Class: Class5xx, Message: "boom"})
	}

	s := a.Snapshot()
	if s.Attempted != 10 || s.Succeeded != 8 || s.Failed != 2 {
		t.Fatalf("counters: %+v", s)
	}
	if s.SuccessRate < 79.9 || s.SuccessRate > 80.1 {
		t.Fatalf("success rate = %.2f, want 80", s.SuccessRate)
	}
	if s.Errors[Class5xx] != 2 {
		t.Fatalf("error breakdown = %v", s.Errors)
	}
}

func TestSkippedAndInflight(t *testing.T) {
	a := NewAggregator()
	a.Start()
	a.IncInflight()
	a.IncInflight()
	a.DecInflight()
	a.AddSkipped(5)
	a.AddSkipped(0) // no-op

	s := a.Snapshot()
	if s.InFlight != 1 {
		t.Fatalf("in-flight = %d, want 1", s.InFlight)
	}
	if s.Skipped != 5 {
		t.Fatalf("skipped = %d, want 5", s.Skipped)
	}
}

func TestLatencyStats(t *testing.T) {
	a := NewAggregator()
	a.Start()
	for _, ms := range []int{10, 20, 30, 40, 50, 60, 70, 80, 90, 100} {
		a.Record(Result{Success: true, Latency: time.Duration(ms) * time.Millisecond})
	}
	s := a.Snapshot()
	if s.LatMin != 10*time.Millisecond {
		t.Fatalf("min = %s", s.LatMin)
	}
	if s.LatMax != 100*time.Millisecond {
		t.Fatalf("max = %s", s.LatMax)
	}
	if s.LatP50 < 40*time.Millisecond || s.LatP50 > 60*time.Millisecond {
		t.Fatalf("p50 = %s, want ~50ms", s.LatP50)
	}
	if s.LatP95 < s.LatP50 {
		t.Fatalf("p95 (%s) should be >= p50 (%s)", s.LatP95, s.LatP50)
	}
}

func TestRecentEventsNewestFirst(t *testing.T) {
	a := NewAggregator()
	a.Start()
	a.Record(Result{Success: true, DispatchedJobID: "first"})
	a.Record(Result{Success: false, Class: ClassTimeout, Message: "slow"})

	s := a.Snapshot()
	if len(s.Recent) != 2 {
		t.Fatalf("recent len = %d", len(s.Recent))
	}
	if s.Recent[0].Success {
		t.Fatalf("newest event should be the failure, got %+v", s.Recent[0])
	}
	if s.Recent[1].Text != "first" {
		t.Fatalf("oldest event text = %q", s.Recent[1].Text)
	}
}

func TestRetriesAccumulate(t *testing.T) {
	a := NewAggregator()
	a.Start()
	a.Record(Result{Success: true, Retries: 2})
	a.Record(Result{Success: true, Retries: 3})
	if got := a.Snapshot().Retries; got != 5 {
		t.Fatalf("retries = %d, want 5", got)
	}
}
