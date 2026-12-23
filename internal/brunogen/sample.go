package brunogen

import (
	"encoding/json"
	"fmt"
	"sort"

	"github.com/getkin/kin-openapi/openapi3"
)

// jsonBody is a minimal valid request body for an operation: the required fields only, each with a placeholder
// of the right type, format and range. A person edits the values; the shape is the contract's.
func jsonBody(o *openapi3.Operation) string {
	if o.RequestBody == nil || o.RequestBody.Value == nil {
		return ""
	}
	mt := o.RequestBody.Value.Content.Get("application/json")
	if mt == nil || mt.Schema == nil {
		return ""
	}
	b, err := json.MarshalIndent(sample(mt.Schema, 0), "", "  ")
	if err != nil {
		return ""
	}
	return string(b)
}

// sampleString is a placeholder for a query parameter.
func sampleString(ref *openapi3.SchemaRef) string {
	return fmt.Sprint(sample(ref, 0))
}

func sample(ref *openapi3.SchemaRef, depth int) any {
	if ref == nil || ref.Value == nil || depth > 6 {
		return nil
	}
	s := ref.Value
	switch {
	case s.Example != nil:
		return s.Example
	case len(s.Enum) > 0:
		return s.Enum[0]
	case s.Default != nil:
		return s.Default
	}
	switch kind(s) {
	case "object":
		out := map[string]any{}
		names := append([]string{}, s.Required...)
		sort.Strings(names)
		for _, name := range names {
			if p := s.Properties[name]; p != nil {
				out[name] = sample(p, depth+1)
			}
		}
		return out
	case "array":
		if s.Items == nil {
			return []any{}
		}
		return []any{sample(s.Items, depth+1)}
	case "integer":
		if s.Min != nil {
			return int(*s.Min)
		}
		return 1
	case "number":
		return 1.0
	case "boolean":
		return false
	case "string":
		switch s.Format {
		case "uuid":
			return "00000000-0000-0000-0000-000000000000"
		case "email":
			return "person@example.com"
		case "date":
			return "2026-01-01"
		case "date-time":
			return "2026-01-01T00:00:00Z"
		}
		return "example"
	}
	return nil
}

// kind is the schema's type, ignoring "null" (a nullable field is sampled as its real type).
func kind(s *openapi3.Schema) string {
	if s.Type == nil {
		if len(s.Properties) > 0 {
			return "object"
		}
		return ""
	}
	for _, t := range s.Type.Slice() {
		if t != "null" {
			return t
		}
	}
	return ""
}
