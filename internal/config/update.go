package config

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/db"
	"gopkg.in/yaml.v3"
)

func (s *Store) Update(fn func(c *Config) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	newCfg := s.cfg
	newCfg.Weights, newCfg.Rates = maps.Clone(s.cfg.Weights), maps.Clone(s.cfg.Rates)
	newCfg.Providers = maps.Clone(s.cfg.Providers)
	newCfg.Work = maps.Clone(s.cfg.Work)
	if err := fn(&newCfg); err != nil {
		switch err.(type) {
		case apperr.Invalid, apperr.NotFound, apperr.Conflict, apperr.Busy:
			return err
		}
		return apperr.Invalid{Message: err.Error()}
	}

	if err := Validate(newCfg); err != nil {
		return apperr.Invalid{Message: err.Error()}
	}

	var rootNode *yaml.Node
	fileData, readErr := os.ReadFile(s.path)
	if readErr == nil {
		var doc yaml.Node
		if _, _, err := parse(fileData); err != nil || yaml.Unmarshal(fileData, &doc) != nil {
			return apperr.Invalid{Message: "Your settings file cannot be read, so this change was not saved. Correct it in Settings › Advanced."}
		}
		if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
			rootNode = doc.Content[0]
		}
	} else if !os.IsNotExist(readErr) {
		return fmt.Errorf("reading settings file: %w", readErr)
	}
	if rootNode == nil {
		rootNode = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	} else if len(rootNode.Content) == 0 {
		rootNode.Style = 0
	}

	applyDiff(rootNode, s.cfg, newCfg)

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	docNode := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{rootNode}}
	if err := enc.Encode(docNode); err != nil {
		return fmt.Errorf("encoding settings: %w", err)
	}
	_ = enc.Close()

	if readErr == nil {
		if err := writeBackup(s.path, buf.Bytes()); err != nil {
			return fmt.Errorf("writing backup: %w", err)
		}
	}

	if err := AtomicWrite(s.path, buf.Bytes()); err != nil {
		return fmt.Errorf("writing settings: %w", err)
	}

	s.cfg = newCfg
	return nil
}

func (s *Store) Replace(text string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(text) == "" {
		return nil, apperr.Invalid{Message: "The settings file is empty."}
	}
	cfg, unknown, err := parse([]byte(text))
	if err != nil {
		return nil, apperr.Invalid{Message: RefusalSentence(err)}
	}
	if _, statErr := os.Stat(s.path); statErr == nil {
		if err := writeBackup(s.path, []byte(text)); err != nil {
			return nil, fmt.Errorf("writing backup: %w", err)
		}
	}
	if err := AtomicWrite(s.path, []byte(text)); err != nil {
		return nil, fmt.Errorf("writing settings: %w", err)
	}
	s.cfg = cfg
	return unknown, nil
}

