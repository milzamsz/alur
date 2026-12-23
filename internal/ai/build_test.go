package ai

import (
	"strings"
	"testing"
)

func TestAPlanIsReadFromWhatTheModelSaid(t *testing.T) {
	p := parsePlan("Sure! ```json\n" + `{"summary":"Make two things","actions":[` +
		`{"type":"create_work_item","project":"alur","title":" Fix login ","description":"d","content":"must go"},` +
		`{"type":"create_page","title":"Notes","content":"# Notes","project":"must go"},` +
		`{"type":"create_sticky","body":"Remember","title":"must go"}]}` + "\n```")
	if p.Summary != "Make two things" || len(p.Actions) != 3 {
		t.Fatalf("plan: %+v", p)
	}
	w := p.Actions[0]
	if w.Project != "ALUR" || w.Title != "Fix login" || w.Content != "" {
		t.Errorf("a work item keeps only its own fields, trimmed, with the project in capitals: %+v", w)
	}
	if pg := p.Actions[1]; pg.Project != "" || pg.Content != "# Notes" {
		t.Errorf("a page: %+v", pg)
	}
	if st := p.Actions[2]; st.Title != "" || st.Body != "Remember" {
		t.Errorf("a sticky: %+v", st)
	}
}

func TestWhatTheModelGotWrongIsDroppedNotRepaired(t *testing.T) {
	var many []string
	for i := 0; i < 8; i++ {
		many = append(many, `{"type":"create_sticky","body":"note"}`)
	}
	big := `{"type":"create_page","title":"` + strings.Repeat("t", 201) + `"}`
	bad := `{"summary":"x","actions":[` +
		`{"type":"delete_everything","title":"x"},` + // an unknown kind
		`{"type":"create_work_item","project":"not a key!","title":"x"},` + // a bad project
		`{"type":"create_work_item","project":"ALUR"},` + // no title
		`{"type":"create_sticky","body":""},` + big + `]}`
	if p := parsePlan(bad); len(p.Actions) != 0 {
		t.Errorf("kept %+v", p.Actions)
	}
	if p := parsePlan(`{"summary":"s","actions":[` + strings.Join(many, ",") + `]}`); len(p.Actions) != maxActions {
		t.Errorf("at most %d actions, got %d", maxActions, len(p.Actions))
	}
	// Words with no plan in them are a summary and no actions, never an error.
	if p := parsePlan("I could not do that."); p.Summary != "I could not do that." || p.Actions == nil || len(p.Actions) != 0 {
		t.Errorf("no plan: %+v", p)
	}
	if p := parsePlan(`{"summary": broken`); len(p.Actions) != 0 {
		t.Errorf("broken JSON: %+v", p)
	}
}
