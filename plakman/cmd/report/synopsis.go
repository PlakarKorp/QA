// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

package main

import (
	"strings"
	"unicode"
)

func label(name, doc string) string {
	if s := synopsis(name, doc); s != "" {
		return splitName(name) + ": " + s
	}
	return splitName(name)
}

func synopsis(name, doc string) string {
	s := strings.Join(strings.Fields(doc), " ")
	if rest, ok := strings.CutPrefix(s, name); ok && (rest == "" || rest[0] == ' ' || rest[0] == ':') {
		s = strings.TrimSpace(strings.TrimPrefix(rest, ":"))
	}
	if i := sentenceEnd(s); i >= 0 {
		if s[i] == '.' {
			s = s[:i]
		} else {
			s = s[:i+1]
		}
	}
	return s
}

var abbreviations = []string{"e.g.", "i.e.", "etc.", "vs.", "cf."}

// sentenceEnd is the byte index of the first . ? or ! followed by a space or
// the end; "v1.2" and "mirror.example" have no space after theirs.
func sentenceEnd(s string) int {
	for i := 0; i < len(s); i++ {
		if !strings.ContainsRune(".?!", rune(s[i])) || (i+1 < len(s) && s[i+1] != ' ') {
			continue
		}
		word := s[strings.LastIndexByte(s[:i], ' ')+1 : i+1]
		abbreviation := false
		for _, a := range abbreviations {
			abbreviation = abbreviation || strings.EqualFold(word, a)
		}
		if !abbreviation {
			return i
		}
	}
	return -1
}

// splitName turns TestConnectorLifecycle into "connector lifecycle";
// OAuthFlow is "oauth flow", URLPath is "URL path", ACLs stays whole.
func splitName(name string) string {
	runes := []rune(strings.ReplaceAll(strings.TrimPrefix(name, "Test"), "OAuth", "Oauth"))
	var words []string
	start := 0
	for i := 1; i < len(runes); i++ {
		prev, cur := runes[i-1], runes[i]
		if cur != '_' && prev != '_' && !unicode.IsUpper(cur) {
			continue
		}
		plural := unicode.IsUpper(prev) && i+1 < len(runes) && runes[i+1] == 's' &&
			(i+2 == len(runes) || !unicode.IsLower(runes[i+2]))
		acronymEnd := unicode.IsUpper(prev) && i+1 < len(runes) && unicode.IsLower(runes[i+1]) && !plural
		if cur == '_' || prev == '_' || !unicode.IsUpper(prev) || acronymEnd {
			words = append(words, string(runes[start:i]))
			start = i
		}
	}
	words = append(words, string(runes[start:]))
	var out []string
	for _, w := range words {
		w = strings.Trim(w, "_")
		if w == "" {
			continue
		}
		if !isAcronym(w) {
			w = strings.ToLower(w)
		}
		out = append(out, w)
	}
	return strings.Join(out, " ")
}

func isAcronym(w string) bool {
	upper := 0
	for _, r := range strings.TrimSuffix(w, "s") {
		if unicode.IsLower(r) {
			return false
		}
		if unicode.IsUpper(r) {
			upper++
		}
	}
	return upper >= 2
}
