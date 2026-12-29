// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

package bench

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	mapEnd  = regexp.MustCompile(`^, (.*)\]: (\d+)$`)
	offset  = regexp.MustCompile(`\+(0x[0-9a-f]+|\d+)$`)
	svgSize = regexp.MustCompile(`width="(\d+)" height="(\d+)"`)
)

// Fold turns the @[kstack, ustack, comm] map bpftrace prints into the folded
// stacks flamegraph.pl reads. Kernel frames carry its _[k] suffix. It returns
// the number of samples.
func Fold(r io.Reader, w io.Writer) (int, error) {
	counts := map[string]int{}
	total := 0

	var kernel, user []string
	inMap, inUser := false, false

	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "@[" {
			kernel, user = nil, nil
			inMap, inUser = true, false
			continue
		}
		if !inMap {
			continue
		}
		if m := mapEnd.FindStringSubmatch(line); m != nil {
			n, err := strconv.Atoi(m[2])
			if err != nil {
				return total, fmt.Errorf("parse count %q: %w", line, err)
			}
			slices.Reverse(user)
			slices.Reverse(kernel)
			stack := append([]string{m[1]}, append(user, kernel...)...)
			counts[strings.Join(stack, ";")] += n
			total += n
			inMap = false
			continue
		}
		if strings.HasPrefix(line, ",") {
			inUser = true
			continue
		}
		frame := strings.TrimSpace(line)
		if frame == "" {
			continue
		}
		frame = strings.ReplaceAll(offset.ReplaceAllString(frame, ""), ";", ":")
		if inUser {
			user = append(user, frame)
		} else {
			kernel = append(kernel, frame+"_[k]")
		}
	}
	if err := sc.Err(); err != nil {
		return total, err
	}

	stacks := make([]string, 0, len(counts))
	for s := range counts {
		stacks = append(stacks, s)
	}
	slices.Sort(stacks)
	for _, s := range stacks {
		if _, err := fmt.Fprintf(w, "%s %d\n", s, counts[s]); err != nil {
			return total, err
		}
	}
	return total, nil
}

// collapse keeps one copy of each line, with the number of times it occurred.
// bpftrace repeats its warnings for every sample they affect.
func collapse(lines []string) []string {
	counts := map[string]int{}
	var out []string
	for _, line := range lines {
		if counts[line] == 0 {
			out = append(out, line)
		}
		counts[line]++
	}
	for i, line := range out {
		if n := counts[line]; n > 1 {
			out[i] = fmt.Sprintf("%s (%d times)", line, n)
		}
	}
	return out
}

// fluid makes a flamegraph.pl image as wide as its container. It returns the
// width of the image over its height.
func fluid(svg []byte) ([]byte, float64, error) {
	m := svgSize.FindSubmatchIndex(svg)
	if m == nil {
		return nil, 0, errors.New("flame graph has no size")
	}
	w, werr := strconv.ParseFloat(string(svg[m[2]:m[3]]), 64)
	h, herr := strconv.ParseFloat(string(svg[m[4]:m[5]]), 64)
	if err := errors.Join(werr, herr); err != nil || h == 0 {
		return nil, 0, fmt.Errorf("flame graph has a bad size: %w", err)
	}
	return slices.Concat(svg[:m[0]], []byte(`width="100%"`), svg[m[1]:]), w / h, nil
}
