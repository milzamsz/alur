package mcp

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
)

func call(t *testing.T, schema string, args string) map[string]string {
	t.Helper()
	n, err := compileSchema(json.RawMessage(schema))
	if err != nil {
		t.Fatal(err)
	}
	var a map[string]json.RawMessage
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		t.Fatal(err)
	}
	return n.check(a)
}

const sch = `{"type":"object","additionalProperties":false,"required":["name"],"properties":{
 "name":{"type":"string"},
 "n":{"type":"integer","minimum":1,"maximum":200},
 "x":{"type":"number"},
 "flag":{"type":"boolean"},
 "p":{"type":"string","enum":["a","b"]},
 "tags":{"type":["null","array"],"items":{"type":"string","enum":["u","v"]},"maxItems":2},
 "obj":{"type":"object","required":["k"],"additionalProperties":false,"properties":{"k":{"type":"integer"}}},
 "short":{"type":"string","maxLength":3}
}}`

func TestValidatorRefusesWhatTheSchemaRefuses(t *testing.T) {
	for _, c := range []struct {
		name, args, field, msg string
	}{
		{"missing required", `{}`, "name", "required"},
		{"empty required", `{"name":""}`, "name", "required"},
		{"null required", `{"name":null}`, "name", "required"},
		{"unknown", `{"name":"a","zzz":1}`, "zzz", "unknown argument"},
		{"string for integer", `{"name":"a","n":"5"}`, "n", "must be a whole number"},
		{"fraction for integer", `{"name":"a","n":2.5}`, "n", "must be a whole number"},
		{"below the minimum", `{"name":"a","n":0}`, "n", "must be at least 1"},
		{"above the maximum", `{"name":"a","n":201}`, "n", "must be at most 200"},
		{"string for number", `{"name":"a","x":"1"}`, "x", "must be a number"},
		{"string for boolean", `{"name":"a","flag":"true"}`, "flag", "must be true or false"},
		{"number for string", `{"name":5}`, "name", "must be a string"},
		{"value outside the enum", `{"name":"a","p":"c"}`, "p", "must be one of a, b"},
		{"number for an enum", `{"name":"a","p":1}`, "p", "must be a string"},
		{"string for a list", `{"name":"a","tags":"u"}`, "tags", "must be a list"},
		{"list item outside the enum", `{"name":"a","tags":["u","w"]}`, "tags[1]", "must be one of u, v"},
		{"too many items", `{"name":"a","tags":["u","v","u"]}`, "tags", "takes at most 2 entries"},
		{"object for a string", `{"name":{}}`, "name", "must be a string"},
		{"missing key in an object", `{"name":"a","obj":{}}`, "obj.k", "required"},
		{"unknown key in an object", `{"name":"a","obj":{"k":1,"q":2}}`, "obj.q", "unknown argument"},
		{"wrong type in an object", `{"name":"a","obj":{"k":"1"}}`, "obj.k", "must be a whole number"},
		{"too long", `{"name":"a","short":"abcd"}`, "short", "must be at most 3 characters"},
	} {
		got := call(t, sch, c.args)
		if got[c.field] != c.msg {
			t.Errorf("%s: %v, want %s: %s", c.name, got, c.field, c.msg)
		}
	}
}

