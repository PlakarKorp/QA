// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

// Package bench measures plakar backups: time, memory, CPU usage and stacks.
package bench

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Run is one pass over every scenario with one build of plakar.
type Run struct {
	ID      string    `json:"id"`
	Started time.Time `json:"started"`
	Ref     string    `json:"ref"`
	Commit  string    `json:"commit"`
	Version string    `json:"version"`
	Kloset  string    `json:"kloset"`
	S3      string    `json:"s3"`
	Host    Host      `json:"host"`
	Corpus  Corpus    `json:"corpus"`
	Results []Result  `json:"results"`
}

// Host describes the machine a run was measured on.
type Host struct {
	CPUs   int    `json:"cpus"`
	Model  string `json:"model"`
	Memory uint64 `json:"memory"`
	Kernel string `json:"kernel"`
	OS     string `json:"os"`
	FS     string `json:"fs"`
}

// Corpus describes the data that was backed up.
type Corpus struct {
	Commit string `json:"commit"`
	Files  int64  `json:"files"`
	Bytes  int64  `json:"bytes"`
}

// Result is one measured operation. Times are in seconds, sizes in bytes.
type Result struct {
	Scenario string  `json:"scenario"`
	Op       string  `json:"op"`
	CPUs     int     `json:"cpus"`
	Wall     float64 `json:"wall"`
	User     float64 `json:"user"`
	Sys      float64 `json:"sys"`
	PeakRSS  uint64  `json:"peak_rss"`
	// Size is what the operation left behind: the store after a backup, the
	// files after a restore, the peer store after a sync.
	Size  int64   `json:"size,omitempty"`
	S3CPU float64 `json:"s3_cpu,omitempty"`
	Error string  `json:"error,omitempty"`
	Flame string  `json:"flame,omitempty"`
	// FlameRatio is the width of the flame graph over its height.
	FlameRatio float64  `json:"flame_ratio,omitempty"`
	Log        string   `json:"log,omitempty"`
	Notes      []string `json:"notes,omitempty"`
	Samples    []Sample `json:"samples"`
}

// Name identifies the result within its run.
func (r Result) Name() string { return fmt.Sprintf("%s-%s-cpu%d", r.Scenario, r.Op, r.CPUs) }

// Sample is the state of the machine at T seconds into an operation. CPU figures
// are the number of cores busy since the previous sample.
type Sample struct {
	T      float64           `json:"t"`
	RSS    map[string]uint64 `json:"rss"`
	User   float64           `json:"user"`
	Sys    float64           `json:"sys"`
	IOWait float64           `json:"iowait"`
	Steal  float64           `json:"steal"`
}

// Save writes the run to dir/run.json.
func (r *Run) Save(dir string) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "run.json"), b, 0o644)
}

// LoadAll reads every run under dir, oldest first.
func LoadAll(dir string) ([]*Run, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*", "run.json"))
	if err != nil {
		return nil, err
	}
	var runs []*Run
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		var r Run
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, fmt.Errorf("parse %s: %w", p, err)
		}
		runs = append(runs, &r)
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].Started.Before(runs[j].Started) })
	return runs, nil
}
