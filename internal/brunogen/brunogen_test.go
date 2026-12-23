package brunogen_test

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"alur.work/v2/internal/brunogen"
)

func load(t *testing.T) (*openapi3.T, map[string]string) {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	files, err := brunogen.Generate(doc)
	if err != nil {
		t.Fatal(err)
	}
	return doc, files
}

// The committed collection is what the contract produces. When it is not, the contract changed and the
// collection was not regenerated: run `make bruno`.
func TestTheCommittedCollectionMatchesTheContract(t *testing.T) {
	_, want := load(t)
	got := map[string]string{}
	err := filepath.WalkDir("../../api/bruno", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("../../api/bruno", path)
		got[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var problems []string
	for name, content := range want {
		switch have, ok := got[name]; {
		case !ok:
			problems = append(problems, "missing: "+name)
		case have != content:
			problems = append(problems, "out of date: "+name)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			problems = append(problems, "no longer in the contract: "+name)
		}
	}
	sort.Strings(problems)
	if len(problems) > 0 {
		t.Fatalf("the Bruno collection is out of sync with api/openapi.yaml (run `make bruno`):\n  %s", strings.Join(problems, "\n  "))
	}
}

func TestEveryOperationHasExactlyOneRequest(t *testing.T) {
	doc, files := load(t)
	ops := 0
	for _, item := range doc.Paths.Map() {
		for _, o := range item.Operations() {
			ops++
			found := 0
			for name := range files {
				if strings.HasSuffix(name, "/"+o.OperationID+".bru") {
					found++
				}
			}
			if found != 1 {
				t.Errorf("%s has %d request files", o.OperationID, found)
			}
		}
	}
	requests := 0
	for name := range files {
		if strings.HasSuffix(name, ".bru") && !strings.HasPrefix(name, "environments/") {
			requests++
		}
	}
	if requests != ops || ops < 80 {
		t.Errorf("%d requests for %d operations", requests, ops)
	}
}

func TestNothingSecretIsWritten(t *testing.T) {
	_, files := load(t)
	env := files["environments/local.bru"]
	if !strings.Contains(env, "vars:secret [\n  token\n]") || regexp.MustCompile(`(?m)^\s*token:`).MatchString(env) {
		t.Errorf("the token must be an empty secret variable of the environment:\n%s", env)
	}
	for name, content := range files {
		for _, bad := range []string{"alur_", "mcp_at_", "BEGIN PRIVATE", "postgres://"} {
			if strings.Contains(content, bad) {
				t.Errorf("%s contains %q", name, bad)
			}
		}
		// the only credential in a request is the variable
		for _, m := range regexp.MustCompile(`(?m)^\s*token:\s*(.*)$`).FindAllStringSubmatch(content, -1) {
			if name != "environments/local.bru" && strings.TrimSpace(m[1]) != "{{token}}" {
				t.Errorf("%s has a literal token: %q", name, m[1])
			}
		}
	}
}

func TestPathVariablesAreDefinedInTheEnvironment(t *testing.T) {
	_, files := load(t)
	env := files["environments/local.bru"]
	for name, content := range files {
		if !strings.HasSuffix(name, ".bru") || strings.HasPrefix(name, "environments/") {
			continue
		}
		for _, m := range regexp.MustCompile(`\{\{(\w+)\}\}`).FindAllStringSubmatch(content, -1) {
			v := m[1]
			if v == "token" {
				continue
			}
			if !regexp.MustCompile(`(?m)^  ` + v + `:`).MatchString(env) {
				t.Errorf("%s uses {{%s}}, which the environment does not define", name, v)
			}
		}
		if regexp.MustCompile(`(?m)^\s*url: [^\n]*(^|[^{])\{\w+\}($|[^}])`).MatchString(content) {
			t.Errorf("%s has an unconverted path parameter", name)
		}
	}
}

func TestSessionOnlyCallsSaySoAndPublicOnesNeedNoToken(t *testing.T) {
	_, files := load(t)
	if !strings.Contains(files["approvals/listApprovals.bru"], "needs a browser session") {
		t.Error("an operation that only a cookie session may call must say so")
	}
	if !strings.Contains(files["health/getHealthz.bru"], "auth: none") || strings.Contains(files["health/getHealthz.bru"], "auth:bearer") {
		t.Errorf("a public operation sends no token:\n%s", files["health/getHealthz.bru"])
	}
	if !strings.Contains(files["workspaces/listWorkspaces.bru"], "auth: bearer") {
		t.Error("a protected operation uses the token variable")
	}
}
