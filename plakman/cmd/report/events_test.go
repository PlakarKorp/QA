// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// stream is a -json log in shorthand: "action test [output]" per line, where
// the action "error" is an output the go tool typed as an error.
func stream(lines ...string) string {
	var b strings.Builder
	for _, l := range lines {
		f := strings.SplitN(l, " ", 3)
		b.WriteString("{")
		if f[0] == "error" {
			f[0] = "output"
			b.WriteString(`"OutputType":"error",`)
		}
		b.WriteString(`"Action":"` + f[0] + `","Package":"p"`)
		if len(f) > 1 && f[1] != "-" {
			b.WriteString(`,"Test":"` + f[1] + `"`)
		}
		if len(f) > 2 {
			out, _ := json.Marshal(f[2] + "\n")
			b.WriteString(`,"Output":` + string(out))
		}
		b.WriteString("}\n")
	}
	return b.String()
}

func TestParsePhase(t *testing.T) {
	pl, err := parsePhase(strings.NewReader("go: downloading nothing\n" + stream(
		"run TestPass",
		"run TestPass/sub",
		"pass TestPass/sub",
		"pass TestPass",
		"run TestFail",
		"run TestFail/a_field_that_is_not_name=value",
		"output TestFail/a_field_that_is_not_name=value     x_test.go:7: answered 201, want 400",
		"fail TestFail/a_field_that_is_not_name=value",
		"fail TestFail",
		"run TestFinding",
		"run TestFinding/sub",
		"output TestFinding/sub     x_test.go:9: finding: the server answers 500",
		"skip TestFinding/sub",
		"pass TestFinding",
		"run TestTestify",
		"output TestTestify     x_test.go:12: ",
		"output TestTestify         \tError Trace:\t/x_test.go:12",
		"output TestTestify         \t            \t/y_test.go:30",
		"output TestTestify         \tError:      \tNot equal:",
		"output TestTestify         \t            \texpected: 200",
		"output TestTestify         \tTest:       \tTestTestify",
		"output TestTestify         \tMessages:   \tGET /x",
		"fail TestTestify",
		"run TestLogsThenSub",
		"output TestLogsThenSub     x_test.go:20: POST /x -> 200",
		"run TestLogsThenSub/sub",
		"output TestLogsThenSub/sub     x_test.go:21: parity gap: v2 cannot x",
		"fail TestLogsThenSub/sub",
		"fail TestLogsThenSub",
		"run TestLogsAfterError",
		"error TestLogsAfterError     x_test.go:30: answered 500, want 404",
		"output TestLogsAfterError     x_test.go:31: cleaning up",
		"fail TestLogsAfterError",
		"run TestTopFinding",
		"output TestTopFinding     x_test.go:40: finding: the whole route is off",
		"skip TestTopFinding",
		"run TestNoEnd",
		"output TestNoEnd     x_test.go:50: still going",
		"output TestNever     x_test.go:60: an output event, but no run event",
		"run TestPanic",
		"run TestPanic/boom",
		"fail TestPanic/boom",
		"output TestPanic panic: assignment to entry in nil map [recovered, repanicked]",
		"output TestPanic goroutine 12 [running]:",
		"fail TestPanic",
		"fail -",
	)))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]outcome{
		"TestPass":        {passed, nil},
		"TestFail":        {failed, []string{"a field that is not name=value: answered 201, want 400"}},
		"TestFinding":     {skipped, []string{"sub: finding: the server answers 500"}},
		"TestTestify":     {failed, []string{"Not equal: expected: 200 GET /x"}},
		"TestLogsThenSub": {failed, []string{"sub: parity gap: v2 cannot x"}},
		"TestPanic":       {panicked, []string{"panicked: assignment to entry in nil map"}},

		"TestLogsAfterError": {failed, []string{"answered 500, want 404"}},
		"TestTopFinding":     {skipped, []string{"finding: the whole route is off"}},
		"TestNoEnd":          {failed, []string{"did not finish"}},
	}
	for name, w := range want {
		got := pl.tests[name]
		if got == nil {
			t.Errorf("%s: no outcome", name)
			continue
		}
		if got.status != w.status || strings.Join(got.reasons, "|") != strings.Join(w.reasons, "|") {
			t.Errorf("%s = %v %q, want %v %q", name, got.status, got.reasons, w.status, w.reasons)
		}
	}
	if pl.tests["TestNever"] != nil {
		t.Errorf("a test with no event has an outcome: %+v", pl.tests["TestNever"])
	}
	if pl.broke != "panicked in TestPanic" {
		t.Errorf("broke = %q, want panicked in TestPanic", pl.broke)
	}
	if pl.buildFailed {
		t.Error("buildFailed on a package that built")
	}
	if pl.tail != nil {
		t.Errorf("tail = %q on a log with events", pl.tail)
	}
}

