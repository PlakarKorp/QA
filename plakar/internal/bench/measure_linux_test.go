// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

package bench

import "testing"

func TestParseMachineCPU(t *testing.T) {
	got, err := parseMachineCPU("cpu  100 200 300 9999 400 500 600 700 0 0")
	if err != nil {
		t.Fatal(err)
	}
	if want := (machineCPU{user: 3, sys: 14, iowait: 4, steal: 7}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if _, err := parseMachineCPU("intr 1 2 3"); err == nil {
		t.Error("a line that is not the cpu line was accepted")
	}
}

func TestProcessName(t *testing.T) {
	for _, tt := range []struct{ comm, cmdline, want string }{
		{"plakar\n", "/data/bench/bin/plakar\x00backup\x00/x\x00", "plakar"},
		{"plakar\n", "/data/bench/bin/plakar\x00-cachedir\x00/c\x00cached\x00", "cached"},
		{"s3Storage\n", "/x/s3Storage\x00", "s3Storage"},
		{"plakar\n", "", "plakar"},
	} {
		if got := processName(tt.comm, []byte(tt.cmdline)); got != tt.want {
			t.Errorf("processName(%q, %q) = %q, want %q", tt.comm, tt.cmdline, got, tt.want)
		}
	}
}

func TestPeakRSS(t *testing.T) {
	samples := []Sample{
		{RSS: map[string]uint64{"plakar": 10}},
		{RSS: map[string]uint64{"plakar": 7, "s3Storage": 8}},
		{RSS: map[string]uint64{"plakar": 1}},
	}
	if got := peakRSS(samples); got != 15 {
		t.Errorf("got %d, want 15", got)
	}
}
