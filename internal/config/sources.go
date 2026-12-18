package config

import (
	"bytes"
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

type OldSource struct {
	Name    string `yaml:"name"`
	URL     string `yaml:"url"`
	Enabled bool   `yaml:"enabled"`
}

func MoveSources(path string, move func([]OldSource) error) error {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading settings file: %w", err)
	}
	var doc yaml.Node
	if yaml.Unmarshal(data, &doc) != nil || doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	root := doc.Content[0]
	var held *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "sources" {
			held = root.Content[i+1]
		}
	}
	if held == nil {
		return nil
	}
	var old []OldSource
	for _, item := range held.Content {
		s := OldSource{Enabled: true}
		if item.Kind == yaml.MappingNode && item.Decode(&s) == nil {
			old = append(old, s)
		}
	}
	if err := move(old); err != nil {
		return err
	}
	removeMappingKey(root, "sources")
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return fmt.Errorf("encoding settings: %w", err)
	}
	_ = enc.Close()
	if err := writeBackup(path, buf.Bytes()); err != nil {
		return fmt.Errorf("writing backup: %w", err)
	}
	if err := AtomicWrite(path, buf.Bytes()); err != nil {
		return fmt.Errorf("writing settings: %w", err)
	}
	return nil
}
