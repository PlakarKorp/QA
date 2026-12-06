// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

package main

import (
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/PlakarKorp/QA/plakman/internal/testlist"
)

type column struct {
	title  string
	pkg    *pkg
	phases []string
}

type block struct {
	title   string
	columns []column
}

type pkg struct {
	repo  string // "qa" or "plakman"
	dir   string
	tags  []string
	tests []testlist.Test
}

type cell struct {
	expected bool
	filtered bool // left out by the phase's -run filter: red, but no failure
	outcome
}

type row struct {
	name  string
	label string
	cells []cell // one per column of the block
}

type section struct {
	title   string
	columns []string // the column titles; one empty title is a single column
	rows    []row
}

type view struct {
	revisions string // the header line, as the rig wrote it
	suite     string
	counts    []string
	notes     []string // a phase that produced no results, with its last lines
	sections  []section
}

type logs struct {
	phases  map[string]*phaseLog
	filters map[string]*regexp.Regexp // the -run filter a phase was given
	failed  string                    // the rig step that died, when one did
}

func (l *logs) outcome(phases []string, name string) cell {
	c := cell{expected: true}
	rank, reason, filtered := -1, "", false
	for _, phase := range phases {
		if pl, ok := l.phases[phase]; ok {
			if o := pl.tests[name]; o != nil && o.status >= c.status {
				c.outcome = *o
			}
		}
		if r, why, f := l.didNotRun(phase, name); r > rank {
			rank, reason, filtered = r, why, f
		}
	}
	if c.status == notRun {
		c.reasons, c.filtered = []string{reason}, filtered
	}
	return c
}

// didNotRun is why a phase has nothing on a test, ranked so that the phase
// with something to say about it gives the reason.
func (l *logs) didNotRun(phase, name string) (rank int, reason string, filtered bool) {
	pl, ok := l.phases[phase]
	filter := l.filters[phase]
	switch {
	case !ok && l.failed != "":
		return 4, "did not run: " + l.failed + " failed", false
	case !ok:
		return 4, "did not run: no " + phase + ".json", false
	case pl.buildFailed:
		return 3, "did not run: " + phase + " failed to build", false
	case pl.tail != nil:
		return 3, "did not run: " + phase + " produced no results", false
	case pl.broke != "":
		return 2, "did not run (" + phase + " " + pl.broke + ")", false
	case filter != nil && !filter.MatchString(name):
		return 1, "did not run (filtered: SUITE=" + filter.String() + ")", true
	default:
		return 0, "did not run", false
	}
}

func build(blocks []block, l *logs) []section {
	var sections []section
	for _, b := range blocks {
		s := section{title: b.title}
		for _, col := range b.columns {
			s.columns = append(s.columns, col.title)
		}
		index := map[string]int{}
		for ci, col := range b.columns {
			for _, t := range col.pkg.tests {
				ri, ok := index[t.Name]
				if !ok {
					ri = len(s.rows)
					index[t.Name] = ri
					s.rows = append(s.rows, row{name: t.Name, label: label(t.Name, t.Doc), cells: make([]cell, len(b.columns))})
				}
				s.rows[ri].cells[ci] = l.outcome(col.phases, t.Name)
			}
		}
		sections = append(sections, s)
	}
	return sections
}

// A test is expected once per package, however many columns run it.
func counts(blocks []block, sections []section) []string {
	type key struct {
		pkg  *pkg
		name string
	}
	var keys []key
	ran := map[key]bool{}
	for i, b := range blocks {
		for _, r := range sections[i].rows {
			for ci, c := range r.cells {
				if !c.expected {
					continue
				}
				k := key{b.columns[ci].pkg, r.name}
				if _, seen := ran[k]; !seen {
					keys = append(keys, k)
					ran[k] = true
				}
				ran[k] = ran[k] && c.status != notRun
			}
		}
	}
	type tally struct{ expected, ran int }
	var order []string
	per := map[string]*tally{}
	for _, k := range keys {
		t, ok := per[k.pkg.repo]
		if !ok {
			t = &tally{}
			per[k.pkg.repo] = t
			order = append(order, k.pkg.repo)
		}
		t.expected++
		if ran[k] {
			t.ran++
		}
	}
	var out []string
	for _, repo := range order {
		what := map[string]string{"qa": "qa scenarios", "plakman": "plakman tests"}[repo]
		out = append(out, fmt.Sprintf("%-14s %d expected, %d ran", what, per[repo].expected, per[repo].ran))
	}
	return out
}