func TestValidatorAcceptsWhatTheHandlersHaveAlwaysRead(t *testing.T) {
	for name, args := range map[string]string{
		"only the required": `{"name":"a"}`,
		"null optionals":    `{"name":"a","n":null,"p":null,"tags":null,"obj":null,"flag":null}`,
		"empty enum":        `{"name":"a","p":""}`,
		"integral float":    `{"name":"a","n":5.0}`,
		"bounds":            `{"name":"a","n":1}`,
		"upper bound":       `{"name":"a","n":200}`,
		"a list":            `{"name":"a","tags":["u","v"]}`,
		"an object":         `{"name":"a","obj":{"k":3}}`,
		"unicode length":    `{"name":"a","short":"日本語"}`,
	} {
		if got := call(t, sch, args); len(got) > 0 {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestSchemasWithAnUnknownKeywordDoNotCompile(t *testing.T) {
	for _, s := range []string{`{"type":"object","oneOf":[]}`, `{"type":"object","properties":{"a":{"pattern":"x"}}}`} {
		if _, err := compileSchema(json.RawMessage(s)); err == nil {
			t.Errorf("%s compiled", s)
		}
	}
}

func catalog(t *testing.T) map[string]Tool {
	t.Helper()
	c, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Every schema in the catalog is understood by the validator, so none of them has a rule that is skipped.
func TestEveryCatalogSchemaCompilesAndIsAnObject(t *testing.T) {
	for name, tl := range catalog(t) {
		n, err := compileSchema(tl.InputSchema)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if len(n.types) != 1 || n.types[0] != "object" || !n.noExtra {
			t.Errorf("%s: the input schema must be a closed object", name)
		}
		if _, ok := n.properties["workspace"]; !ok && name != "whoami" && name != "list_workspaces" {
			t.Errorf("%s: no workspace argument", name)
		}
	}
	if _, err := New(nil); err != nil {
		t.Fatal(err)
	}
}

// The deferred table and the catalog say the same: an argument is marked "Not available yet" exactly when the
// server refuses it. Batch tools carry the arguments of their single-item tool inside each item.
func TestDeferredArgumentsAreMarkedInTheCatalog(t *testing.T) {
	cat := catalog(t)
	marked := map[string][]string{}
	var walk func(tool string, schema map[string]any)
	walk = func(tool string, schema map[string]any) {
		props, _ := schema["properties"].(map[string]any)
		for name, p := range props {
			p := p.(map[string]any)
			if strings.HasPrefix(fmt.Sprint(p["description"]), "Not available yet") {
				marked[tool] = append(marked[tool], name)
			}
			if it, ok := p["items"].(map[string]any); ok && it["type"] == "object" {
				walk(batchOf[tool], it)
			}
		}
	}
	for name, tl := range cat {
		var s map[string]any
		_ = json.Unmarshal(tl.InputSchema, &s)
		walk(name, s)
	}
	for tool, params := range deferredParams {
		tl, ok := cat[tool]
		if !ok {
			t.Errorf("deferred params of %s, which is not in the catalog", tool)
			continue
		}
		var s struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		_ = json.Unmarshal(tl.InputSchema, &s)
		for _, p := range params {
			if _, ok := s.Properties[p]; !ok {
				t.Errorf("%s: deferred argument %s is not in the schema", tool, p)
			}
		}
		got := append([]string(nil), marked[tool]...)
		sort.Strings(got)
		if fmt.Sprint(got) != fmt.Sprint(deferred(tool)) {
			t.Errorf("%s: catalog marks %v not available yet, the server refuses %v", tool, got, deferred(tool))
		}
	}
	for tool, got := range marked {
		if _, ok := deferredParams[tool]; !ok && batchOf[tool] == "" {
			t.Errorf("%s marks %v not available yet but the server accepts them", tool, got)
		}
	}
	// The batch tools mark the same arguments as the tool each item goes to.
	for batch, single := range map[string]string{"create_work_items": "create_work_item", "update_work_items": "update_work_item"} {
		got := append([]string(nil), marked[batch]...)
		sort.Strings(got)
		if fmt.Sprint(got) != fmt.Sprint(deferred(single)) {
			t.Errorf("%s marks %v, %s refuses %v", batch, got, single, deferred(single))
		}
	}
}

// batchOf maps a batch tool to the tool its items go through; the walk above passes the single tool's name down
// so that nested marks are counted under the batch tool.
var batchOf = map[string]string{"create_work_items": "create_work_items", "update_work_items": "update_work_items"}

// Every tool has its annotations decided: a read tool is read-only, a write tool has an entry that says
// whether it destroys or reaches outside, and nothing in the table is for a tool that does not exist.
func TestEveryToolHasItsAnnotationsDecided(t *testing.T) {
	for name, tl := range catalog(t) {
		a, ok := annotationsFor(tl)
		if !ok {
			t.Errorf("%s (%s) has no annotations decided; add it to writeEffects", name, tl.Access)
			continue
		}
		if a.ReadOnlyHint != (tl.Access == "read") {
			t.Errorf("%s: readOnlyHint %v for access %s", name, a.ReadOnlyHint, tl.Access)
		}
		if a.DestructiveHint == nil || a.OpenWorldHint == nil {
			t.Errorf("%s leaves a hint unset", name)
		}
		if tl.Access == "read" && (*a.DestructiveHint || *a.OpenWorldHint) {
			t.Errorf("%s reads, so it destroys nothing and reaches nothing", name)
		}
		if tl.Access == "read" {
			if _, listed := writeEffects[name]; listed {
				t.Errorf("%s is a read tool with a write effect", name)
			}
		}
	}
	for name := range writeEffects {
		if tl, ok := catalog(t)[name]; !ok || tl.Access != "write" {
			t.Errorf("writeEffects has %s, which is not a write tool of the catalog", name)
		}
	}
	// A deleting tool is destructive: the names say it, so the table must agree.
	for name, e := range writeEffects {
		if (strings.HasPrefix(name, "delete_") || strings.HasPrefix(name, "remove_") || strings.HasPrefix(name, "archive_")) && !e.destructive {
			t.Errorf("%s is not marked destructive", name)
		}
		if strings.HasPrefix(name, "create_") && (e.destructive || e.idempotent) {
			t.Errorf("%s creates; it is neither destructive nor idempotent", name)
		}
	}
}

func TestOutputSchemasBelongToCatalogToolsAndAreObjects(t *testing.T) {
	cat := catalog(t)
	for name, s := range outputSchemas {
		if _, ok := cat[name]; !ok {
			t.Errorf("output schema for %s, which is not in the catalog", name)
		}
		if s["type"] != "object" {
			t.Errorf("%s: the output schema must describe an object", name)
		}
		if compiledOutputs[name] == nil {
			t.Errorf("%s: not compiled", name)
		}
	}
}

func TestOutputCheckSeesAWrongResult(t *testing.T) {
	var seen []string
	old := OnOutputMismatch
	OnOutputMismatch = func(tool string, p map[string]string) { seen = append(seen, tool) }
	defer func() { OnOutputMismatch = old }()
	checkOutput("list_work_items", []byte(`{"items":[{"id":"x"}],"total":"many","limit":1,"offset":0,"has_more":false}`))
	checkOutput("whoami", []byte(`{"user":{"id":"u","email":"e"},"workspace":"w","access":"admin","server":{"name":"a","version":"v","contract_version":"1"}}`))
	checkOutput("list_work_items", []byte(`{"items":[],"total":0,"limit":50,"offset":0,"has_more":false,"next_offset":null}`))
	checkOutput("create_cycle", []byte(`anything`)) // a tool with no schema is not checked
	if fmt.Sprint(seen) != "[list_work_items whoami]" {
		t.Errorf("mismatches seen: %v", seen)
	}
}

func TestBuildReportsTheVersions(t *testing.T) {
	b := Build()
	if b.Name != "alur" || b.Version == "" || b.ContractVersion != ContractVersion() || ContractVersion() == "" {
		t.Errorf("%+v", b)
	}
}

// docs/mcp/CONTRACT-MATRIX.md has a row for every tool, and the row of a tool that refuses arguments names them.
func TestContractMatrixListsEveryTool(t *testing.T) {
	raw, err := os.ReadFile("../../docs/mcp/CONTRACT-MATRIX.md")
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "| `") {
			if end := strings.Index(line[3:], "`"); end > 0 {
				if _, seen := rows[line[3:3+end]]; !seen { // the matrix comes first; later tables repeat tool names
					rows[line[3:3+end]] = line
				}
			}
		}
	}
	for name := range catalog(t) {
		row, ok := rows[name]
		if !ok {
			t.Errorf("the matrix has no row for %s", name)
			continue
		}
		d := deferredParams[name]
		if name == "create_work_items" {
			d = deferredParams["create_work_item"]
		}
		if name == "update_work_items" {
			d = deferredParams["update_work_item"]
		}
		for _, p := range d {
			if !strings.Contains(row, "`"+p+"`") {
				t.Errorf("the matrix row of %s does not name the refused argument %s", name, p)
			}
		}
		if _, has := outputSchemas[name]; has != strings.Contains(row, "| yes |") {
			t.Errorf("the matrix row of %s is wrong about its output schema", name)
		}
	}
}
