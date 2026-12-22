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
