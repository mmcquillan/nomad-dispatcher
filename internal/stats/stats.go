// Package stats aggregates per-dispatch results into the live and final metrics
// that the UI and summary render. All exported methods are safe for concurrent
// use.
package stats

import (
	"math"
	"math/rand"
	"sort"
	"sync"
	"time"
)

// Class is a coarse failure category.
type Class string

const (
	ClassTimeout    Class = "timeout"
	Class4xx        Class = "4xx"
	Class5xx        Class = "5xx"
	ClassConnection Class = "connection"
	ClassCancelled  Class = "cancelled"
	ClassOther      Class = "other"
)

// ParseClass converts a class string (e.g. from nomad.ErrorClass) to a Class.
func ParseClass(s string) Class {
	switch s {
	case "timeout":
		return ClassTimeout
	case "4xx":
		return Class4xx
	case "5xx":
		return Class5xx
	case "connection":
		return ClassConnection
	case "cancelled":
		return ClassCancelled
	default:
		return ClassOther
	}
}

// Result is one completed dispatch attempt.
type Result struct {
	Seq             int64
	Start           time.Time
	Latency         time.Duration
	Success         bool
	Retries         int
	Class           Class  // set when !Success
	Message         string // set when !Success
	DispatchedJobID string // set when Success
	EvalID          string // set when Success
}

// Event is a compact record for the UI's recent-events pane.
type Event struct {
	Time    time.Time
	Success bool
	Text    string
}

// Snapshot is an immutable view of the aggregator at one instant.
type Snapshot struct {
	Started     time.Time
	Elapsed     time.Duration
	Attempted   int64
	Succeeded   int64
	Failed      int64
	Skipped     int64
	InFlight    int64
	Retries     int64
	SuccessRate float64

	TPInstant float64 // completions in the last 1s
	TP10s     float64 // completions/sec over the last 10s window
	TPAvg     float64 // completions/sec over the whole run
	TPPeak    float64 // highest completions in any 1s wall-clock bucket

	LatMin time.Duration
	LatAvg time.Duration
	LatP50 time.Duration
	LatP95 time.Duration
	LatMax time.Duration

	Errors map[Class]int64
	Recent []Event // newest first
}

const (
	reservoirCap = 4096
	recentCap    = 256
	tpWindow     = 10 * time.Second
)

// Aggregator accumulates Results.
type Aggregator struct {
	mu sync.Mutex

	started  time.Time
	hasStart bool

	attempted int64
	succeeded int64
	failed    int64
	skipped   int64
	inFlight  int64
	retries   int64

	latN   int64
	latSum time.Duration
	latMin time.Duration
	latMax time.Duration
	sample []time.Duration

	errors map[Class]int64
	recent []Event // oldest first

	completions []time.Time // recent completion times, pruned to tpWindow
	secBucket   int64
	secCount    float64
	peakPerSec  float64

	rnd *rand.Rand
}

// NewAggregator returns a ready aggregator.
func NewAggregator() *Aggregator {
	return &Aggregator{
		errors: map[Class]int64{},
		rnd:    rand.New(rand.NewSource(time.Now().UnixNano())), //nolint:gosec // not security-sensitive
	}
}

// Start records the run start time (first call wins).
func (a *Aggregator) Start() {
	a.mu.Lock()
	if !a.hasStart {
		a.started = time.Now()
		a.hasStart = true
	}
	a.mu.Unlock()
}

// IncInflight / DecInflight track outstanding dispatch requests.
func (a *Aggregator) IncInflight() {
	a.mu.Lock()
	a.inFlight++
	a.mu.Unlock()
}

func (a *Aggregator) DecInflight() {
	a.mu.Lock()
	if a.inFlight > 0 {
		a.inFlight--
	}
	a.mu.Unlock()
}

// AddSkipped records n dispatches that a tick could not start due to backpressure.
func (a *Aggregator) AddSkipped(n int) {
	if n <= 0 {
		return
	}
	a.mu.Lock()
	a.skipped += int64(n)
	a.mu.Unlock()
}

