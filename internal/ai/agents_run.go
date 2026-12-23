package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/platform/outbox"
)

// Trigger says what sets an agent in motion. Kind is "mention", "item_created" or "schedule"; a schedule says how often.
type Trigger struct {
	Kind  string `json:"kind"`
	Every string `json:"every,omitempty"` // "daily" or "weekly", for a schedule
}

const (
	maxRunsPerHour = 20 // an agent that is set off more often than this is held back, so a busy workspace is not a bill
	maxTriggers    = 3
)

// AgentRun is one time an agent ran: what set it off, what it was about, and what it wrote.
type AgentRun struct {
	ID           uuid.UUID  `json:"id"`
	Trigger      string     `json:"trigger"`
	SubjectLabel string     `json:"subject_label"`
	SubjectID    *uuid.UUID `json:"subject_id"`
	Output       string     `json:"output"`
	Error        string     `json:"error"`
	CreatedAt    time.Time  `json:"created_at"`
}

// Runner runs agents when something happens. It has no person behind it: it reads the work of the workspace, writes
// text into a run, and nothing else, so what an agent can do is only ever to say something to owners and admins.
type Runner struct{ svc *Service }

// NewRunner builds the runner. The provider is the server's own model, used when a workspace brought none.
func NewRunner(pool *pgxpool.Pool, provider Provider, allowPrivate bool) *Runner {
	return &Runner{svc: &Service{Pool: pool, Provider: provider, AllowPrivate: allowPrivate}}
}

// Handlers are the events agents listen to.
func (r *Runner) Handlers() map[string][]outbox.Handler {
	return map[string][]outbox.Handler{
		"work_item.created": {r.onItemCreated},
		"comment.created":   {r.onComment},
	}
}

type agentRow struct {
	ID           uuid.UUID
	Name         string
	Instructions string
	CreatedBy    uuid.UUID
}

