package config

type AccountProvider struct {
	Name   string   `json:"name"`
	Models []string `json:"models"`
}

var AccountProviders = []AccountProvider{
	{Name: "anthropic", Models: []string{"claude-haiku-5-5", "claude-sonnet-5-5"}},
	{Name: "openai", Models: []string{"gpt-4o-mini", "gpt-4o"}},
}