// Record folds one completed attempt into the aggregate.
func (a *Aggregator) Record(r Result) {
	a.mu.Lock()
	defer a.mu.Unlock()

	now := time.Now()
	a.attempted++
	a.retries += int64(r.Retries)

	if r.Success {
		a.succeeded++
	} else {
		a.failed++
		c := r.Class
		if c == "" {
			c = ClassOther
		}
		a.errors[c]++
	}

	if r.Latency > 0 {
		if a.latN == 0 || r.Latency < a.latMin {
			a.latMin = r.Latency
		}
		if r.Latency > a.latMax {
			a.latMax = r.Latency
		}
		a.latSum += r.Latency
		a.latN++
		if len(a.sample) < reservoirCap {
			a.sample = append(a.sample, r.Latency)
		} else if j := a.rnd.Int63n(a.latN); j < int64(reservoirCap) {
			a.sample[j] = r.Latency
		}
	}

	a.completions = append(a.completions, now)
	cut := now.Add(-tpWindow)
	drop := 0
	for drop < len(a.completions) && a.completions[drop].Before(cut) {
		drop++
	}
	if drop > 0 {
		a.completions = a.completions[drop:]
	}

	if sec := now.Unix(); sec != a.secBucket {
		a.secBucket = sec
		a.secCount = 0
	}
	a.secCount++
	if a.secCount > a.peakPerSec {
		a.peakPerSec = a.secCount
	}

	ev := Event{Time: now, Success: r.Success}
	if r.Success {
		ev.Text = r.DispatchedJobID
	} else {
		ev.Text = string(classOrOther(r.Class)) + ": " + r.Message
	}
	a.recent = append(a.recent, ev)
	if len(a.recent) > recentCap {
		a.recent = a.recent[len(a.recent)-recentCap:]
	}
}

// Snapshot returns a consistent copy of the current metrics.
func (a *Aggregator) Snapshot() Snapshot {
	a.mu.Lock()
	defer a.mu.Unlock()

	now := time.Now()
	var elapsed time.Duration
	if a.hasStart {
		elapsed = now.Sub(a.started)
	}

	s := Snapshot{
		Started:   a.started,
		Elapsed:   elapsed,
		Attempted: a.attempted,
		Succeeded: a.succeeded,
		Failed:    a.failed,
		Skipped:   a.skipped,
		InFlight:  a.inFlight,
		Retries:   a.retries,
		LatMin:    a.latMin,
		LatMax:    a.latMax,
		TPPeak:    a.peakPerSec,
		Errors:    make(map[Class]int64, len(a.errors)),
	}
	for k, v := range a.errors {
		s.Errors[k] = v
	}

	done := a.succeeded + a.failed
	if done > 0 {
		s.SuccessRate = float64(a.succeeded) / float64(done) * 100
	}
	if a.latN > 0 {
		s.LatAvg = a.latSum / time.Duration(a.latN)
		s.LatP50 = percentile(a.sample, 50)
		s.LatP95 = percentile(a.sample, 95)
	}
	if elapsed > 0 {
		s.TPAvg = float64(done) / elapsed.Seconds()
	}

	cut1 := now.Add(-time.Second)
	cut10 := now.Add(-tpWindow)
	var n1, n10 int
	for _, t := range a.completions {
		if t.After(cut10) {
			n10++
			if t.After(cut1) {
				n1++
			}
		}
	}
	s.TPInstant = float64(n1)
	win := tpWindow.Seconds()
	if elapsed > 0 && elapsed < tpWindow {
		win = elapsed.Seconds()
	}
	if win > 0 {
		s.TP10s = float64(n10) / win
	}

	s.Recent = make([]Event, len(a.recent))
	for i, ev := range a.recent {
		s.Recent[len(a.recent)-1-i] = ev
	}
	return s
}

func classOrOther(c Class) Class {
	if c == "" {
		return ClassOther
	}
	return c
}

func percentile(samples []time.Duration, p float64) time.Duration {
	if len(samples) == 0 {
		return 0
	}
	cp := make([]time.Duration, len(samples))
	copy(cp, samples)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	rank := int(math.Ceil(p/100*float64(len(cp)))) - 1
	if rank < 0 {
		rank = 0
	}
	if rank >= len(cp) {
		rank = len(cp) - 1
	}
	return cp[rank]
}
