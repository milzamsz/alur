package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"
	"unicode/utf8"

	"alur.work/v2/internal/platform/httpx"
)

// The catalog's schemas are checked here, before a handler runs, so a handler can rely on what it reads: an
// argument of the wrong type, a value outside an enum or a range, or an unknown name is refused with the
// field that was wrong, never coerced to a zero value and carried on with.
//
// Only the keywords the catalog uses are implemented (type, enum, properties, required,
// additionalProperties, items, minimum, maximum, minLength, maxLength, minItems, maxItems). A schema that
// uses another keyword fails to compile at start-up, so a keyword is never silently ignored.

type schemaNode struct {
	types              []string
	enum               []any
	properties         map[string]*schemaNode
	required           []string
	noExtra            bool
	additional         *schemaNode // additionalProperties given as a schema
	items              *schemaNode
	min, max           *float64
	minLen, maxLen     *int
	minItems, maxItems *int
}

var knownKeywords = map[string]bool{
	"type": true, "enum": true, "properties": true, "required": true, "additionalProperties": true, "items": true,
	"minimum": true, "maximum": true, "minLength": true, "maxLength": true, "minItems": true, "maxItems": true,
	"format": true, "description": true, "title": true, "default": true, "examples": true,
}

// compileSchema reads a JSON schema into a node.
func compileSchema(raw json.RawMessage) (*schemaNode, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("a schema must be an object: %w", err)
	}
	n := &schemaNode{}
	for k := range m {
		if !knownKeywords[k] {
			return nil, fmt.Errorf("schema keyword %q is not supported", k)
		}
	}
	if v, ok := m["type"]; ok {
		var one string
		if json.Unmarshal(v, &one) == nil {
			n.types = []string{one}
		} else if err := json.Unmarshal(v, &n.types); err != nil {
			return nil, fmt.Errorf("type: %w", err)
		}
	}
	if v, ok := m["enum"]; ok {
		if err := json.Unmarshal(v, &n.enum); err != nil {
			return nil, fmt.Errorf("enum: %w", err)
		}
	}
	if v, ok := m["required"]; ok {
		if err := json.Unmarshal(v, &n.required); err != nil {
			return nil, fmt.Errorf("required: %w", err)
		}
	}
	if v, ok := m["additionalProperties"]; ok {
		var b bool
		if json.Unmarshal(v, &b) == nil {
			n.noExtra = !b
		} else {
			c, err := compileSchema(v)
			if err != nil {
				return nil, fmt.Errorf("additionalProperties: %w", err)
			}
			n.additional = c
		}
	}
	if v, ok := m["properties"]; ok {
		var props map[string]json.RawMessage
		if err := json.Unmarshal(v, &props); err != nil {
			return nil, fmt.Errorf("properties: %w", err)
		}
		n.properties = make(map[string]*schemaNode, len(props))
		for k, p := range props {
			c, err := compileSchema(p)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", k, err)
			}
			n.properties[k] = c
		}
	}
	if v, ok := m["items"]; ok {
		c, err := compileSchema(v)
		if err != nil {
			return nil, fmt.Errorf("items: %w", err)
		}
		n.items = c
	}
	num := func(k string) (*float64, error) {
		v, ok := m[k]
		if !ok {
			return nil, nil
		}
		var f float64
		if err := json.Unmarshal(v, &f); err != nil {
			return nil, fmt.Errorf("%s: %w", k, err)
		}
		return &f, nil
	}
	var err error
	if n.min, err = num("minimum"); err != nil {
		return nil, err
	}
	if n.max, err = num("maximum"); err != nil {
		return nil, err
	}
	count := func(k string) (*int, error) {
		f, err := num(k)
		if f == nil || err != nil {
			return nil, err
		}
		i := int(*f)
		return &i, nil
	}
	if n.minLen, err = count("minLength"); err != nil {
		return nil, err
	}
	if n.maxLen, err = count("maxLength"); err != nil {
		return nil, err
	}
	if n.minItems, err = count("minItems"); err != nil {
		return nil, err
	}
	if n.maxItems, err = count("maxItems"); err != nil {
		return nil, err
	}
	return n, nil
}

// check validates the arguments of a call and returns the problems by field name, empty when there are none.
// A null optional argument counts as absent, as the handlers have always read it; an empty string counts as
// absent for an enum, where it has always meant "not given".
func (n *schemaNode) check(args map[string]json.RawMessage) map[string]string {
	fields := map[string]string{}
	required := map[string]bool{}
	for _, k := range n.required {
		required[k] = true
	}
	names := make([]string, 0, len(args))
	for k := range args {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		p, ok := n.properties[k]
		if !ok {
			if n.noExtra {
				fields[k] = "unknown argument"
			}
			continue
		}
		v := args[k]
		if isNull(v) {
			continue // reported below if it is required
		}
		p.validate(k, v, required[k], fields)
	}
	for _, k := range n.required {
		if v, ok := args[k]; !ok || isNull(v) || string(v) == `""` {
			fields[k] = "required"
		}
	}
	return fields
}