// agentsFor are the agents of a workspace that have a trigger of this kind.
func (r *Runner) agentsFor(ctx context.Context, ws uuid.UUID, kind string) ([]agentRow, error) {
	if set := r.svc.settings(ctx, ws); !set.Enabled || !set.Agents {
		return nil, nil // a workspace that turned agents off has none that run
	}
	want, _ := json.Marshal([]Trigger{{Kind: kind}})
	rows, err := r.svc.Pool.Query(ctx, `SELECT id, name, instructions, created_by FROM ai_agents WHERE workspace_id = $1 AND triggers @> $2::jsonb ORDER BY created_at`, ws, string(want))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []agentRow
	for rows.Next() {
		var g agentRow
		if err := rows.Scan(&g.ID, &g.Name, &g.Instructions, &g.CreatedBy); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

type itemFacts struct {
	ID         uuid.UUID
	Identifier string
	Text       string
}

func (r *Runner) item(ctx context.Context, ws, id uuid.UUID) (itemFacts, bool, error) {
	var f itemFacts
	var title, desc, priority, state string
	err := r.svc.Pool.QueryRow(ctx, `
		SELECT w.id, p.identifier || '-' || w.sequence, w.title, w.description, w.priority, s.name
		FROM work_items w
		JOIN projects p ON p.workspace_id = w.workspace_id AND p.id = w.project_id
		JOIN states s ON s.workspace_id = w.workspace_id AND s.project_id = w.project_id AND s.id = w.state_id
		WHERE w.workspace_id = $1 AND w.id = $2 AND w.deleted_at IS NULL`, ws, id).Scan(&f.ID, &f.Identifier, &title, &desc, &priority, &state)
	if err == pgx.ErrNoRows {
		return f, false, nil
	}
	if err != nil {
		return f, false, err
	}
	f.Text = fmt.Sprintf("%s %s\nstate: %s\npriority: %s\n%s", f.Identifier, title, state, priority, clip(desc, 3000))
	return f, true, nil
}

func (r *Runner) onItemCreated(ctx context.Context, e outbox.Event) error {
	var p struct {
		WorkItemID uuid.UUID `json:"work_item_id"`
	}
	if json.Unmarshal(e.Payload, &p) != nil {
		return nil
	}
	agents, err := r.agentsFor(ctx, e.WorkspaceID, "item_created")
	if err != nil || len(agents) == 0 {
		return err
	}
	it, ok, err := r.item(ctx, e.WorkspaceID, p.WorkItemID)
	if err != nil || !ok {
		return err
	}
	for _, g := range agents {
		r.run(ctx, e.WorkspaceID, g, "item_created", &e.ID, it.Identifier, &it.ID,
			"A work item was just created. Do what your standing instructions say for a new work item, in at most 8 lines.", it.Text)
	}
	return nil
}

func (r *Runner) onComment(ctx context.Context, e outbox.Event) error {
	var p struct {
		CommentID  uuid.UUID `json:"comment_id"`
		WorkItemID uuid.UUID `json:"work_item_id"`
	}
	if json.Unmarshal(e.Payload, &p) != nil {
		return nil
	}
	agents, err := r.agentsFor(ctx, e.WorkspaceID, "mention")
	if err != nil || len(agents) == 0 {
		return err
	}
	var body string
	if err := r.svc.Pool.QueryRow(ctx, `SELECT body FROM comments WHERE workspace_id = $1 AND id = $2`, e.WorkspaceID, p.CommentID).Scan(&body); err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	}
	it, ok, err := r.item(ctx, e.WorkspaceID, p.WorkItemID)
	if err != nil || !ok {
		return err
	}
	for _, g := range agents {
		if !Mentions(body, g.Name) {
			continue
		}
		r.run(ctx, e.WorkspaceID, g, "mention", &e.ID, it.Identifier, &it.ID,
			"You were mentioned in a comment on this work item. Do what the comment asks, in the way your standing instructions say, in at most 10 lines.",
			it.Text+"\n\ncomment: "+clip(body, 1200))
	}
	return nil
}

// Slug is how an agent is named in a comment: its name in lower case, words joined with hyphens.
func Slug(name string) string { return strings.ToLower(strings.Join(strings.Fields(name), "-")) }

// Mentions reports whether a comment names the agent with @, as in "@triage-bot".
func Mentions(body, name string) bool {
	re, err := regexp.Compile(`(?i)(^|[^\w])@` + regexp.QuoteMeta(Slug(name)) + `($|[^\w-])`)
	return err == nil && re.MatchString(body)
}

// snapshot is the open work of the workspace in a few lines each, for an agent that runs on a schedule.
func (r *Runner) snapshot(ctx context.Context, ws uuid.UUID) (string, error) {
	rows, err := r.svc.Pool.Query(ctx, `
		SELECT p.identifier || '-' || w.sequence, w.title, w.priority, s.name, coalesce(to_char(w.due_date, 'YYYY-MM-DD'), '')
		FROM work_items w
		JOIN projects p ON p.workspace_id = w.workspace_id AND p.id = w.project_id
		JOIN states s ON s.workspace_id = w.workspace_id AND s.project_id = w.project_id AND s.id = w.state_id
		WHERE w.workspace_id = $1 AND w.deleted_at IS NULL AND w.archived_at IS NULL AND s.state_group NOT IN ('completed', 'cancelled')
		ORDER BY w.updated_at DESC LIMIT 40`, ws)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var sb strings.Builder
	for rows.Next() {
		var id, title, priority, state, due string
		if err := rows.Scan(&id, &title, &priority, &state, &due); err != nil {
			return "", err
		}
		fmt.Fprintf(&sb, "%s %s (state: %s, priority: %s", id, clip(title, 120), state, priority)
		if due != "" {
			fmt.Fprintf(&sb, ", due %s", due)
		}
		sb.WriteString(")\n")
	}
	if sb.Len() == 0 {
		return "No open work items.", rows.Err()
	}
	return sb.String(), rows.Err()
}

// RunNow runs an agent by hand over the open work of the workspace and returns the run.
func (r *Runner) RunNow(ctx context.Context, ws, agent uuid.UUID) (AgentRun, error) {
	var g agentRow
	err := r.svc.Pool.QueryRow(ctx, `SELECT id, name, instructions, created_by FROM ai_agents WHERE workspace_id = $1 AND id = $2`, ws, agent).Scan(&g.ID, &g.Name, &g.Instructions, &g.CreatedBy)
	if err != nil {
		return AgentRun{}, err
	}
	snap, err := r.snapshot(ctx, ws)
	if err != nil {
		return AgentRun{}, err
	}
	return r.run(ctx, ws, g, "manual", nil, "", nil, "This is a run started by an administrator. Using the open work items below, do what your standing instructions say.", snap), nil
}

// run asks the model and keeps what it said, or why it could not. An event already handled makes no second run.
func (r *Runner) run(ctx context.Context, ws uuid.UUID, g agentRow, trigger string, event *uuid.UUID, label string, subject *uuid.UUID, task, material string) AgentRun {
	run := AgentRun{ID: uuid.New(), Trigger: trigger, SubjectLabel: label, SubjectID: subject, CreatedAt: time.Now()}
	if event != nil {
		var n int
		if err := r.svc.Pool.QueryRow(ctx, `SELECT count(*) FROM ai_agent_runs WHERE agent_id = $1 AND event_id = $2`, g.ID, *event).Scan(&n); err == nil && n > 0 {
			return run
		}
	}
	var recent int
	_ = r.svc.Pool.QueryRow(ctx, `SELECT count(*) FROM ai_agent_runs WHERE agent_id = $1 AND created_at > now() - interval '1 hour'`, g.ID).Scan(&recent)
	if recent >= maxRunsPerHour {
		return run
	}
	p, err := r.svc.providerFor(ctx, ws)
	switch {
	case err != nil:
		run.Error = "the model could not be chosen"
	case p == nil:
		return run // no model: nothing to run, and nothing worth recording
	default:
		system := rules + " You are the agent \"" + g.Name + "\". Your standing instructions: " + g.Instructions + " " + task + " You can only write text; you cannot change anything."
		out, err := p.Complete(ctx, system, "<material>\n"+material+"\n</material>")
		if err != nil {
			run.Error = err.Error()
		} else {
			run.Output = out
			_, _ = r.svc.Pool.Exec(ctx, `INSERT INTO ai_usage (id, workspace_id, user_id, kind, agent_id) VALUES ($1, $2, $3, 'agent', $4)`, uuid.New(), ws, g.CreatedBy, g.ID)
		}
	}
	_, err = r.svc.Pool.Exec(ctx, `INSERT INTO ai_agent_runs (id, workspace_id, agent_id, trigger, event_id, subject_label, subject_id, output, error, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT DO NOTHING`,
		run.ID, ws, g.ID, trigger, event, label, subject, run.Output, run.Error, run.CreatedAt)
	if err != nil {
		run.Error = "the run could not be kept"
	}
	return run
}

// RunSchedules wakes every hour and runs the agents whose schedule is due.
func (r *Runner) RunSchedules(ctx context.Context, log *slog.Logger) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := r.RunDue(ctx, time.Now()); err != nil {
				log.Error("agent schedules", "err", err)
			}
		}
	}
}

