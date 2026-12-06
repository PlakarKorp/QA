// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

package main

import (
	"regexp"
	"strings"
	"testing"

	"github.com/PlakarKorp/QA/plakman/internal/testlist"
)

func TestFailing(t *testing.T) {
	for _, tc := range []struct {
		status   status
		expected bool
		want     bool
	}{
		{passed, true, false},
		{skipped, true, false},
		{failed, true, true},
		{panicked, true, true},
		{timedOut, true, true},
		{notRun, true, true},
		{notRun, false, false},
	} {
		s := []section{{rows: []row{{cells: []cell{{expected: tc.expected, outcome: outcome{status: tc.status}}}}}}}
		if got := failing(s); got != tc.want {
			t.Errorf("failing(status %v, expected %v) = %v, want %v", tc.status, tc.expected, got, tc.want)
		}
	}
	filtered := []section{{rows: []row{{cells: []cell{{expected: true, filtered: true, outcome: outcome{status: notRun}}}}}}}
	if failing(filtered) {
		t.Error("failing() = true for a test the SUITE filter left out")
	}
}

func TestRender(t *testing.T) {
	v1 := &pkg{group: "qa scenarios", tests: []testlist.Test{
		{Name: "TestQuota", Doc: "TestQuota: get and set a quota."},
		{Name: "TestOnlyV1", Doc: "TestOnlyV1 has no mirror."},
	}}
	v2 := &pkg{group: "qa scenarios", tests: []testlist.Test{
		{Name: "TestQuota", Doc: "TestQuota: get and set a quota."},
		{Name: "TestParity", Doc: "TestParity: every v1 scenario has a v2 mirror."},
	}}
	own := &pkg{group: "qa scenarios", tests: []testlist.Test{{Name: "TestReads"}}}
	blocks := []block{
		{"scenarios", []column{{"", own, []string{"scenarios"}}}},
		{"api", []column{{"v1", v1, []string{"api-v1"}}, {"v2", v2, []string{"api-v2"}}, {"pcpctl/v2", v1, []string{"api-pcpctl-v2"}}}},
	}
	phase := func(lines ...string) *phaseLog {
		t.Helper()
		pl, err := parsePhase(strings.NewReader(stream(lines...)))
		if err != nil {
			t.Fatal(err)
		}
		return pl
	}
	l := &logs{phases: map[string]*phaseLog{
		"scenarios":     phase("run TestReads", "pass TestReads"),
		"api-v1":        phase("run TestQuota", "pass TestQuota", "run TestOnlyV1", "run TestOnlyV1/sub", "output TestOnlyV1/sub     x_test.go:1: finding: it", "skip TestOnlyV1/sub", "pass TestOnlyV1"),
		"api-v2":        phase("run TestQuota", "output TestQuota     x_test.go:2: parity gap: v2 cannot quota", "fail TestQuota", "run TestParity", "pass TestParity"),
		"api-pcpctl-v2": phase("run TestQuota", "pass TestQuota"),
	}}
	v := view{revisions: "plakman abc  qa def (dirty)", suite: "^$", sections: build(blocks, l)}
	v.counts = counts(blocks, v.sections)

	var b strings.Builder
	render(&b, v, style{})
	want := `plakman abc  qa def (dirty)
SUITE=^$
qa scenarios   5 expected, 4 ran

scenarios
  ✓ reads

api                                        v1  v2  pcpctl/v2
  quota: get and set a quota                 ✓   ✗   ✓
      v2         parity gap: v2 cannot quota
  only v1: has no mirror                     ✗   -   ✗
      v1         sub: finding: it
      pcpctl/v2  did not run
  parity: every v1 scenario has a v2 mirror  -   ✓   -
`
	if got := b.String(); got != want {
		t.Errorf("render() =\n%s\nwant\n%s", got, want)
	}
	if !failing(v.sections) {
		t.Error("failing() = false with a gap and a did-not-run")
	}

	b.Reset()
	render(&b, v, style{width: 40, color: true})
	if got := b.String(); !strings.Contains(got, "\033[31m✗\033[0m") || !strings.Contains(got, "\033[32m✓\033[0m") {
		t.Errorf("colored render has no marks in color:\n%s", got)
	} else if !strings.Contains(got, "  parity: every v1 s…  -   ") {
		t.Errorf("render at width 40 did not cut the long label:\n%s", got)
	}
}

