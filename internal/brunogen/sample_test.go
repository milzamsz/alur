package brunogen

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// A sample that the contract itself would reject is worse than none: every request body and query value the
// collection offers must pass the schema it was made from.
func TestEverySampleIsValidAgainstItsSchema(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	bodies, params := 0, 0
	for path, item := range doc.Paths.Map() {
		for method, o := range item.Operations() {
			if o.RequestBody != nil && o.RequestBody.Value != nil {
				if mt := o.RequestBody.Value.Content.Get("application/json"); mt != nil && mt.Schema != nil {
					bodies++
					if err := mt.Schema.Value.VisitJSON(sample(mt.Schema, 0), openapi3.MultiErrors()); err != nil {
						t.Errorf("%s %s: the sample body is not valid: %v", method, path, err)
					}
				}
			}
			for _, ref := range append(append(openapi3.Parameters{}, item.Parameters...), o.Parameters...) {
				if ref.Value == nil || ref.Value.Schema == nil {
					continue
				}
				params++
				if err := ref.Value.Schema.Value.VisitJSON(sample(ref.Value.Schema, 0)); err != nil {
					t.Errorf("%s %s: the sample for %s is not valid: %v", method, path, ref.Value.Name, err)
				}
			}
		}
	}
	if bodies < 30 || params < 60 {
		t.Errorf("expected many samples to check, found %d bodies and %d parameters", bodies, params)
	}
}
