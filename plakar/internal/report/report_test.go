// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

package report_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PlakarKorp/QA/plakar/internal/bench"
	"github.com/PlakarKorp/QA/plakar/internal/report"
)

func save(t *testing.T, dir, id string, day int, wall float64) {
	t.Helper()
	r := &bench.Run{
		ID: id, Commit: id + "-commit", Ref: "main",
		Started: time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC),
		Results: []bench.Result{{
			Scenario: "fs-fs", Op: "check", CPUs: 16, Wall: wall, Error: "</script><b>",
			Samples: []bench.Sample{{T: 0.5, RSS: map[string]uint64{"plakar": 1}}},
		}},
	}
	if err := os.MkdirAll(filepath.Join(dir, id), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(filepath.Join(dir, id)); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, elem ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(elem...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestWrite(t *testing.T) {
	dir := t.TempDir()
	save(t, dir, "newer", 2, 20)
	save(t, dir, "older", 1, 10)
	if err := report.Write(dir); err != nil {
		t.Fatal(err)
	}

	latest := read(t, dir, "index.html")
	if !strings.Contains(latest, "newer-commit") || !strings.Contains(latest, "older-commit") {
		t.Error("the front page must show the last run and its history")
	}
	if strings.Contains(latest, "</script><b>") {
		t.Error("run data reached the page unescaped")
	}
	if older := read(t, dir, "older", "index.html"); strings.Contains(older, "newer-commit") {
		t.Error("a run's page must not know later runs")
	}
}

func TestWriteStacks(t *testing.T) {
	dir := t.TempDir()
	save(t, dir, "without", 1, 10)
	save(t, dir, "with", 2, 20)
	if err := os.WriteFile(filepath.Join(dir, "with", "fs-fs-check-cpu16.folded.gz"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := report.Write(dir); err != nil {
		t.Fatal(err)
	}
	for run, want := range map[string]string{"with": "stacks =  true", "without": "stacks =  false"} {
		if !strings.Contains(read(t, dir, run, "index.html"), want) {
			t.Errorf("the page of the run %q lacks %q", run, want)
		}
	}
}

func TestWriteNoRuns(t *testing.T) {
	if err := report.Write(t.TempDir()); err == nil {
		t.Error("an empty directory gave no error")
	}
}

func TestSummary(t *testing.T) {
	dir := t.TempDir()
	save(t, dir, "older", 1, 10)
	save(t, dir, "newer", 2, 20)
	var out strings.Builder
	if err := report.Summary(&out, dir); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "| fs-fs | check | 16 | 20.0 |") {
		t.Errorf("the last run is missing from:\n%s", out.String())
	}
}