func failing(sections []section) bool {
	for _, s := range sections {
		for _, r := range s.rows {
			for _, c := range r.cells {
				if c.expected && !c.filtered && (c.status == notRun || c.status >= failed) {
					return true
				}
			}
		}
	}
	return false
}

const labelMax = 72

type style struct {
	width int // 0 for no limit
	color bool
}

const (
	red   = "\033[31m"
	green = "\033[32m"
	reset = "\033[0m"
)

func (st style) mark(c cell) string {
	switch {
	case !c.expected:
		return "-"
	case c.status == passed:
		return st.paint(green, "✓")
	default:
		return st.paint(red, "✗")
	}
}

func (st style) paint(color, s string) string {
	if !st.color {
		return s
	}
	return color + s + reset
}

func (st style) cut(s string, width int) string {
	if width <= 0 || utf8.RuneCountInString(s) <= width {
		return s
	}
	runes := []rune(s)
	return string(runes[:width-1]) + "…"
}

func render(w io.Writer, v view, st style) {
	if v.revisions != "" {
		fmt.Fprintln(w, v.revisions)
	}
	if v.suite != "" {
		fmt.Fprintf(w, "SUITE=%s\n", v.suite)
	}
	for _, c := range v.counts {
		fmt.Fprintln(w, c)
	}
	for _, n := range v.notes {
		fmt.Fprintln(w, st.cut(n, st.width))
	}
	for _, s := range v.sections {
		fmt.Fprintln(w)
		if len(s.columns) == 1 {
			st.renderList(w, s)
		} else {
			st.renderTable(w, s)
		}
	}
}

func (st style) renderList(w io.Writer, s section) {
	fmt.Fprintln(w, s.title)
	for _, r := range s.rows {
		c := r.cells[0]
		fmt.Fprintf(w, "  %s %s\n", st.mark(c), st.cut(r.label, st.width-4))
		for _, reason := range c.reasons {
			fmt.Fprintf(w, "      %s\n", st.cut(reason, st.width-6))
		}
	}
}

func (st style) renderTable(w io.Writer, s section) {
	labelWidth := utf8.RuneCountInString(s.title)
	for _, r := range s.rows {
		labelWidth = max(labelWidth, utf8.RuneCountInString(r.label))
	}
	marks, titleWidth := 0, 0
	for _, c := range s.columns {
		marks += utf8.RuneCountInString(c) + 2
		titleWidth = max(titleWidth, utf8.RuneCountInString(c)+2)
	}
	labelWidth = min(labelWidth, labelMax)
	if st.width > 0 {
		labelWidth = min(labelWidth, st.width-2-marks)
	}
	pad := func(s string, n int) string {
		return s + strings.Repeat(" ", max(0, n-utf8.RuneCountInString(s)))
	}

	fmt.Fprintf(w, "%s  %s\n", pad(s.title, labelWidth), strings.TrimRight(strings.Join(s.columns, "  "), " "))
	for _, r := range s.rows {
		var cells []string
		for ci, c := range r.cells {
			cells = append(cells, st.mark(c)+strings.Repeat(" ", utf8.RuneCountInString(s.columns[ci])+1))
		}
		fmt.Fprintf(w, "  %s  %s\n", pad(st.cut(r.label, labelWidth), labelWidth), strings.TrimRight(strings.Join(cells, ""), " "))
		for ci, c := range r.cells {
			for _, reason := range c.reasons {
				title := pad(s.columns[ci], titleWidth)
				fmt.Fprintf(w, "      %s%s\n", title, st.cut(reason, st.width-6-titleWidth))
			}
		}
	}
}
