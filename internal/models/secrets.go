package models

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type Secrets struct {
	values map[string]string
}

func OpenCredentials(dir string) (*Secrets, error) {
	s := &Secrets{values: map[string]string{}}
	if dir == "" {
		return s, nil
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := strings.TrimPrefix(e.Name(), "sifty.")
		if name == "" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return s, err
		}
		s.values[name] = strings.TrimRight(string(data), "\r\n")
	}
	return s, nil
}

func (s *Secrets) Snapshot() map[string]string {
	return maps.Clone(s.values)
}

func (s *Secrets) Values() []string {
	return slices.Collect(maps.Values(s.values))
}

func (s *Secrets) Get(name string) string {
	return s.values[name]
}
