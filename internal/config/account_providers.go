package config

import "slices"

type AccountModel struct {
	Name        string `json:"name"`
	CheckCost   string `json:"checkCost"`
	AnswersCost string `json:"answersCost"`
	Recommended bool   `json:"recommended"`
}

type AccountProvider struct {
	Name   string         `json:"name"`
	Label  string         `json:"label"`
	Models []AccountModel `json:"models"`
}

var AccountProviders = []AccountProvider{
	{Name: "anthropic", Label: "Anthropic", Models: []AccountModel{
		{Name: "claude-haiku-5-5", CheckCost: "About $0.001 per check", AnswersCost: "About $0.0009 per draft, $0.0008 per revision", Recommended: true},
		{Name: "claude-sonnet-5-5", CheckCost: "About $0.015 per check", AnswersCost: "About $0.013 per draft, $0.012 per revision"},
	}},
	{Name: "openai", Label: "OpenAI", Models: []AccountModel{
		{Name: "gpt-4o-mini", CheckCost: "About $0.0001 per check", AnswersCost: "About $0.0004 per draft, $0.00035 per revision"},
		{Name: "gpt-4o", CheckCost: "About $0.004 per check", AnswersCost: "About $0.014 per draft, $0.013 per revision"},
	}},
}

var OwnSearchProviders = ownSearchProviders("tavily", "firecrawl")

func ownSearchProviders(names ...string) []SearchProvider {
	var out []SearchProvider
	for _, p := range SearchProviders {
		if slices.Contains(names, p.Name) {
			out = append(out, p)
		}
	}
	return out
}

func OwnSearchLabel(name string) string {
	for _, p := range OwnSearchProviders {
		if p.Name == name {
			return p.Label
		}
	}
	return name
}