func isNull(v json.RawMessage) bool { return string(bytes.TrimSpace(v)) == "null" }

func decode(v json.RawMessage) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(v))
	dec.UseNumber()
	var x any
	err := dec.Decode(&x)
	return x, err
}

func typeName(t string) string {
	switch t {
	case "string":
		return "a string"
	case "integer":
		return "a whole number"
	case "number":
		return "a number"
	case "boolean":
		return "true or false"
	case "array":
		return "a list"
	case "object":
		return "an object"
	}
	return t
}

func matches(t string, x any) bool {
	switch t {
	case "null":
		return x == nil
	case "string":
		_, ok := x.(string)
		return ok
	case "boolean":
		_, ok := x.(bool)
		return ok
	case "array":
		_, ok := x.([]any)
		return ok
	case "object":
		_, ok := x.(map[string]any)
		return ok
	case "number", "integer":
		num, ok := x.(json.Number)
		if !ok {
			return false
		}
		f, err := num.Float64()
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return false
		}
		return t == "number" || f == math.Trunc(f)
	}
	return false
}

func (n *schemaNode) validate(path string, raw json.RawMessage, required bool, fields map[string]string) {
	x, err := decode(raw)
	if err != nil {
		fields[path] = "is not valid JSON"
		return
	}
	n.validateValue(path, x, required, fields, true)
}

// validateValue checks one value. With lenient, a null in an object stands for "not given", as the handlers
// read arguments; without it, null is a value like any other and must be allowed by the type.
func (n *schemaNode) validateValue(path string, x any, required bool, fields map[string]string, lenient bool) {
	if len(n.types) > 0 {
		ok := false
		for _, t := range n.types {
			if matches(t, x) {
				ok = true
				break
			}
		}
		if !ok {
			var want []string
			for _, t := range n.types {
				if t != "null" {
					want = append(want, typeName(t))
				}
			}
			fields[path] = "must be " + strings.Join(want, " or ")
			return
		}
	}
	if len(n.enum) > 0 {
		if s, isStr := x.(string); !(isStr && s == "" && !required) { // "" is how a client says "not given"
			found := false
			for _, e := range n.enum {
				if reflect.DeepEqual(e, x) {
					found = true
					break
				}
			}
			if !found {
				opts := make([]string, len(n.enum))
				for i, e := range n.enum {
					opts[i] = fmt.Sprint(e)
				}
				fields[path] = "must be one of " + strings.Join(opts, ", ")
				return
			}
		}
	}
	switch v := x.(type) {
	case json.Number:
		f, _ := v.Float64()
		if n.min != nil && f < *n.min {
			fields[path] = fmt.Sprintf("must be at least %v", *n.min)
		}
		if n.max != nil && f > *n.max {
			fields[path] = fmt.Sprintf("must be at most %v", *n.max)
		}
	case string:
		l := utf8.RuneCountInString(v)
		if n.minLen != nil && l < *n.minLen && (required || v != "") {
			fields[path] = fmt.Sprintf("must be at least %d characters", *n.minLen)
		}
		if n.maxLen != nil && l > *n.maxLen {
			fields[path] = fmt.Sprintf("must be at most %d characters", *n.maxLen)
		}
	case []any:
		if n.minItems != nil && len(v) < *n.minItems {
			fields[path] = fmt.Sprintf("needs at least %d entries", *n.minItems)
		}
		if n.maxItems != nil && len(v) > *n.maxItems {
			fields[path] = fmt.Sprintf("takes at most %d entries", *n.maxItems)
		}
		for i, e := range v {
			if n.items != nil {
				n.items.validateValue(fmt.Sprintf("%s[%d]", path, i), e, true, fields, lenient)
			}
		}
	case map[string]any:
		if n.properties == nil && !n.noExtra && n.additional == nil && len(n.required) == 0 {
			return
		}
		req := map[string]bool{}
		for _, k := range n.required {
			req[k] = true
			if e, ok := v[k]; !ok || (lenient && e == nil) {
				fields[path+"."+k] = "required"
			}
		}
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			p, ok := n.properties[k]
			switch {
			case !ok && n.noExtra:
				fields[path+"."+k] = "unknown argument"
			case !ok && n.additional != nil:
				n.additional.validateValue(path+"."+k, v[k], false, fields, lenient)
			case ok && v[k] == nil && lenient:
				// not given
			case ok:
				p.validateValue(path+"."+k, v[k], req[k], fields, lenient)
			}
		}
	}
}

// checkArgs applies a tool's input schema to a call.
func checkArgs(t Tool, args map[string]json.RawMessage) error {
	n, err := compileSchema(t.InputSchema)
	if err != nil {
		return err
	}
	return checkCompiled(n, args)
}

func checkCompiled(n *schemaNode, args map[string]json.RawMessage) error {
	if fields := n.check(args); len(fields) > 0 {
		return httpx.Validation("invalid arguments", fields)
	}
	return nil
}