func TestParsePhaseNoEvents(t *testing.T) {
	pl, err := parsePhase(strings.NewReader("go: cannot find main module\n\nsee 'go help modules'\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(pl.tests) != 0 || strings.Join(pl.tail, "|") != "go: cannot find main module|see 'go help modules'" {
		t.Errorf("tests = %v, tail = %q", pl.tests, pl.tail)
	}
	if _, err := parsePhase(strings.NewReader(strings.Repeat("x", 2<<20) + "\n")); err != nil {
		t.Errorf("a 2 MB line: %v", err)
	}
}

func TestParsePhaseTimeout(t *testing.T) {
	pl, err := parsePhase(strings.NewReader(stream(
		"run TestBefore",
		"pass TestBefore",
		"run TestSlow",
		"run TestSlow/step",
		"output TestSlow/step panic: test timed out after 20m0s",
		"output TestSlow/step \trunning tests:",
		"fail -",
	)))
	if err != nil {
		t.Fatal(err)
	}
	got := pl.tests["TestSlow"]
	if got == nil || got.status != timedOut || strings.Join(got.reasons, "|") != "step: timed out after 20m0s" {
		t.Errorf("TestSlow = %+v, want timed out", got)
	}

	if pl.broke != "timed out in TestSlow" {
		t.Errorf("broke = %q, want timed out in TestSlow", pl.broke)
	}
	if got := pl.tests["TestBefore"]; got == nil || got.status != passed {
		t.Errorf("TestBefore = %+v, want passed", got)
	}

	pl, err = parsePhase(strings.NewReader(stream("run TestSlow", "output TestSlow panic: test timed out after 1s", "fail -")))
	if err != nil {
		t.Fatal(err)
	}
	if got := pl.tests["TestSlow"]; got == nil || got.status != timedOut || strings.Join(got.reasons, "|") != "timed out after 1s" {
		t.Errorf("TestSlow without a subtest = %+v, want timed out after 1s", got)
	}
}

func TestParsePhaseBuildFailure(t *testing.T) {
	pl, err := parsePhase(strings.NewReader(
		`{"ImportPath":"p [p.test]","Action":"build-output","Output":"./x_test.go:1:1: undefined: x\n"}` + "\n" +
			`{"ImportPath":"p [p.test]","Action":"build-fail"}` + "\n" +
			`{"Action":"fail","Package":"p","FailedBuild":"p [p.test]"}` + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !pl.buildFailed || len(pl.tests) != 0 {
		t.Errorf("buildFailed = %v, tests = %v; want true and none", pl.buildFailed, pl.tests)
	}
}

func TestOutcomeAcrossPhases(t *testing.T) {
	ran, err := parsePhase(strings.NewReader(stream("run TestA", "pass TestA", "run TestPanic", "output TestPanic panic: boom", "fail TestPanic")))
	if err != nil {
		t.Fatal(err)
	}
	l := &logs{phases: map[string]*phaseLog{"ran": ran}}
	for _, tc := range []struct {
		phases []string
		name   string
		failed string
		status status
		reason string
	}{
		{[]string{"ran"}, "TestA", "", passed, ""},
		{[]string{"missing", "ran"}, "TestA", "", passed, ""},
		{[]string{"ran"}, "TestB", "", notRun, "did not run (ran panicked in TestPanic)"},
		{[]string{"missing"}, "TestA", "", notRun, "did not run: no missing.json"},
		{[]string{"missing"}, "TestA", "infrastructure", notRun, "did not run: infrastructure failed"},
	} {
		l.failed = tc.failed
		c := l.outcome(tc.phases, tc.name)
		if c.status != tc.status || (tc.reason != "" && strings.Join(c.reasons, "|") != tc.reason) {
			t.Errorf("outcome(%v, %s) = %v %q, want %v %q", tc.phases, tc.name, c.status, c.reasons, tc.status, tc.reason)
		}
	}
}
