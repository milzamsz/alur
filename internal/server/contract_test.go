package server_test

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/go-chi/chi/v5"
)

const (
	specPath       = "../../api/openapi.yaml"
	undocumentedFn = "../../api/undocumented-routes.txt"
)

var (
	specOnce   sync.Once
	specDoc    *openapi3.T
	specRouter routers.Router
	specErr    error
)

func loadSpec() (*openapi3.T, routers.Router, error) {
	specOnce.Do(func() {
		ctx := context.Background()
		specDoc, specErr = openapi3.NewLoader().LoadFromFile(specPath)
		if specErr != nil {
			return
		}
		if specErr = specDoc.Validate(ctx); specErr != nil {
			return
		}
		specRouter, specErr = gorillamux.NewRouter(specDoc)
	})
	return specDoc, specRouter, specErr
}

// exercised remembers which documented operations the tests really called.
var exercised = struct {
	sync.Mutex
	ops map[string]bool
}{ops: map[string]bool{}}

// TestMain fails a full run of the package when the spec describes an operation that no
// test ever called: a documented operation without traffic is a promise nothing checks.
func TestMain(m *testing.M) {
	code := m.Run()
	if f := flag.Lookup("test.run"); code == 0 && f != nil && f.Value.String() == "" && !testing.Short() {
		doc, _, err := loadSpec()
		if err != nil {
			fmt.Fprintln(os.Stderr, "openapi spec:", err)
			os.Exit(1)
		}
		var never []string
		for path, item := range doc.Paths.Map() {
			for method := range item.Operations() {
				if !exercised.ops[method+" "+path] {
					never = append(never, method+" "+path)
				}
			}
		}
		if os.Getenv("ALUR_V2_TEST_POSTGRES_URL") != "" && len(never) > 0 {
			sort.Strings(never)
			fmt.Fprintln(os.Stderr, "FAIL: operations in openapi.yaml that no test called:\n  "+strings.Join(never, "\n  "))
			code = 1
		}
	}
	os.Exit(code)
}

// capture records what a handler wrote while still passing it to the client.
type capture struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

// Unwrap and Flush let a streaming response (server-sent events) through the recorder.
func (c *capture) Unwrap() http.ResponseWriter { return c.ResponseWriter }
func (c *capture) Flush() {
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (c *capture) WriteHeader(code int) {
	if c.status == 0 {
		c.status = code
	}
	c.ResponseWriter.WriteHeader(code)
}

func (c *capture) Write(b []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	c.body.Write(b)
	return c.ResponseWriter.Write(b)
}

// contract wraps the real handler so that every request any test makes to a documented
// operation has its response checked against api/openapi.yaml: status code, headers,
// content type and body schema. Operations the spec does not describe yet are skipped here
// and held in check by TestEveryRouteIsDocumentedOrListed.
func contract(t testing.TB, h http.Handler) http.Handler {
	_, router, err := loadSpec()
	if err != nil {
		t.Fatalf("openapi spec: %v", err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := &capture{ResponseWriter: w}
		h.ServeHTTP(c, r)
		route, params, err := router.FindRoute(r)
		if err != nil {
			return // not described yet
		}
		exercised.Lock()
		exercised.ops[route.Method+" "+route.Path] = true
		exercised.Unlock()
		if c.status == 0 {
			c.status = http.StatusOK
		}
		in := &openapi3filter.ResponseValidationInput{
			RequestValidationInput: &openapi3filter.RequestValidationInput{Request: r, PathParams: params, Route: route},
			Status:                 c.status,
			Header:                 c.Header(),
			Options:                &openapi3filter.Options{IncludeResponseStatus: true},
		}
		// An event stream has no body to check against a schema: its status and headers are checked.
		if strings.HasPrefix(c.Header().Get("Content-Type"), "text/event-stream") {
			in.Options.ExcludeResponseBody = true
		}
		in.SetBodyBytes(c.body.Bytes())
		if err := openapi3filter.ValidateResponse(r.Context(), in); err != nil {
			t.Errorf("response breaks the contract: %s %s -> %d: %v", r.Method, r.URL.Path, c.status, err)
		}
	})
}

func TestSpecIsValid(t *testing.T) {
	if _, _, err := loadSpec(); err != nil {
		t.Fatal(err)
	}
}

// Every route the server registers must be in the spec or on the shrinking list of routes
// still to be written down, and the list must not name routes that are documented or gone.
func TestEveryRouteIsDocumentedOrListed(t *testing.T) {
	doc, _, err := loadSpec()
	if err != nil {
		t.Fatal(err)
	}
	e, _, _ := setup(t)
	// A mounted router answers both /x and /x/, and chi reports the latter. The spec uses
	// the form without the trailing slash, which is what clients call.
	norm := func(route string) string {
		if len(route) > 1 {
			route = strings.TrimSuffix(route, "/")
		}
		return route
	}
	documented := map[string]bool{}
	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			documented[method+" "+norm(path)] = true
		}
	}
	raw, err := os.ReadFile(undocumentedFn)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, l := range strings.Split(string(raw), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			m, p, _ := strings.Cut(l, " ")
			listed[m+" "+norm(p)] = true
		}
	}
	registered := map[string]bool{}
	r := e.handler.(chi.Routes)
	_ = chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		registered[method+" "+norm(route)] = true
		return nil
	})
	var problems []string
	for k := range registered {
		switch {
		case documented[k] && listed[k]:
			problems = append(problems, "documented but still on the undocumented list: "+k)
		case !documented[k] && !listed[k]:
			problems = append(problems, "registered but neither in openapi.yaml nor on the list: "+k)
		}
	}
	for k := range documented {
		if !registered[k] {
			problems = append(problems, "in openapi.yaml but the server has no such route: "+k)
		}
	}
	for k := range listed {
		if !registered[k] {
			problems = append(problems, "on the undocumented list but the server has no such route: "+k)
		}
	}
	sort.Strings(problems)
	for _, p := range problems {
		t.Error(p)
	}
}
