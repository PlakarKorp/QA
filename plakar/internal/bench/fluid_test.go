// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

package bench

import (
	"slices"
	"testing"
)

func TestFluid(t *testing.T) {
	const in = `<svg version="1.1" width="1200" height="600" viewBox="0 0 1200 600"><rect width="10" height="20"/></svg>`
	const want = `<svg version="1.1" width="100%" viewBox="0 0 1200 600"><rect width="10" height="20"/></svg>`
	got, ratio, err := fluid([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want || ratio != 2 {
		t.Errorf("got %s (%v), want %s (2)", got, ratio, want)
	}
	for _, bad := range []string{"<svg/>", `<svg width="1200" height="0">`} {
		if _, _, err := fluid([]byte(bad)); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}

func TestCollapse(t *testing.T) {
	got := collapse([]string{"map full", "other", "map full"})
	want := []string{"map full (2 times)", "other"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
