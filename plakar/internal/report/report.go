// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

// Package report renders benchmark runs as a static site.
package report

import (
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"

	"github.com/PlakarKorp/QA/plakar/internal/bench"
)

//go:embed report.html
var page string

var tmpl = template.Must(template.New("report").Parse(page))

type view struct {
	Run *bench.Run
	// History is every run up to this one, oldest first, without its samples.
	History []*bench.Run
	// Runs leads from the page to the directory holding the runs.
	Runs string
	// Stacks tells if the raw stacks are next to the flame graphs. The published
	// report leaves them out.
	Stacks bool
}

// Write renders dir/<run>/index.html for each run, and the last one again as
// dir/index.html. The links are relative, so dir can be served from anywhere.
func Write(dir string) error {
	runs, err := bench.LoadAll(dir)
	if err != nil {
		return err
	}
	if len(runs) == 0 {
		return errors.New("no runs to report on")
	}
	var history []*bench.Run
	for i, r := range runs {
		history = append(history, withoutSamples(r))
		stacks, err := filepath.Glob(filepath.Join(dir, r.ID, "*.folded.gz"))
		if err != nil {
			return err
		}
		v := view{r, history, "../", len(stacks) > 0}
		if err := render(filepath.Join(dir, r.ID, "index.html"), v); err != nil {
			return err
		}
		if i == len(runs)-1 {
			v.Runs = ""
			return render(filepath.Join(dir, "index.html"), v)
		}
	}
	return nil
}

func withoutSamples(r *bench.Run) *bench.Run {
	c := *r
	c.Results = make([]bench.Result, len(r.Results))
	for i, res := range r.Results {
		res.Samples = nil
		c.Results[i] = res
	}
	return &c
}

// render replaces path in one step: a reader never sees half a page.
func render(path string, v view) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".index-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = tmpl.Execute(f, v)
	if err := errors.Join(err, f.Chmod(0o644), f.Close()); err != nil {
		return fmt.Errorf("render %s: %w", path, err)
	}
	return os.Rename(f.Name(), path)
}

// Summary prints the last run as a Markdown table.
func Summary(w io.Writer, dir string) error {
	runs, err := bench.LoadAll(dir)
	if err != nil {
		return err
	}
	if len(runs) == 0 {
		return errors.New("no runs to report on")
	}
	r := runs[len(runs)-1]
	fmt.Fprintf(w, "### plakar %s (`%s`)\n\n", r.Ref, r.Commit)
	fmt.Fprintln(w, "| scenario | operation | cpu | wall (s) | user (s) | sys (s) | peak RSS (MiB) | error |")
	fmt.Fprintln(w, "|---|---|--:|--:|--:|--:|--:|---|")
	for _, m := range r.Results {
		if _, err := fmt.Fprintf(w, "| %s | %s | %d | %.1f | %.1f | %.1f | %d | %s |\n",
			m.Scenario, m.Op, m.CPUs, m.Wall, m.User, m.Sys, m.PeakRSS>>20, m.Error); err != nil {
			return err
		}
	}
	return nil
}
