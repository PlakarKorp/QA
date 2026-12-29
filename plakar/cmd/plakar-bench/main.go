// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

//go:build linux

// plakar-bench profiles plakar and reports on them.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/PlakarKorp/QA/plakar/internal/bench"
	"github.com/PlakarKorp/QA/plakar/internal/report"
)

const usage = `usage:
  plakar-bench run [-ref ref] [-scenarios list] [-cpus list]   measure, then report
  plakar-bench report                                          rebuild the report
  plakar-bench summary                                         print the last run, as Markdown`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "plakar-bench: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	fs := flag.NewFlagSet(args[0], flag.ExitOnError)
	root := fs.String("root", "/data/bench", "the directory rig/install.sh set up")
	ref := fs.String("ref", "main", "the plakar branch, tag, commit or refs/pull/N/head to measure")
	scenarios := fs.String("scenarios", strings.Join(bench.Scenarios, ","), "comma-separated scenarios")
	cpus := fs.String("cpus", fmt.Sprintf("%d,1", runtime.NumCPU()), "comma-separated values for plakar's -cpu")
	timeout := fs.Duration("timeout", 3*time.Hour, "how long one operation may take")
	fs.Parse(args[1:])

	r := &bench.Runner{Root: *root, Ref: *ref, Scenarios: strings.Split(*scenarios, ","), Timeout: *timeout}
	switch args[0] {
	case "run":
		for _, s := range strings.Split(*cpus, ",") {
			n, err := strconv.Atoi(s)
			if err != nil {
				return fmt.Errorf("parse -cpus: %w", err)
			}
			r.CPUs = append(r.CPUs, n)
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		res, err := r.Run(ctx)
		if err != nil {
			return err
		}
		if err := report.Write(r.Results()); err != nil {
			return err
		}
		for _, m := range res.Results {
			if m.Error != "" {
				return fmt.Errorf("%s failed: %s", m.Name(), m.Error)
			}
		}
		return nil
	case "report":
		return report.Write(r.Results())
	case "summary":
		return report.Summary(os.Stdout, r.Results())
	}
	return errors.New(usage)
}