func applyDiff(root *yaml.Node, old, new Config) {
	if old.Port != new.Port {
		setScalar(root, "port", fmt.Sprintf("%d", new.Port), "!!int")
	}
	if old.Debug != new.Debug {
		setScalar(root, "debug", strconv.FormatBool(new.Debug), "!!bool")
	}
	if old.Collection != new.Collection {
		coll := ensureMapping(root, "collection")
		if old.Collection.Auto != new.Collection.Auto {
			setScalar(coll, "auto", strconv.FormatBool(new.Collection.Auto), "!!bool")
		}
		if old.Collection.Interval != new.Collection.Interval {
			setScalar(coll, "interval",
				shortDuration(time.Duration(new.Collection.Interval)), "!!str")
		}
		if old.Collection.MaxAgeMonths != new.Collection.MaxAgeMonths {
			if new.Collection.MaxAgeMonths == 0 {
				removeMappingKey(coll, "max_age_months")
			} else {
				setScalar(coll, "max_age_months", strconv.Itoa(new.Collection.MaxAgeMonths), "!!int")
			}
		}
	}
	for i, m := range [][2]map[string]float64{{old.Weights, new.Weights}, {old.Rates, new.Rates}} {
		if !maps.Equal(m[0], m[1]) {
			node := ensureMapping(root, []string{"weights", "rates"}[i])
			for _, k := range slices.Sorted(maps.Keys(m[1])) {
				if m[1][k] != m[0][k] {
					setScalar(node, k, strconv.FormatFloat(m[1][k], 'g', -1, 64), "")
				}
			}
		}
	}
	if !maps.Equal(old.Providers, new.Providers) {
		applyProviders(root, new.Providers)
	}
	if !maps.Equal(old.Work, new.Work) {
		applyWork(root, new.Work)
	}
	if old.AllowPaidBulk != new.AllowPaidBulk {
		setScalar(root, "allow_paid_bulk", strconv.FormatBool(new.AllowPaidBulk), "!!bool")
	}
	if new.PreciseReading != nil && (old.PreciseReading == nil || *old.PreciseReading != *new.PreciseReading) {
		setScalar(root, "precise_reading", strconv.FormatBool(*new.PreciseReading), "!!bool")
	}
	if !slices.Equal(old.OnlyWhenStated, new.OnlyWhenStated) {
		var doc yaml.Node
		doc.Encode(append([]string{}, new.OnlyWhenStated...))
		setNodeValue(root, "only_when_stated", &doc)
	}
	if !slices.Equal(old.WebSearch, new.WebSearch) || scalarAt(root, "web_search") {
		var doc yaml.Node
		doc.Encode(append([]string{}, new.WebSearch...))
		setNodeValue(root, "web_search", &doc)
	}
	if old.DailyModelLimit != new.DailyModelLimit {
		setScalar(root, "daily_model_limit", strconv.Itoa(new.DailyModelLimit), "!!int")
	}
}

func applyProviders(root *yaml.Node, providers map[string]ProviderConfig) {
	if len(providers) == 0 {
		removeMappingKey(root, "providers")
		return
	}
	var doc yaml.Node
	doc.Encode(providers)
	setNodeValue(root, "providers", &doc)
}

func applyWork(root *yaml.Node, work WorkConfig) {
	var doc yaml.Node
	if len(work) > 0 {
		doc.Encode(work)
	}
	if len(doc.Content) == 0 {
		removeMappingKey(root, "work")
		return
	}
	setNodeValue(root, "work", &doc)
}

func setNodeValue(parent *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(parent.Content); i += 2 {
		if parent.Content[i].Value == key {
			parent.Content[i+1] = value
			return
		}
	}
	parent.Content = append(parent.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		value,
	)
}

func scalarAt(parent *yaml.Node, key string) bool {
	for i := 0; i+1 < len(parent.Content); i += 2 {
		if parent.Content[i].Value == key {
			return parent.Content[i+1].Kind == yaml.ScalarNode
		}
	}
	return false
}

func setScalar(parent *yaml.Node, key, value, tag string) {
	for i := 0; i+1 < len(parent.Content); i += 2 {
		if parent.Content[i].Value == key {
			v := parent.Content[i+1]
			v.Kind = yaml.ScalarNode
			v.Tag = tag
			v.Value = value
			v.Content = nil
			return
		}
	}
	parent.Content = append(parent.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value},
	)
}

func ensureMapping(parent *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(parent.Content); i += 2 {
		if parent.Content[i].Value == key {
			n := parent.Content[i+1]
			if n.Kind != yaml.MappingNode {
				n.Kind = yaml.MappingNode
				n.Tag = "!!map"
				n.Value = ""
				n.Content = nil
			}
			return n
		}
	}
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	parent.Content = append(parent.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		m,
	)
	return m
}

func removeMappingKey(node *yaml.Node, key string) {
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			node.Content = append(node.Content[:i], node.Content[i+2:]...)
			return
		}
	}
}

func writeBackup(settingsPath string, data []byte) error {
	backupDir := backupsDir(settingsPath)
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		return err
	}

	ts := time.Now().UTC().Format("20060102T150405.000000000Z")
	backupPath := filepath.Join(backupDir, "sifty-"+ts+".yaml")
	if err := os.WriteFile(backupPath, data, 0600); err != nil {
		return err
	}

	return db.PruneBackups(backupDir, ".yaml", 10)
}

func AtomicWrite(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".sifty-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()

	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil {
		os.Remove(tmpPath)
		return werr
	}
	if cerr != nil {
		os.Remove(tmpPath)
		return cerr
	}

	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return nil
}