func TestOutcomeReasonsAndMerging(t *testing.T) {
	phase := func(lines ...string) *phaseLog {
		t.Helper()
		pl, err := parsePhase(strings.NewReader(stream(lines...)))
		if err != nil {
			t.Fatal(err)
		}
		return pl
	}
	broken := phase("run TestOther", "output TestOther panic: boom", "fail TestOther")
	built := &phaseLog{tests: map[string]*outcome{}, buildFailed: true}
	empty := &phaseLog{tests: map[string]*outcome{}, tail: []string{"go: no module"}}
	l := &logs{
		phases: map[string]*phaseLog{
			"bootstrap": built,
			"suite":     phase("run TestA", "pass TestA", "run TestB", "output TestB     x_test.go:1: nope", "fail TestB"),
			"broken":    broken,
			"empty":     empty,
			"skipper":   phase("run TestA", "output TestA     x_test.go:2: finding: x", "skip TestA"),
		},
		filters: map[string]*regexp.Regexp{"suite": regexp.MustCompile("^TestA$|^TestB$")},
	}
	for _, tc := range []struct {
		phases   []string
		name     string
		status   status
		reason   string
		filtered bool
	}{
		{[]string{"bootstrap", "suite"}, "TestBootstrap", notRun, "did not run: bootstrap failed to build", false},
		{[]string{"bootstrap", "suite"}, "TestA", passed, "", false},
		{[]string{"suite"}, "TestC", notRun, "did not run (filtered: SUITE=^TestA$|^TestB$)", true},
		{[]string{"suite"}, "TestB", failed, "nope", false},
		{[]string{"broken"}, "TestC", notRun, "did not run (broken panicked in TestOther)", false},
		{[]string{"empty"}, "TestC", notRun, "did not run: empty produced no results", false},
		{[]string{"skipper", "suite"}, "TestA", skipped, "finding: x", false},
		{[]string{"suite", "skipper"}, "TestA", skipped, "finding: x", false},
		{[]string{"skipper", "broken"}, "TestA", skipped, "finding: x", false},
	} {
		c := l.outcome(tc.phases, tc.name)
		if c.status != tc.status || c.filtered != tc.filtered || (tc.reason != "" && strings.Join(c.reasons, "|") != tc.reason) {
			t.Errorf("outcome(%v, %s) = %v %q filtered=%v, want %v %q filtered=%v", tc.phases, tc.name, c.status, c.reasons, c.filtered, tc.status, tc.reason, tc.filtered)
		}
	}
}

func TestCountsOnePhaseOfTwo(t *testing.T) {
	v1 := &pkg{group: "qa scenarios", tests: []testlist.Test{{Name: "TestA"}, {Name: "TestB"}}}
	blocks := []block{{"api", []column{{"v1", v1, []string{"api-v1"}}, {"pcpctl/v2", v1, []string{"api-pcpctl-v2"}}}}}
	both, _ := parsePhase(strings.NewReader(stream("run TestA", "pass TestA", "run TestB", "pass TestB")))
	one, _ := parsePhase(strings.NewReader(stream("run TestA", "pass TestA")))
	l := &logs{phases: map[string]*phaseLog{"api-v1": both, "api-pcpctl-v2": one}}
	got := counts(blocks, build(blocks, l))
	if want := "qa scenarios   2 expected, 1 ran"; len(got) != 1 || got[0] != want {
		t.Errorf("counts() = %q, want %q", got, want)
	}
}

func TestApiv2Section(t *testing.T) {
	apiv2 := &pkg{group: "plakman tests/apiv2", tests: []testlist.Test{
		{Name: "TestHealth", Doc: "TestHealth: the instance answers."},
		{Name: "TestBundles", Doc: "TestBundles: a bundle's lifecycle."},
		{Name: "TestEdges"},
	}}
	tests := &pkg{group: "plakman tests", tests: []testlist.Test{{Name: "TestBootstrap"}}}
	blocks := []block{
		{"plakman tests/apiv2", []column{{"", apiv2, []string{"apiv2"}}}},
		{"plakman tests", []column{{"", tests, []string{"bootstrap"}}}},
	}
	phase := func(lines ...string) *phaseLog {
		t.Helper()
		pl, err := parsePhase(strings.NewReader(stream(lines...)))
		if err != nil {
			t.Fatal(err)
		}
		return pl
	}
	skipped := []string{"run TestHealth", "pass TestHealth", "run TestBundles", "output TestBundles     x_test.go:1: PLAKMAN_TOKEN not set", "skip TestBundles"}
	l := &logs{phases: map[string]*phaseLog{
		"apiv2":     phase(skipped...),
		"bootstrap": phase("run TestBootstrap", "pass TestBootstrap"),
	}}
	v := view{sections: build(blocks, l)}
	v.counts = counts(blocks, v.sections)

	var b strings.Builder
	render(&b, v, style{})
	want := `plakman tests/apiv2   3 expected, 2 ran
plakman tests         1 expected, 1 ran

plakman tests/apiv2
  ✓ health: the instance answers
  ✗ bundles: a bundle's lifecycle
      PLAKMAN_TOKEN not set
  ✗ edges
      did not run

plakman tests
  ✓ bootstrap
`
	if got := b.String(); got != want {
		t.Errorf("render() =\n%s\nwant\n%s", got, want)
	}
	if !failing(v.sections) {
		t.Error("failing() = false with an apiv2 test that did not run")
	}

	l.phases["apiv2"] = phase(append(skipped, "run TestEdges", "pass TestEdges")...)
	v.sections = build(blocks, l)
	if failing(v.sections) {
		t.Error("failing() = true when apiv2's only red is a skip")
	}
	if got := counts(blocks, v.sections)[0]; got != "plakman tests/apiv2   3 expected, 3 ran" {
		t.Errorf("counts() = %q", got)
	}
}
