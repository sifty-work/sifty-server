package locate

import (
	_ "embed"

	"gopkg.in/yaml.v3"
)

//go:embed employers.yaml
var embeddedEmployers []byte

type Employer struct {
	System string `yaml:"system"`
	Board  string `yaml:"board"`
}

var employers = func() map[string]Employer {
	var f struct {
		Employers map[string]Employer `yaml:"employers"`
	}
	if err := yaml.Unmarshal(embeddedEmployers, &f); err != nil {
		panic("locate: cannot parse embedded employers.yaml: " + err.Error())
	}
	return f.Employers
}()
