// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

package main

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strings"
)

type status int

// Ordered by severity: the worst across phases wins, failed and up fail the run.
const (
	notRun status = iota
	passed
	skipped
	failed
	panicked
	timedOut
)

type outcome struct {
	status  status
	reasons []string
}

type phaseLog struct {
	tests       map[string]*outcome // by top-level test name
	buildFailed bool
	broke       string   // "panicked in TestX" or "timed out in TestX"
	tail        []string // the last lines of a log with no events in it
}

type event struct {
	Action      string
	Test        string
	Output      string
	OutputType  string
	FailedBuild string
}

type line struct {
	text  string
	error bool // the go tool marked it as a t.Error/t.Fatal line
}

type node struct {
	name     string
	ran      bool
	terminal string // pass, fail or skip; empty when the test never finished
	output   []line
	children []*node
}

func readPhase(path string) (*phaseLog, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parsePhase(f)
}

func parsePhase(r io.Reader) (*phaseLog, error) {
	nodes := map[string]*node{}
	var tops []*node
	var lookup func(name string) *node
	lookup = func(name string) *node {
		if n, ok := nodes[name]; ok {
			return n
		}
		n := &node{name: name}
		nodes[name] = n
		if i := strings.LastIndex(name, "/"); i >= 0 {
			parent := lookup(name[:i])
			parent.children = append(parent.children, n)
		} else {
			tops = append(tops, n)
		}
		return n
	}

	pl := &phaseLog{tests: map[string]*outcome{}}
	events := 0
	br := bufio.NewReader(r)
	for {
		raw, err := br.ReadBytes('\n')
		if len(raw) == 0 && err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}
		var ev event
		if err := json.Unmarshal(raw, &ev); err != nil {
			if text := strings.TrimSpace(string(raw)); text != "" {
				pl.tail = append(pl.tail, text)
				if len(pl.tail) > 5 {
					pl.tail = pl.tail[1:]
				}
			}
			continue
		}
		events++
		if ev.Action == "build-fail" || ev.FailedBuild != "" {
			pl.buildFailed = true
		}
		if ev.Test == "" {
			continue
		}
		n := lookup(ev.Test)
		switch ev.Action {
		case "run":
			n.ran = true
		case "pass", "fail", "skip":
			n.terminal = ev.Action
		case "output":
			n.output = append(n.output, line{strings.TrimRight(ev.Output, "\n"), ev.OutputType == "error"})
		}
	}
	if events > 0 {
		pl.tail = nil
	}

	for _, top := range tops {
		if !top.ran {
			continue
		}
		o := top.outcome()
		pl.tests[top.name] = o
		if pl.broke == "" && o.status == panicked {
			pl.broke = "panicked in " + top.name
		} else if pl.broke == "" && o.status == timedOut {
			pl.broke = "timed out in " + top.name
		}
	}
	return pl, nil
}

var (
	rePanic   = regexp.MustCompile(`^panic: (.*?)(?: \[recovered.*\])?$`)
	reTimeout = regexp.MustCompile(`^panic: test timed out after (\S+)`)
	reMessage = regexp.MustCompile(`^\s*\S+\.go:\d+: ?(.*)$`)
)

func (n *node) outcome() *outcome {
	var all []*node
	n.walk(func(c *node) { all = append(all, c) })

	var o outcome
	var panicLine string
	for _, c := range all {
		for _, l := range c.output {
			if m := reTimeout.FindStringSubmatch(l.text); m != nil {
				o.status = timedOut
				o.reasons = append(o.reasons, c.reason(n, "timed out after "+m[1]))
			} else if m := rePanic.FindStringSubmatch(l.text); m != nil && panicLine == "" {
				panicLine = m[1]
			}
		}
	}
	if o.status == timedOut {
		return &o
	}
	for _, c := range all {
		if c.failed() {
			o.status = failed
		}
	}
	if o.status == failed || panicLine != "" {
		if panicLine != "" {
			o.status = panicked
			o.reasons = append(o.reasons, "panicked: "+panicLine)
		}
		for _, c := range all {
			if !c.failedLeaf() {
				continue
			}
			msg := c.message()
			if msg == "" && panicLine != "" {
				continue
			}
			if c.terminal == "" {
				msg = "did not finish"
			} else if msg == "" {
				msg = "failed"
			}
			o.reasons = append(o.reasons, c.reason(n, msg))
		}
		return &o
	}

	for _, c := range all {
		if c.terminal == "skip" {
			o.status = skipped
			msg := c.message()
			if msg == "" {
				msg = "skipped"
			}
			o.reasons = append(o.reasons, c.reason(n, msg))
		}
	}
	if o.status == skipped {
		return &o
	}
	o.status = passed
	return &o
}

func (n *node) walk(fn func(*node)) {
	fn(n)
	for _, c := range n.children {
		c.walk(fn)
	}
}

func (n *node) failed() bool {
	return n.terminal == "fail" || (n.ran && n.terminal == "")
}

// failedLeaf is a failing test that failed on its own, not through a child.
func (n *node) failedLeaf() bool {
	if !n.failed() {
		return false
	}
	for _, l := range n.output {
		if l.error {
			return true
		}
	}
	for _, c := range n.children {
		if c.failed() {
			return false
		}
	}
	return true
}

func (n *node) reason(top *node, msg string) string {
	if n == top {
		return msg
	}
	sub := strings.ReplaceAll(strings.TrimPrefix(n.name, top.name+"/"), "_", " ")
	return sub + ": " + msg
}

// message is the first error-typed file:line message, else the last; an
// empty one takes testify's indented block below it.
func (n *node) message() string {
	last := ""
	for i := 0; i < len(n.output); i++ {
		m := reMessage.FindStringSubmatch(n.output[i].text)
		if m == nil {
			continue
		}
		msg := strings.TrimSpace(m[1])
		if msg == "" {
			var cont []string
			for j := i + 1; j < len(n.output); j++ {
				t := strings.Join(strings.Fields(n.output[j].text), " ")
				if t == "" || reMessage.MatchString(n.output[j].text) || strings.HasPrefix(t, "--- ") || strings.HasPrefix(t, "=== ") {
					break
				}
				cont = append(cont, t)
			}
			msg = strings.Join(testify(cont), " ")
		}
		if n.output[i].error {
			return msg
		}
		last = msg
	}
	return last
}

func testify(lines []string) []string {
	var out []string
	keep := true
	for _, t := range lines {
		switch {
		case strings.HasPrefix(t, "Error Trace:"):
			keep = false
			continue
		case strings.HasPrefix(t, "Error:"):
			t, keep = strings.TrimSpace(strings.TrimPrefix(t, "Error:")), true
		case strings.HasPrefix(t, "Test:"):
			keep = false
			continue
		case strings.HasPrefix(t, "Messages:"):
			t, keep = strings.TrimSpace(strings.TrimPrefix(t, "Messages:")), true
		}
		if keep {
			out = append(out, t)
		}
	}
	return out
}
