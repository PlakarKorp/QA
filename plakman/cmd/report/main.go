// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

// report prints the view of a QA run: one line per scenario the sources
// expect, with what every phase's `go test -json` log said about it.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/PlakarKorp/QA/plakman/internal/testlist"
	"golang.org/x/sys/unix"
)

func main() {
	qaDir := flag.String("qa", ".", "the qa/plakman checkout")
	plakmanDir := flag.String("plakman", "", "the plakman checkout (default <qa>/../../plakman)")
	suite := flag.String("suite", "", "the SUITE filter the run used, named in the header")
	failed := flag.String("failed", "", "the rig step that died, named on every line it kept from running")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: report [-qa dir] [-plakman dir] [-suite re] [-failed step] <logs dir>")
		os.Exit(2)
	}
	logsDir := flag.Arg(0)
	if *plakmanDir == "" {
		*plakmanDir = filepath.Join(*qaDir, "..", "..", "plakman")
	}

	qa := func(dir string) *pkg { return &pkg{group: "qa scenarios", dir: filepath.Join(*qaDir, dir)} }
	tests := &pkg{group: "plakman tests", dir: filepath.Join(*plakmanDir, "tests"), tags: []string{"devel"}}
	apiv2 := &pkg{group: "plakman tests/apiv2", dir: filepath.Join(*plakmanDir, "tests", "apiv2")}
	apiV1 := qa("api/v1")
	blocks := []block{
		{"scenarios", []column{{"", qa("scenarios"), []string{"scenarios"}}}},
		{"api", []column{
			{"v1", apiV1, []string{"api-v1"}},
			{"v2", qa("api/v2"), []string{"api-v2"}},
			{"pcpctl/v2", apiV1, []string{"api-pcpctl-v2"}},
		}},
		{"plakman tests/apiv2", []column{{"", apiv2, []string{"apiv2"}}}},
		{"plakman tests", []column{{"", tests, []string{"bootstrap", "suite"}}}},
	}
	for _, b := range blocks {
		for _, c := range b.columns {
			if c.pkg.tests != nil {
				continue
			}
			var err error
			if c.pkg.tests, err = testlist.Scan(c.pkg.dir, c.pkg.tags...); err != nil {
				fmt.Fprintf(os.Stderr, "report: %v\n", err)
				os.Exit(2)
			}
		}
	}

	l := &logs{phases: map[string]*phaseLog{}, filters: map[string]*regexp.Regexp{}, failed: *failed}
	if *suite != "" {
		re, err := regexp.Compile(*suite)
		if err != nil {
			fmt.Fprintf(os.Stderr, "report: -suite: %v\n", err)
			os.Exit(2)
		}
		l.filters["suite"] = re
	}
	v := view{suite: *suite}
	for _, b := range blocks {
		for _, c := range b.columns {
			for _, phase := range c.phases {
				pl, err := readPhase(filepath.Join(logsDir, phase+".json"))
				if os.IsNotExist(err) {
					continue
				}
				if err != nil {
					fmt.Fprintf(os.Stderr, "report: %v\n", err)
					os.Exit(2)
				}
				l.phases[phase] = pl
				if pl.tail != nil {
					v.notes = append(v.notes, phase+".json has no results; its last lines:")
					for _, t := range pl.tail {
						v.notes = append(v.notes, "    "+t)
					}
				}
			}
		}
	}
	v.sections = build(blocks, l)
	if revisions, err := os.ReadFile(filepath.Join(logsDir, "revisions")); err == nil {
		v.revisions = strings.TrimSpace(string(revisions))
	}
	v.counts = counts(blocks, v.sections)

	var plain strings.Builder
	render(&plain, v, style{})
	if err := os.WriteFile(filepath.Join(logsDir, "qa.txt"), []byte(plain.String()), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "report: %v\n", err)
		os.Exit(2)
	}
	render(os.Stdout, v, terminal())
	if failing(v.sections) {
		os.Exit(1)
	}
}

func terminal() style {
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 {
		return style{}
	}
	return style{width: int(ws.Col), color: os.Getenv("NO_COLOR") == ""}
}
