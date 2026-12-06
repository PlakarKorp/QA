// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

package testlist

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScan(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a_test.go", `package p

import "testing"

// TestOne: the first.
// More.
func TestOne(t *testing.T) {}

func TestMain(m *testing.M) {}

func Testify(t *testing.T) {}

func helper() {}

func TestTwo(t *testing.T) {}

//go:norace
func TestDirective(t *testing.T) {}

// TestApart: a comment set apart by a blank line is no doc comment.

func TestApart(t *testing.T) {}
`)
	write("b_test.go", `//go:build devel

package p

import "testing"

func TestDevel(t *testing.T) {}
`)
	write("c.go", `package p

func TestNotATestFile() {}
`)
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	write("sub/d_test.go", `package sub

import "testing"

func TestInSubdirectory(t *testing.T) {}
`)

	got, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []Test{{"TestOne", "TestOne: the first.\nMore."}, {"TestTwo", ""}, {"TestDirective", ""}, {"TestApart", ""}}
	if len(got) != len(want) {
		t.Fatalf("Scan() = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Scan()[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}

	got, err = Scan(dir, "devel")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 || got[4].Name != "TestDevel" {
		t.Errorf("Scan(devel) = %+v, want TestOne, TestTwo, TestDirective, TestApart, TestDevel", got)
	}

	write("d_test.go", "package p\n\nfunc TestBroken(t *testing.T) {\n")
	if got, err := Scan(dir); err == nil {
		t.Errorf("Scan() on a file that does not parse = %+v, want an error", got)
	}
}
