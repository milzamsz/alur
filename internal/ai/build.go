package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// Action is one thing the assistant proposes to make. It is only a proposal: nothing is made until the person says so,
// and then it is made by the person, through the same calls they could make by hand, with only the rights they have.
type Action struct {
	Type        string `json:"type"` // create_work_item, create_page or create_sticky
	Project     string `json:"project,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Content     string `json:"content,omitempty"`
	Body        string `json:"body,omitempty"`
}

// Plan is what the assistant proposes: a line about it, and the actions.
type Plan struct {
	Summary string     `json:"summary"`
	Actions []Action   `json:"actions"`
	Thread  *uuid.UUID `json:"thread_id,omitempty"`
	Message *uuid.UUID `json:"message_id,omitempty"` // the message that holds the plan, to say what was made from it
}

const maxActions = 5

var projectKey = regexp.MustCompile(`^[A-Z0-9]{1,10}$`)

// buildRules tells the model to answer with a plan in JSON, and nothing else.
const buildRules = ` You help someone build in a work tracking app. From the material and the request, propose at most 5 actions as one JSON object and nothing else: ` +
	`{"summary": "one or two sentences on what you propose", "actions": [` +
	`{"type": "create_work_item", "project": "ALUR", "title": "...", "description": "..."}, ` +
	`{"type": "create_page", "title": "...", "content": "markdown text"}, ` +
	`{"type": "create_sticky", "body": "..."}]}. ` +
	`Use a project identifier that appears in the material or that the person named. If nothing should be made, reply with an empty actions list and say why in the summary.`

// parsePlan reads a plan out of what the model said. The model's words are untrusted: an action of an unknown kind, or
// with a field out of bounds, is dropped rather than repaired.
func parsePlan(text string) Plan {
	var p Plan
	i, j := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if i < 0 || j <= i || json.Unmarshal([]byte(text[i:j+1]), &p) != nil {
		return Plan{Summary: clip(strings.TrimSpace(text), 400), Actions: []Action{}}
	}
	p.Summary = clip(strings.TrimSpace(p.Summary), 400)
	kept := []Action{}
	for _, a := range p.Actions {
		a.Title, a.Description, a.Content, a.Body, a.Project = strings.TrimSpace(a.Title), strings.TrimSpace(a.Description), strings.TrimSpace(a.Content), strings.TrimSpace(a.Body), strings.ToUpper(strings.TrimSpace(a.Project))
		ok := false
		switch a.Type {
		case "create_work_item":
			ok = projectKey.MatchString(a.Project) && a.Title != "" && len([]rune(a.Title)) <= 200 && len([]rune(a.Description)) <= 20000
			a.Content, a.Body = "", ""
		case "create_page":
			ok = a.Title != "" && len([]rune(a.Title)) <= 200 && len([]rune(a.Content)) <= 100000
			a.Project, a.Description, a.Body = "", "", ""
		case "create_sticky":
			ok = a.Body != "" && len([]rune(a.Body)) <= 2000
			a.Project, a.Title, a.Description, a.Content = "", "", "", ""
		}
		if ok && len(kept) < maxActions {
			kept = append(kept, a)
		}
	}
	p.Actions = kept
	return p
}

// Build proposes what to make for a request, from the work and pages the person can see.
func (s *Service) Build(ctx context.Context, a tenant.Actor, in AskInput) (Plan, error) {
	if err := s.on(ctx, a.WorkspaceID); err != nil {
		return Plan{}, err
	}
	ctx = choosing(ctx, in.Model)
	request := strings.TrimSpace(in.Question)
	if len(request) < 3 || len(request) > 500 {
		return Plan{}, httpx.Validation("invalid request", map[string]string{"question": "3 to 500 characters"})
	}
	if _, err := s.history(ctx, a, in.Thread); err != nil { // a conversation must be the person's own
		return Plan{}, err
	}
	material, _ := s.gather(ctx, a, request, in.Page)
	more, err := s.extra(ctx, a, in.Agent)
	if err != nil {
		return Plan{}, err
	}
	text, err := s.ask(ctx, a, "build", rules+more+buildRules, "<material>\n"+material+"</material>\n\n<request>"+request+"</request>")
	if err != nil {
		return Plan{}, err
	}
	p := parsePlan(text)
	summary := p.Summary
	if summary == "" {
		summary = "-"
	}
	thread, msg, err := s.keep(ctx, a, in.Thread, request, summary, []Source{}, nil, p.Actions...)
	if err != nil {
		return Plan{}, err
	}
	p.Thread, p.Message = &thread, &msg
	return p, nil
}

func (s *Service) buildRoutes(r chi.Router, actor func(*http.Request) tenant.Actor) {
	r.Post("/ai/build", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Question string     `json:"question"`
			Thread   *uuid.UUID `json:"thread_id"`
			Page     *uuid.UUID `json:"page_id"`
			Model    *uuid.UUID `json:"model_id"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		p, err := s.Build(r.Context(), actor(r), AskInput{Question: in.Question, Thread: in.Thread, Page: in.Page, Model: in.Model})
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, p)
		return nil
	}))
}
