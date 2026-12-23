package httpx

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestFieldMessagesGetStableCodes(t *testing.T) {
	got := FieldDetails(map[string]string{
		"slug": "taken", "name": "required", "title": "required, at most 200 characters", "note": "at most 80 characters",
		"body": "at most 1 MiB", "cursor": "not a valid cursor; use the next_cursor of the previous page", "empty": "",
	})
	want := map[string]FieldDetail{
		"slug": {Code: "taken"}, "name": {Code: "required"}, "title": {Code: "required_max", Limit: 200}, "note": {Code: "too_long", Limit: 80},
		"body": {Code: "too_large"}, "cursor": {Code: "invalid"}, "empty": {Code: "invalid"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestTheErrorBodyCarriesTheCodes(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, Validation("bad", map[string]string{"slug": "taken"}))
	var b struct {
		Error struct {
			Fields  map[string]string      `json:"fields"`
			Details map[string]FieldDetail `json:"field_details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	if b.Error.Fields["slug"] != "taken" || b.Error.Details["slug"].Code != "taken" {
		t.Fatalf("body: %s", rec.Body)
	}
	rec = httptest.NewRecorder()
	WriteError(rec, NotFound())
	if !json.Valid(rec.Body.Bytes()) || !contains(rec.Body.String(), `"field_details":{}`) {
		t.Fatalf("an error without fields has no details: %s", rec.Body)
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
