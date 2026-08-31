// Command nomad-dispatcher repeatedly dispatches a Nomad parameterized job
// through the Nomad HTTP API at a controlled frequency and rate, showing live
// progress in a terminal UI until interrupted with Ctrl-C.
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/mcquillan/nomad-dispatcher/internal/app"
	"github.com/mcquillan/nomad-dispatcher/internal/config"
)

// Build metadata, overridable via -ldflags "-X main.version=...".
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	cfg, output, err := config.Parse(os.Args[1:], os.Getenv, config.BuildInfo{
		Version: version,
		Commit:  commit,
		Date:    date,
	})
	if output != "" {
		fmt.Print(output)
	}
	if errors.Is(err, config.ErrExit) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "nomad-dispatcher: "+err.Error())
		os.Exit(1)
	}
	os.Exit(app.Run(cfg))
}
