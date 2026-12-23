// Package brunogen writes a Bruno collection (https://www.usebruno.com) from the OpenAPI contract: one request
// file per operation, grouped by tag, plus a collection file and a local environment.
//
// A collection that people maintain by hand drifts from the API. This one is generated, and a test fails when
// the committed files differ from what the contract produces, so the collection always matches it. Nothing
// secret is ever written: the token is an empty secret variable of the environment.
package brunogen

import (
	"fmt"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// Generate returns the files of the collection, by path relative to the collection directory.
func Generate(doc *openapi3.T) (map[string]string, error) {
	files := map[string]string{
		"bruno.json": `{
  "version": "1",
  "name": "Alur API",
  "type": "collection",
  "ignore": ["node_modules", ".git"]
}
`,
	}

	type op struct {
		path, method string
		o            *openapi3.Operation
		item         *openapi3.PathItem
	}
	var ops []op
	for path, item := range doc.Paths.Map() {
		for method, o := range item.Operations() {
			ops = append(ops, op{path, method, o, item})
		}
	}
	sort.Slice(ops, func(i, j int) bool {
		if ops[i].path != ops[j].path {
			return ops[i].path < ops[j].path
		}
		return ops[i].method < ops[j].method
	})

	vars := map[string]bool{"baseUrl": true}
	for n, x := range ops {
		if x.o.OperationID == "" {
			return nil, fmt.Errorf("%s %s has no operationId", x.method, x.path)
		}
		tag := "other"
		if len(x.o.Tags) > 0 {
			tag = x.o.Tags[0]
		}
		var b strings.Builder
		fmt.Fprintf(&b, "meta {\n  name: %s\n  type: http\n  seq: %d\n}\n\n", oneLine(firstNonEmpty(x.o.Summary, x.o.OperationID)), n+1)

		// path variables become environment variables
		url := x.path
		for _, p := range pathParams(x.path) {
			name := p
			if p == "token" {
				name = "linkToken" // the address of a public form or a webhook, not the API token, which is the secret variable "token"
			}
			url = strings.ReplaceAll(url, "{"+p+"}", "{{"+name+"}}")
			vars[name] = true
		}
		public := x.o.Security != nil && len(*x.o.Security) == 0
		auth := "bearer"
		if public {
			auth = "none"
		}
		body := jsonBody(x.o)
		bodyKind := "none"
		if body != "" {
			bodyKind = "json"
		}
		fmt.Fprintf(&b, "%s {\n  url: {{baseUrl}}%s\n  body: %s\n  auth: %s\n}\n\n", strings.ToLower(x.method), url, bodyKind, auth)

		var query []string
		for _, ref := range append(append(openapi3.Parameters{}, x.item.Parameters...), x.o.Parameters...) {
			p := ref.Value
			if p == nil || p.In != "query" {
				continue
			}
			prefix := "~" // a Bruno parameter starting with ~ is switched off until the person turns it on
			if p.Required {
				prefix = ""
			}
			query = append(query, fmt.Sprintf("  %s%s: %s", prefix, p.Name, sampleString(p.Schema)))
		}
		if len(query) > 0 {
			fmt.Fprintf(&b, "params:query {\n%s\n}\n\n", strings.Join(query, "\n"))
		}
		if body != "" {
			b.WriteString("headers {\n  Content-Type: application/json\n}\n\n")
		}
		if auth == "bearer" {
			b.WriteString("auth:bearer {\n  token: {{token}}\n}\n\n")
		}
		if body != "" {
			fmt.Fprintf(&b, "body:json {\n%s\n}\n\n", indent(body, "  "))
		}
		docs := strings.TrimSpace(x.o.Description)
		if sessionOnly(x.o) {
			docs += "\n\nThis call needs a browser session, not a token: sign in to the web app instead of using the token variable."
		}
		if docs != "" {
			fmt.Fprintf(&b, "docs {\n%s\n}\n", indent(strings.TrimSpace(docs), "  "))
		}
		files[fmt.Sprintf("%s/%s.bru", tag, x.o.OperationID)] = strings.TrimRight(b.String(), "\n") + "\n"
	}

	names := make([]string, 0, len(vars))
	for v := range vars {
		names = append(names, v)
	}
	sort.Strings(names)
	var env strings.Builder
	env.WriteString("vars {\n")
	for _, v := range names {
		if d := envDefault(v); d != "" {
			fmt.Fprintf(&env, "  %s: %s\n", v, d)
		} else {
			fmt.Fprintf(&env, "  %s:\n", v)
		}
	}
	env.WriteString("}\n\nvars:secret [\n  token\n]\n")
	files["environments/local.bru"] = env.String()
	return files, nil
}

func envDefault(name string) string {
	switch name {
	case "baseUrl":
		return "http://localhost:8090"
	case "ws":
		return "acme"
	case "ref":
		return "ALUR"
	case "seq":
		return "1"
	case "key":
		return "ALUR-1"
	case "provider":
		return "google"
	case "n":
		return "1"
	}
	return "" // an id of something that exists only on the person's own server
}

// sessionOnly says whether an operation is answered only to a cookie session; the contract says so in its description.
func sessionOnly(o *openapi3.Operation) bool {
	d := strings.ToLower(o.Description)
	return strings.Contains(d, "cookie session only") || strings.Contains(d, "a cookie session only")
}

func pathParams(path string) []string {
	var out []string
	for _, seg := range strings.Split(path, "/") {
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			out = append(out, seg[1:len(seg)-1])
		}
	}
	return out
}

func firstNonEmpty(a ...string) string {
	for _, s := range a {
		if s != "" {
			return s
		}
	}
	return ""
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func indent(s, pad string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = pad + l
		}
	}
	return strings.Join(lines, "\n")
}
