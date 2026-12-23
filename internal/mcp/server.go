// Package mcp serves Alur over the Model Context Protocol.
//
// The protocol itself (JSON-RPC framing, initialize, tools/list, tools/call, protocol version
// negotiation) is the official go-sdk, in its stateless, JSON-response mode. What stays Alur's own is
// everything around it: who is calling (our API tokens and OAuth access tokens, with the same 401
// answers as the rest of the API), what a token may do, and the tool catalog.
//
// The contract is the v1 catalog in baseline-tools.json: a tool's name, title,
// description, input schema and access level come from it, so a tool that is
// implemented here cannot drift from what Claude and ChatGPT already know. A tool
// that is not implemented yet is not listed. An argument the catalog advertises that a handler does not carry
// out yet is refused (see deferredParams) and says so in its description.
//
// The catalog's "version" is the contract version: it moves when a tool, an argument or a description changes,
// and is reported with the build version (see Build) in whoami and in every tool's _meta.
package mcp

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"net/http"
	"sort"
	"strings"
	"sync"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"alur.work/v2/internal/auth"
	"alur.work/v2/internal/platform/httpx"
)

//go:embed baseline-tools.json
var baselineJSON []byte

// Tool is one entry of the catalog.
type Tool struct {
	Name        string          `json:"name"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
	Access      string          `json:"access"` // "read" or "write"
}

// Catalog returns the v1 tool catalog.
func Catalog() (map[string]Tool, error) {
	var f struct {
		Version string `json:"version"`
		Tools   []Tool `json:"tools"`
	}
	if err := json.Unmarshal(baselineJSON, &f); err != nil {
		return nil, err
	}
	m := make(map[string]Tool, len(f.Tools))
	for _, t := range f.Tools {
		m[t.Name] = t
	}
	return m, nil
}

// Call is what a tool handler receives. Args is the validated JSON object.
type Call struct {
	User  auth.User
	Token auth.TokenInfo
	Args  map[string]json.RawMessage
}

// Handler runs a tool. It returns a short text for the model and the structured result.
type Handler func(ctx context.Context, c Call) (text string, data any, err error)

// Server is the MCP endpoint.
type Server struct {
	Auth    *auth.Service
	Version string
	// MetadataURL is the OAuth protected-resource document a client follows to find where to sign in.
	MetadataURL string
	// Approver, when set, makes sensitive tools wait for a person (see needsApproval). Without one they run
	// as before, which only the tests and an unconfigured server do.
	Approver Approver
	// WriteGuard, when set, is asked before a write tool runs: it refuses writes to a workspace that may not be
	// changed, such as one that is read-only until it contributes.
	WriteGuard func(ctx context.Context, workspaceID uuid.UUID) error
	tools      map[string]Tool
	handlers   map[string]Handler
	inputs     map[string]*schemaNode // the compiled input schema of each tool

	once sync.Once
	sdk  http.Handler
}

// New builds a server from the catalog. Register adds the tools that exist.
func New(a *auth.Service) (*Server, error) {
	c, err := Catalog()
	if err != nil {
		return nil, err
	}
	in := make(map[string]*schemaNode, len(c))
	for name, t := range c {
		n, err := compileSchema(t.InputSchema)
		if err != nil {
			return nil, errors.New("mcp: input schema of " + name + ": " + err.Error())
		}
		in[name] = n
	}
	// A batch is not refused as a whole for a bad item: each item is held to the schema of the single-item tool
	// and answered on its own (see RegisterBatch). The batch's own schema checks the list, not what is in it.
	for tool, prop := range map[string]string{"create_work_items": "items", "update_work_items": "updates"} {
		in[tool].properties[prop].items = &schemaNode{types: []string{"object"}}
	}
	return &Server{Auth: a, Version: Build().Version, tools: c, handlers: map[string]Handler{}, inputs: in}, nil
}

// Register makes a catalog tool callable. It panics for a name that is not in
// the catalog, so a typo or a tool the contract does not know fails at start-up.
func (s *Server) Register(name string, h Handler) {
	if _, ok := s.tools[name]; !ok {
		panic("mcp: " + name + " is not in the tool catalog")
	}
	if d := deferred(name); len(d) > 0 {
		inner := h
		// The refusal is part of the handler, not of the endpoint, so a batch that calls the single-item
		// handler for each of its items is refused in the same way.
		h = func(ctx context.Context, c Call) (string, any, error) {
			if err := unsupported(args(c.Args), d...); err != nil {
				return "", nil, err
			}
			return inner(ctx, c)
		}
	}
	s.handlers[name] = h
}

// Implemented lists the tools that can be called, sorted.
func (s *Server) Implemented() []string {
	out := make([]string, 0, len(s.handlers))
	for n := range s.handlers {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// callerKey carries who is calling from ServeHTTP to the tool handlers.
type callerKey struct{}

type caller struct {
	user auth.User
	tok  auth.TokenInfo
}

// handler builds the SDK server on first use, after every tool has been registered.
func (s *Server) handler() http.Handler {
	s.once.Do(func() {
		srv := sdk.NewServer(&sdk.Implementation{Name: "alur", Version: s.Version}, nil)
		contract := ContractVersion()
		for _, name := range s.Implemented() {
			t := s.tools[name]
			ann, ok := annotationsFor(t)
			if !ok {
				panic("mcp: tool " + name + " has no annotations; add it to writeEffects in contract.go")
			}
			tool := &sdk.Tool{
				Name: t.Name, Title: t.Title, Description: t.Description, InputSchema: json.RawMessage(t.InputSchema),
				Annotations: ann, Meta: sdk.Meta{"alur.work/contract_version": contract},
			}
			if o, ok := outputSchemas[name]; ok {
				tool.OutputSchema = o
			}
			srv.AddTool(tool, s.toolHandler(name))
		}
		// Stateless: no session id, each request stands alone, and GET and DELETE are refused, as before.
		s.sdk = sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, &sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	})
	return s.sdk
}

// ServeHTTP authenticates the caller and hands the request to the SDK. A missing or bad token is a
// plain 401 in the API's own error shape.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		httpx.WriteError(w, &httpx.Error{Status: http.StatusMethodNotAllowed, Code: "method_not_allowed", Message: "use POST"})
		return
	}
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		w.Header().Set("WWW-Authenticate", `Bearer realm="alur", resource_metadata="`+s.MetadataURL+`"`)
		httpx.WriteError(w, httpx.Unauthorized())
		return
	}
	user, tok, err := s.Auth.AuthenticateToken(r.Context(), strings.TrimPrefix(h, "Bearer "))
	if err != nil {
		w.Header().Set("WWW-Authenticate", `Bearer realm="alur", error="invalid_token", resource_metadata="`+s.MetadataURL+`"`)
		httpx.WriteError(w, httpx.Unauthorized())
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	// The SDK insists that a client accepts both response kinds. We only ever answer JSON, so a client
	// that forgets the header (a script, a hand-written test) is served rather than refused.
	if a := r.Header.Get("Accept"); !strings.Contains(a, "application/json") || !strings.Contains(a, "text/event-stream") {
		r.Header.Set("Accept", "application/json, text/event-stream")
	}
	ctx := context.WithValue(r.Context(), callerKey{}, caller{user: user, tok: tok})
	s.handler().ServeHTTP(w, r.WithContext(ctx))
}

func (s *Server) toolHandler(name string) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		who, ok := ctx.Value(callerKey{}).(caller)
		if !ok {
			return toolError(&httpx.Error{Status: 401, Code: "unauthorized", Message: "not signed in"}), nil
		}
		t, h := s.tools[name], s.handlers[name]
		if t.Access == "write" && who.tok.Scope != auth.ScopeWrite {
			return toolError(&httpx.Error{Status: 403, Code: "insufficient_scope", Message: "this token can only read"}), nil
		}
		if t.Access == "write" && s.WriteGuard != nil {
			if err := s.WriteGuard(ctx, who.tok.WorkspaceID); err != nil {
				return toolError(err), nil
			}
		}
		args := map[string]json.RawMessage{}
		if raw := req.Params.Arguments; len(raw) > 0 && string(raw) != "null" {
			if err := json.Unmarshal(raw, &args); err != nil {
				return toolError(httpx.Validation("invalid arguments", map[string]string{"arguments": "must be an object"})), nil
			}
		}
		if err := checkCompiled(s.inputs[name], args); err != nil {
			return toolError(err), nil
		}
		if s.Approver != nil {
			if summary, needed := needsApproval(name, args); needed {
				if err := s.Approver.Gate(ctx, who.user, who.tok, name, summary, args); err != nil {
					return toolError(err), nil
				}
			}
		}
		text, data, err := h(ctx, Call{User: who.user, Token: who.tok, Args: args})
		if err != nil {
			return toolError(err), nil
		}
		body := mustJSON(data)
		checkOutput(name, []byte(body))
		return &sdk.CallToolResult{
			Content:           []sdk.Content{&sdk.TextContent{Text: text}, &sdk.TextContent{Text: body}},
			StructuredContent: data,
		}, nil
	}
}

// toolError is how a tool reports a failure the model can act on: a result flagged isError, carrying the
// API's error shape, not a protocol error.
func toolError(err error) *sdk.CallToolResult {
	var e *httpx.Error
	if !errors.As(err, &e) {
		e = &httpx.Error{Status: 500, Code: "internal", Message: "internal error"}
	}
	fields := e.Fields
	if fields == nil {
		fields = map[string]string{}
	}
	body := map[string]any{"error": map[string]any{"code": e.Code, "message": e.Message, "fields": fields}}
	raw, _ := json.Marshal(body)
	return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: string(raw)}}, StructuredContent: body}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
