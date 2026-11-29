package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestAPIDescriptionSaysWhatRawRoutesAnswer(t *testing.T) {
	out := filepath.Join(t.TempDir(), "openapi.yaml")
	if err := cmdGenAPI([]string{"--out", out}, io.Discard, io.Discard); err != nil {
		t.Fatalf("gen-api: %v", err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read description: %v", err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			Responses map[string]struct {
				Content map[string]struct {
					Schema map[string]any `yaml:"schema"`
				} `yaml:"content"`
			} `yaml:"responses"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse description: %v", err)
	}
	resp := doc.Paths["/api/documents"]["post"].Responses
	got := resp["200"].Content["application/json"].Schema["$ref"]
	if got != "#/components/schemas/DocumentItem" {
		t.Errorf("POST /api/documents 200 application/json schema = %v, want DocumentItem (204 or no JSON means the declared answer was ignored)", got)
	}
}
