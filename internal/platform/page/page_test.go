package page

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestACursorRoundTripsAndKnowsItsKind(t *testing.T) {
	c := Encode("work_items", "42")
	got, err := Decode(c, "work_items", 1)
	if err != nil || len(got) != 1 || got[0] != "42" {
		t.Fatalf("round trip: %v %v", got, err)
	}
	two, err := Decode(Encode("audit", "2026-11-28T10:00:00.123456Z", "3f2c"), "audit", 2)
	if err != nil || two[0] != "2026-11-28T10:00:00.123456Z" || two[1] != "3f2c" {
		t.Fatalf("two parts: %v %v", two, err)
	}
	// a cursor belongs to one list
	if _, err := Decode(c, "audit", 1); err == nil {
		t.Error("a cursor from another list must be refused")
	}
	// and to one shape
	if _, err := Decode(c, "work_items", 2); err == nil {
		t.Error("a cursor with the wrong number of parts must be refused")
	}
}

func TestAnythingElseIsNotACursor(t *testing.T) {
	for name, bad := range map[string]string{
		"empty":         "",
		"not base64":    "%%%",
		"plain text":    "42",
		"another form":  base64.RawURLEncoding.EncodeToString([]byte("hello")),
		"old version":   base64.RawURLEncoding.EncodeToString([]byte("v0\x1fwork_items\x1f42")),
		"empty key":     Encode("work_items", ""),
		"truncated":     Encode("work_items", "42")[:6],
		"extra padding": Encode("work_items", "42") + "==",
	} {
		if _, err := Decode(bad, "work_items", 1); err == nil {
			t.Errorf("%s: %q must be refused", name, bad)
		}
	}
}

func TestWindowTellsWhetherThereIsMore(t *testing.T) {
	rows := []int{9, 8, 7, 6}
	shown, more := Window(rows, 3)
	if len(shown) != 3 || shown[2] != 7 || !more {
		t.Errorf("four rows for a page of three: %v %v", shown, more)
	}
	shown, more = Window(rows[:3], 3)
	if len(shown) != 3 || more {
		t.Errorf("exactly a page is not more: %v %v", shown, more)
	}
	shown, more = Window([]int{}, 3)
	if len(shown) != 0 || more {
		t.Errorf("nothing: %v %v", shown, more)
	}
}

func TestTimeCursorsKeepEveryMicrosecond(t *testing.T) {
	at := time.Date(2026, 11, 28, 10, 11, 12, 123456000, time.FixedZone("x", 7*3600))
	id := uuid.New()
	c := EncodeTimeID("audit", at, id)
	gotAt, gotID, err := DecodeTimeID(c, "audit")
	if err != nil || !gotAt.Equal(at) || gotID != id {
		t.Fatalf("round trip: %v %v %v", gotAt, gotID, err)
	}
	if _, _, err := DecodeTimeID(Encode("audit", "yesterday", id.String()), "audit"); err == nil {
		t.Error("a bad time must be refused")
	}
	if _, _, err := DecodeTimeID(Encode("audit", at.Format(time.RFC3339Nano), "not-a-uuid"), "audit"); err == nil {
		t.Error("a bad id must be refused")
	}
	if _, _, err := DecodeTimeID(c, "notifications"); err == nil {
		t.Error("another list's cursor must be refused")
	}
}

func TestLimit(t *testing.T) {
	for raw, want := range map[string]int{"": 30, "x": 30, "0": 30, "-4": 30, "5": 5, "100": 100, "101": 100, "99999": 100} {
		if got := Limit(raw, 30, 100); got != want {
			t.Errorf("Limit(%q) = %d, want %d", raw, got, want)
		}
	}
}
