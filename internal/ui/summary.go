package ui

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/mcquillan/nomad-dispatcher/internal/config"
	"github.com/mcquillan/nomad-dispatcher/internal/stats"
)

// PrintSummary writes the human-readable end-of-run summary.
func PrintSummary(w io.Writer, cfg *config.Config, s stats.Snapshot) {
	fmt.Fprintln(w)
	fmt.Fprintln(w, "── nomad-dispatcher summary ─────────────────────────────")
	fmt.Fprintf(w, "  job            %s (ns=%s)\n", cfg.Job, cfg.Namespace)
	fmt.Fprintf(w, "  duration       %s\n", clock(s.Elapsed))
	fmt.Fprintf(w, "  attempted      %d\n", s.Attempted)
	fmt.Fprintf(w, "  succeeded      %d\n", s.Succeeded)
	fmt.Fprintf(w, "  failed         %d\n", s.Failed)
	fmt.Fprintf(w, "  skipped        %d\n", s.Skipped)
	fmt.Fprintf(w, "  retries        %d\n", s.Retries)
	fmt.Fprintf(w, "  success rate   %.1f%%\n", s.SuccessRate)
	fmt.Fprintf(w, "  throughput     avg %.2f/s   peak %.0f/s\n", s.TPAvg, s.TPPeak)
	fmt.Fprintf(w, "  latency        min %s  avg %s  p50 %s  p95 %s  max %s\n",
		dur(s.LatMin), dur(s.LatAvg), dur(s.LatP50), dur(s.LatP95), dur(s.LatMax))
	if len(s.Errors) > 0 {
		fmt.Fprintf(w, "  errors         %s\n", errbreak(s.Errors))
	}
	fmt.Fprintln(w, "────────────────────────────────────────────────────────")
}

// WriteSummaryJSON writes the same metrics as a JSON object.
func WriteSummaryJSON(path string, cfg *config.Config, s stats.Snapshot) error {
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	errs := make(map[string]int64, len(s.Errors))
	for k, v := range s.Errors {
		errs[string(k)] = v
	}
	payload := map[string]any{
		"job":                     cfg.Job,
		"namespace":               cfg.Namespace,
		"address":                 cfg.Address,
		"duration_seconds":        s.Elapsed.Seconds(),
		"attempted":               s.Attempted,
		"succeeded":               s.Succeeded,
		"failed":                  s.Failed,
		"skipped":                 s.Skipped,
		"retries":                 s.Retries,
		"success_rate_pct":        s.SuccessRate,
		"throughput_avg_per_sec":  s.TPAvg,
		"throughput_peak_per_sec": s.TPPeak,
		"latency_ms": map[string]float64{
			"min": ms(s.LatMin), "avg": ms(s.LatAvg),
			"p50": ms(s.LatP50), "p95": ms(s.LatP95), "max": ms(s.LatMax),
		},
		"errors": errs,
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}
