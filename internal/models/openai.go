package models

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type openaiAdapter struct {
	endpoint string
	model    string
	apiKey   string
	client   *http.Client
}

func newOpenAI(endpoint, model, keyEnv string, timeoutMS, _ int, secrets map[string]string) (Model, error) {
	t := time.Duration(timeoutMS) * time.Millisecond
	if t <= 0 {
		t = 2 * time.Minute
	}
	return &openaiAdapter{
		endpoint: strings.TrimRight(endpoint, "/"),
		model:    model,
		apiKey:   resolveKey(keyEnv, secrets),
		client:   &http.Client{Timeout: t},
	}, nil
}

func resolveKey(keyEnv string, secrets map[string]string) string {
	if v := os.Getenv(keyEnv); v != "" {
		return v
	}
	return secrets[keyEnv]
}

type openaiMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type openaiResponseFormat struct {
	Type       string          `json:"type"`
	JSONSchema json.RawMessage `json:"json_schema,omitempty"`
}

type openaiReq struct {
	Model          string                `json:"model"`
	Messages       []openaiMessage       `json:"messages"`
	Stream         bool                  `json:"stream"`
	ResponseFormat *openaiResponseFormat `json:"response_format,omitempty"`
}

type openaiResp struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

func (a *openaiAdapter) Complete(ctx context.Context, r Request) (Response, error) {
	body := openaiReq{
		Model:    a.model,
		Messages: []openaiMessage{{Role: "user", Content: r.Prompt}},
		Stream:   false,
	}
	if len(r.Schema) > 0 {
		js, _ := json.Marshal(map[string]any{"name": "output", "strict": true, "schema": stripConstraints(r.Schema)})
		body.ResponseFormat = &openaiResponseFormat{Type: "json_schema", JSONSchema: js}
	}
	b, err := json.Marshal(body)
	if err != nil {
		return Response{}, fmt.Errorf("openai: marshal: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.endpoint+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		return Response{}, fmt.Errorf("openai: request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if a.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+a.apiKey)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return Response{}, fmt.Errorf("openai: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		if body := bytes.TrimSpace(msg); len(body) > 0 {
			return Response{}, fmt.Errorf("openai: status %d: %s", resp.StatusCode, body)
		}
		return Response{}, fmt.Errorf("openai: status %d", resp.StatusCode)
	}
	var out openaiResp
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return Response{}, fmt.Errorf("openai: decode: %w", err)
	}
	if len(out.Choices) == 0 {
		return Response{}, fmt.Errorf("openai: no choices in response")
	}
	return Response{
		Text:      out.Choices[0].Message.Content,
		InTokens:  out.Usage.PromptTokens,
		OutTokens: out.Usage.CompletionTokens,
	}, nil
}

var strictExcluded = map[string]bool{"maxItems": true, "minItems": true, "minLength": true, "maxLength": true, "minimum": true, "maximum": true, "multipleOf": true}

func stripConstraints(schema json.RawMessage) json.RawMessage {
	var v any
	if json.Unmarshal(schema, &v) != nil {
		return schema
	}
	var walk func(any)
	walk = func(v any) {
		if m, ok := v.(map[string]any); ok {
			for k := range strictExcluded {
				delete(m, k)
			}
			for _, val := range m {
				walk(val)
			}
		} else if arr, ok := v.([]any); ok {
			for _, e := range arr {
				walk(e)
			}
		}
	}
	walk(v)
	if out, err := json.Marshal(v); err == nil {
		return out
	}
	return schema
}
