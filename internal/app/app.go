// Package app wires configuration, the Nomad client, the dispatch scheduler, the
// stats aggregator, the UI, and signal handling into a single run. See
// specs/lifecycle/spec.md.
package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/mcquillan/nomad-dispatcher/internal/config"
	"github.com/mcquillan/nomad-dispatcher/internal/dispatch"
	"github.com/mcquillan/nomad-dispatcher/internal/nomad"
	"github.com/mcquillan/nomad-dispatcher/internal/stats"
	"github.com/mcquillan/nomad-dispatcher/internal/ui"
)

// Run executes a dispatch run and returns the process exit code:
//
//	0   ran and stopped cleanly (Ctrl-C or a --count/--duration limit)
//	1   configuration or startup error
//	2   --strict set and at least one dispatch failed
//	130 forced exit via a second interrupt (handled inline via os.Exit)
func Run(cfg *config.Config) int {
	if cfg.PayloadFromStdin {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintln(os.Stderr, "nomad-dispatcher: reading payload from stdin: "+err.Error())
			return 1
		}
		cfg.Payload = data
	}

	client, err := nomad.New(nomad.Params{
		Address:       cfg.Address,
		Namespace:     cfg.Namespace,
		Region:        cfg.Region,
		Token:         cfg.Token,
		CACert:        cfg.CACert,
		ClientCert:    cfg.ClientCert,
		ClientKey:     cfg.ClientKey,
		TLSSkipVerify: cfg.TLSSkipVerify,
		Timeout:       cfg.Timeout,
		RetryMax:      cfg.RetryMax,
		RetryCap:      cfg.RetryCap,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "nomad-dispatcher: "+err.Error())
		return 1
	}

	// Precondition: the target job must exist, be reachable with this token,
	// and be a parameterized job.
	checkCtx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
	info, err := client.JobInfo(checkCtx, cfg.Job)
	cancel()
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"nomad-dispatcher: cannot read job %q in namespace %q: %s\n",
			cfg.Job, cfg.Namespace, err.Error())
		return 1
	}
	if !info.Parameterized {
		fmt.Fprintf(os.Stderr,
			"nomad-dispatcher: job %q is not a parameterized job; only parameterized jobs can be dispatched\n",
			cfg.Job)
		return 1
	}

	agg := stats.NewAggregator()
	disp := dispatch.New(cfg, client, agg)
	screen := ui.New(cfg, os.Stdout)

	sigCh := make(chan os.Signal, 4)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	ctx, cancelCtx := context.WithCancel(context.Background())
	defer cancelCtx()

	go func() {
		<-sigCh
		cancelCtx() // first signal: begin graceful shutdown
		<-sigCh
		screen.Cleanup() // second signal: force exit
		fmt.Fprintln(os.Stderr, "\nnomad-dispatcher: forced exit")
		os.Exit(130)
	}()

	agg.Start()

	done := make(chan struct{})
	go func() {
		disp.Run(ctx)
		close(done)
	}()

	runScreen(screen, ctx, done, agg, cfg)

	final := agg.Snapshot()
	ui.PrintSummary(os.Stdout, cfg, final)
	if cfg.SummaryJSON != "" {
		if err := ui.WriteSummaryJSON(cfg.SummaryJSON, cfg, final); err != nil {
			fmt.Fprintln(os.Stderr, "nomad-dispatcher: writing summary JSON: "+err.Error())
		} else {
			fmt.Fprintf(os.Stderr, "nomad-dispatcher: summary written to %s\n", cfg.SummaryJSON)
		}
	}

	if cfg.Strict && final.Failed > 0 {
		return 2
	}
	return 0
}

// runScreen renders progress, guaranteeing the terminal is restored and a
// partial summary is emitted even if the render loop panics.
func runScreen(screen ui.UI, ctx context.Context, done <-chan struct{}, agg *stats.Aggregator, cfg *config.Config) {
	defer func() {
		if r := recover(); r != nil {
			screen.Cleanup()
			fmt.Fprintf(os.Stderr, "\nnomad-dispatcher: panic: %v\n", r)
			ui.PrintSummary(os.Stderr, cfg, agg.Snapshot())
			panic(r)
		}
	}()
	screen.Run(ctx, done, agg)
}
