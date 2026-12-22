package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirectiveKept(t *testing.T) {
	src := "package p\n\nimport \"embed\"\n\n//go:embed testdata/file.txt\nvar F []byte\n"
	if got := applyW(t, src); got != src {
		t.Errorf("//go: directive must be kept\ngot:\n%s", got)
	}
}

func TestDirectiveKeptUnderDocComment(t *testing.T) {
	src := "package p\n\nimport \"embed\"\n\n// doc comment above\n//go:embed testdata/file.txt\nvar F []byte\n"
	want := "package p\n\nimport \"embed\"\n\n//go:embed testdata/file.txt\nvar F []byte\n"
	if got := applyW(t, src); got != want {
		t.Errorf("doc comment above directive not removed correctly\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestListModeNamesFileAndLineAndFailsWhenFound(t *testing.T) {
	src := "package p\n\n// line three comment\nfunc F() {}\n"
	dir := t.TempDir()
	name := filepath.Join(dir, "a.go")
	if err := os.WriteFile(name, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	locs, err := processFile(name, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) == 0 {
		t.Fatal("expected at least one comment location")
	}
	if locs[0].file != name {
		t.Errorf("file = %q, want %q", locs[0].file, name)
	}
	if locs[0].line != 3 {
		t.Errorf("line = %d, want 3", locs[0].line)
	}
}

func applyW(t *testing.T, src string) string {
	t.Helper()
	dir := t.TempDir()
	name := filepath.Join(dir, "f.go")
	if err := os.WriteFile(name, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := processFile(name, true); err != nil {
		t.Fatalf("processFile: %v", err)
	}
	got, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(got), "\r\n", "\n")
}
