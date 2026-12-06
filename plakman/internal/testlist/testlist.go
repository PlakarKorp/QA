// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

// Package testlist reads the Test functions of a package out of its source.
package testlist

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Test struct {
	Name string
	Doc  string // the doc comment, trimmed; empty when there is none
}

// Scan lists the top-level Test functions of the package in dir, in source
// order, out of the _test.go files `go test -tags <tags>` would compile.
func Scan(dir string, tags ...string) ([]Test, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	ctx := build.Default
	ctx.BuildTags = tags
	fset := token.NewFileSet()
	var tests []Test
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, "_test.go") {
			continue
		}
		if ok, err := ctx.MatchFile(dir, name); err != nil {
			return nil, err
		} else if !ok {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !isTest(fn.Name.Name) {
				continue
			}
			tests = append(tests, Test{Name: fn.Name.Name, Doc: strings.TrimSpace(fn.Doc.Text())})
		}
	}
	return tests, nil
}

// isTest mirrors the go tool: Test followed by a non-lowercase rune, and
// never TestMain.
func isTest(name string) bool {
	if !strings.HasPrefix(name, "Test") || name == "TestMain" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(name[len("Test"):])
	return r == utf8.RuneError || !unicode.IsLower(r)
}