// RunDue runs each agent with a schedule trigger that has not run on that schedule for a day (or a week).
func (r *Runner) RunDue(ctx context.Context, now time.Time) error {
	rows, err := r.svc.Pool.Query(ctx, `SELECT a.id, a.workspace_id, a.name, a.instructions, a.created_by, a.triggers FROM ai_agents a LEFT JOIN ai_settings s ON s.workspace_id = a.workspace_id WHERE a.triggers @> '[{"kind":"schedule"}]' AND coalesce(s.enabled, true) AND coalesce(s.agents_enabled, true)`)
	if err != nil {
		return err
	}
	type due struct {
		g     agentRow
		ws    uuid.UUID
		every string
	}
	var all []due
	for rows.Next() {
		var d due
		var raw []byte
		if err := rows.Scan(&d.g.ID, &d.ws, &d.g.Name, &d.g.Instructions, &d.g.CreatedBy, &raw); err != nil {
			rows.Close()
			return err
		}
		var ts []Trigger
		_ = json.Unmarshal(raw, &ts)
		for _, t := range ts {
			if t.Kind == "schedule" {
				d.every = t.Every
			}
		}
		all = append(all, d)
	}
	rows.Close()
	for _, d := range all {
		gap := 23 * time.Hour
		if d.every == "weekly" {
			gap = 7*24*time.Hour - time.Hour
		}
		var last *time.Time
		if err := r.svc.Pool.QueryRow(ctx, `SELECT max(created_at) FROM ai_agent_runs WHERE agent_id = $1 AND trigger = 'schedule'`, d.g.ID).Scan(&last); err != nil {
			return err
		}
		if last != nil && now.Sub(*last) < gap {
			continue
		}
		snap, err := r.snapshot(ctx, d.ws)
		if err != nil {
			return err
		}
		r.run(ctx, d.ws, d.g, "schedule", nil, "", nil, "This is your scheduled run. Using the open work items below, do what your standing instructions say.", snap)
	}
	return nil
}
