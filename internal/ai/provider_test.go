package ai

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAnthropicSendsTheMessagesRequestAndReadsTheText(t *testing.T) {
	var gotKey, gotVersion, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotKey, gotVersion, gotBody = r.Header.Get("x-api-key"), r.Header.Get("anthropic-version"), string(b)
		if r.URL.Path != "/v1/messages" {
			t.Errorf("path %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"Hello "},{"type":"tool_use"},{"type":"text","text":"there"}]}`))
	}))
	defer srv.Close()
	p := &Anthropic{APIKey: "k", Model: "m", BaseURL: srv.URL}
	out, err := p.Complete(context.Background(), "be brief", "hi")
	if err != nil || out != "Hello there" {
		t.Fatalf("%q %v", out, err)
	}
	if gotKey != "k" || gotVersion != "2023-06-01" || !strings.Contains(gotBody, `"system":"be brief"`) || !strings.Contains(gotBody, `"model":"m"`) || !strings.Contains(gotBody, `"content":"hi"`) {
		t.Errorf("request: key %q version %q body %s", gotKey, gotVersion, gotBody)
	}
}

func TestAnthropicErrorsDoNotLeakTheBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(401)
		_, _ = w.Write([]byte(`{"error":"invalid x-api-key secret-key-text"}`))
	}))
	defer srv.Close()
	_, err := (&Anthropic{APIKey: "k", Model: "m", BaseURL: srv.URL}).Complete(context.Background(), "s", "u")
	if err == nil || strings.Contains(err.Error(), "secret-key-text") || !strings.Contains(err.Error(), "401") {
		t.Errorf("error: %v", err)
	}
}

func TestOpenAICompatibleSendsChatCompletionsAndReadsTheText(t *testing.T) {
	var gotAuth, gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotAuth, gotPath, gotBody = r.Header.Get("authorization"), r.URL.Path, string(b)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"  Hello there "}}]}`))
	}))
	defer srv.Close()
	out, err := (&OpenAICompatible{APIKey: "k", Model: "m", BaseURL: srv.URL + "/v1/"}).Complete(context.Background(), "be brief", "hi")
	if err != nil || out != "Hello there" {
		t.Fatalf("%q %v", out, err)
	}
	if gotAuth != "Bearer k" || gotPath != "/v1/chat/completions" || !strings.Contains(gotBody, `"role":"system"`) || !strings.Contains(gotBody, `"model":"m"`) {
		t.Errorf("request: auth %q path %q body %s", gotAuth, gotPath, gotBody)
	}
	// A local server may need no key: none is sent.
	_, _ = (&OpenAICompatible{Model: "m", BaseURL: srv.URL}).Complete(context.Background(), "s", "u")
	if gotAuth != "" {
		t.Errorf("an empty key sent %q", gotAuth)
	}
}

func TestOpenAICompatibleErrorsDoNotLeakTheBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(401)
		_, _ = w.Write([]byte(`{"error":"bad key secret-key-text"}`))
	}))
	defer srv.Close()
	_, err := (&OpenAICompatible{APIKey: "k", Model: "m", BaseURL: srv.URL}).Complete(context.Background(), "s", "u")
	if err == nil || strings.Contains(err.Error(), "secret-key-text") || !strings.Contains(err.Error(), "401") {
		t.Errorf("error: %v", err)
	}
}

func TestAModelAtAPrivateAddressIsNotReached(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"inside"}}]}`))
	}))
	defer srv.Close()
	closed := &Service{}
	if _, err := (&OpenAICompatible{Model: "m", BaseURL: srv.URL, Client: closed.client()}).Complete(context.Background(), "s", "u"); err == nil {
		t.Error("a private address was reached")
	}
	open := &Service{AllowPrivate: true}
	if out, err := (&OpenAICompatible{Model: "m", BaseURL: srv.URL, Client: open.client()}).Complete(context.Background(), "s", "u"); err != nil || out != "inside" {
		t.Errorf("an allowed address: %q %v", out, err)
	}
}
