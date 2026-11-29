package models

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type cliOpencodeAdapter struct {
	program string
	model   string
	timeout time.Duration
	maxCtx  int
}

func newCLIOpencode(endpoint, model, _ string, timeoutMS, contextChars int, _ map[string]string) (Model, error) {
	prog := endpoint
	if prog == "" {
		prog = "opencode"
	}
	t := time.Duration(timeoutMS) * time.Millisecond
	if t <= 0 {
		t = 5 * time.Minute
	}
	return &cliOpencodeAdapter{program: prog, model: model, timeout: t, maxCtx: contextChars}, nil
}

func (a *cliOpencodeAdapter) Complete(ctx context.Context, r Request) (Response, error) {
	prompt := r.Prompt
	if len(r.Schema) > 0 {
		prompt += "\n\nAnswer with one JSON value that matches this JSON Schema: " + string(r.Schema)
	}
	if err := checkPromptLength(prompt, a.maxCtx); err != nil {
		return Response{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	ask := prompt
	for run := 0; ; run++ {
		text, err := a.runOnce(ctx, ask)
		if err != nil || len(r.Schema) == 0 {
			return Response{Text: text}, err
		}
		mismatch := schemaMismatch(r.Schema, text)
		if mismatch == "" {
			return Response{Text: text}, nil
		}
		if run == 1 {
			return Response{}, requestFailure(fmt.Errorf("The model's answer does not match the asked shape: %s", mismatch))
		}
		ask = prompt + "\n\nYour previous answer did not match the schema: " + mismatch + ". Answer again."
	}
}

func (a *cliOpencodeAdapter) runOnce(ctx context.Context, prompt string) (string, error) {
	env := append(IsolatedEnv(),
		"OPENCODE_DISABLE_PROJECT_CONFIG=1",
		"OPENCODE_DISABLE_EXTERNAL_SKILLS=1",
		"OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=1",
	)
	out, err := RunCLI(ctx, a.program,
		[]string{"run", "--pure", "--format", "json", "--model", a.model},
		prompt, env, maxModelCLIOutput)
	if err != nil {
		return "", cliRunFailure(err)
	}
	var text strings.Builder
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var ev struct {
			Type string `json:"type"`
			Part struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"part"`
			Error any `json:"error"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		if ev.Type == "error" {
			return "", fmt.Errorf("opencode error: %v", ev.Error)
		}
		if strings.Contains(ev.Type, "tool") || ev.Part.Type == "tool" {
			return "", requestFailure(fmt.Errorf("provider attempted a tool call"))
		}
		if ev.Type == "text" {
			text.WriteString(ev.Part.Text)
		}
	}
	if text.Len() == 0 {
		return "", fmt.Errorf("No text from opencode: check the sign-in and the model")
	}
	return unwrapFence(text.String()), nil
}
