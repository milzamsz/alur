// Package ai holds the assistant features: answering a question from the work and pages a person can see, summarizing
// a work item, and suggesting how to triage an intake request. It is off until a model key is set. What a model says
// is only ever shown to the person who asked; it never changes anything by itself.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Provider is a language model.
type Provider interface {
	Complete(ctx context.Context, system, user string) (string, error)
}

// Anthropic talks to the Messages API.
type Anthropic struct {
	APIKey  string
	Model   string
	BaseURL string // empty means https://api.anthropic.com
	Client  *http.Client
}

// Complete asks the model one question and returns its text.
func (a *Anthropic) Complete(ctx context.Context, system, user string) (string, error) {
	return a.send(ctx, system, user)
}

// send posts one user turn, which is a string or a list of content blocks.
func (a *Anthropic) send(ctx context.Context, system string, user any) (string, error) {
	base := strings.TrimRight(a.BaseURL, "/")
	if base == "" {
		base = "https://api.anthropic.com"
	}
	body, _ := json.Marshal(map[string]any{
		"model": a.Model, "max_tokens": 1024, "system": system,
		"messages": []map[string]any{{"role": "user", "content": user}},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/messages", bytes.NewReader(body)) // #nosec G704 -- the address is operator configuration or a workspace model, whose client refuses private addresses
	if err != nil {
		return "", err
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("x-api-key", a.APIKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	c := a.Client
	if c == nil {
		c = &http.Client{Timeout: 60 * time.Second}
	}
	res, err := c.Do(req) // #nosec G704 -- see the request above: the client's dialer refuses private addresses
	if err != nil {
		return "", errors.New("the model could not be reached")
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the model answered %d", res.StatusCode)
	}
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", errors.New("the model's answer could not be read")
	}
	var sb strings.Builder
	for _, c := range out.Content {
		if c.Type == "text" {
			sb.WriteString(c.Text)
		}
	}
	return strings.TrimSpace(sb.String()), nil
}

// OpenAICompatible talks to any server that speaks the Chat Completions API: OpenAI itself, and the many gateways and
// local servers (OpenRouter, Together, Groq, vLLM, Ollama, LiteLLM) that copy it.
type OpenAICompatible struct {
	APIKey  string // empty is allowed: a local server may need none
	Model   string
	BaseURL string // for example https://api.openai.com/v1
	Client  *http.Client
}

// Complete asks the model one question and returns its text.
func (o *OpenAICompatible) Complete(ctx context.Context, system, user string) (string, error) {
	return o.send(ctx, system, user)
}

// send posts one user turn, which is a string or a list of content parts.
func (o *OpenAICompatible) send(ctx context.Context, system string, user any) (string, error) {
	base := strings.TrimRight(o.BaseURL, "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	body, _ := json.Marshal(map[string]any{
		"model": o.Model, "max_tokens": 1024,
		"messages": []map[string]any{{"role": "system", "content": system}, {"role": "user", "content": user}},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(body)) // #nosec G704 -- the address is a workspace model, whose client refuses private addresses
	if err != nil {
		return "", err
	}
	req.Header.Set("content-type", "application/json")
	if o.APIKey != "" {
		req.Header.Set("authorization", "Bearer "+o.APIKey)
	}
	c := o.Client
	if c == nil {
		c = &http.Client{Timeout: 60 * time.Second}
	}
	res, err := c.Do(req) // #nosec G704 -- see the request above: the client's dialer refuses private addresses
	if err != nil {
		return "", errors.New("the model could not be reached")
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the model answered %d", res.StatusCode)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Choices) == 0 {
		return "", errors.New("the model's answer could not be read")
	}
	return strings.TrimSpace(out.Choices[0].Message.Content), nil
}

// ServerProvider is the model of the server itself, from its configuration: none when it has no key. A workspace can
// bring its own, which takes the place of this one for that workspace.
func ServerProvider(apiKey, model, baseURL string) Provider {
	if apiKey == "" {
		return nil
	}
	return &Anthropic{APIKey: apiKey, Model: model, BaseURL: baseURL}
}

// CompleteWithFiles asks the model a question that comes with images and PDFs.
func (a *Anthropic) CompleteWithFiles(ctx context.Context, system, user string, files []File) (string, error) {
	content := []map[string]any{}
	for _, f := range files {
		kind := "image"
		if f.ContentType == "application/pdf" {
			kind = "document"
		}
		content = append(content, map[string]any{"type": kind, "source": map[string]any{"type": "base64", "media_type": f.ContentType, "data": b64(f.Data)}})
	}
	content = append(content, map[string]any{"type": "text", "text": user})
	return a.send(ctx, system, content)
}

// CompleteWithFiles asks the model a question that comes with images. The Chat Completions API takes no PDF, so a PDF is
// refused rather than silently dropped.
func (o *OpenAICompatible) CompleteWithFiles(ctx context.Context, system, user string, files []File) (string, error) {
	content := []map[string]any{}
	for _, f := range files {
		if f.ContentType == "application/pdf" {
			return "", ErrNoPDF
		}
		content = append(content, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:" + f.ContentType + ";base64," + b64(f.Data)}})
	}
	content = append(content, map[string]any{"type": "text", "text": user})
	return o.send(ctx, system, content)
}

// ErrNoPDF says the model cannot read a PDF.
var ErrNoPDF = errors.New("this model cannot read a PDF")
