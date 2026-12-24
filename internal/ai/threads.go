package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// Thread is a conversation, listed without its messages.
type Thread struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Message is one turn of a conversation.
type Message struct {
	ID      uuid.UUID `json:"id"`
	Role    string    `json:"role"`
	Body    string    `json:"body"`
	Sources []Source  `json:"sources"`
	Plan    *KeptPlan `json:"plan,omitempty"`
	// Attachments are the files that came with a question.
	Attachments []Attachment `json:"attachments"`
	CreatedAt   time.Time    `json:"created_at"`
}

// Made is where an action of a plan was made.
type Made struct {
	Label string `json:"label"`
	Href  string `json:"href"`
}

// KeptPlan is a plan with what has been made from it, by the index of the action.
type KeptPlan struct {
	Actions []Action        `json:"actions"`
	Applied map[string]Made `json:"applied"`
}

const (
	historyTurns = 6   // how many earlier messages a follow-up question is shown
	threadsShown = 30  // how many recent conversations are listed
	maxMessages  = 200 // a conversation this long is full: the person starts another
)

// own is the conversation if the person had it. Anyone else's is not found, so a conversation cannot be told from one
// that does not exist.
func (s *Service) own(ctx context.Context, a tenant.Actor, id uuid.UUID) (Thread, error) {
	var t Thread
	err := s.Pool.QueryRow(ctx, `SELECT id, title, updated_at FROM ai_threads WHERE id = $1 AND workspace_id = $2 AND user_id = $3`, id, a.WorkspaceID, a.UserID).Scan(&t.ID, &t.Title, &t.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, httpx.NotFound()
	}
	return t, err
}

// history is the last turns of a conversation as text for the model, oldest first.
func (s *Service) history(ctx context.Context, a tenant.Actor, thread *uuid.UUID) (string, error) {
	if thread == nil {
		return "", nil
	}
	if _, err := s.own(ctx, a, *thread); err != nil {
		return "", err
	}
	rows, err := s.Pool.Query(ctx, `SELECT role, body FROM (SELECT role, body, created_at FROM ai_messages WHERE thread_id = $1 ORDER BY created_at DESC LIMIT $2) m ORDER BY created_at`, *thread, historyTurns)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var sb strings.Builder
	for rows.Next() {
		var role, body string
		if err := rows.Scan(&role, &body); err != nil {
			return "", err
		}
		sb.WriteString(role + ": " + clip(body, 800) + "\n")
	}
	return sb.String(), rows.Err()
}

// keep stores a question with its files and its answer, in the conversation it belongs to or in a new one.
func (s *Service) keep(ctx context.Context, a tenant.Actor, thread *uuid.UUID, question, answer string, sources []Source, files []uuid.UUID, plan ...Action) (uuid.UUID, uuid.UUID, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id uuid.UUID
	if thread != nil {
		id = *thread
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM ai_messages WHERE thread_id = $1`, id).Scan(&n); err != nil {
			return uuid.Nil, uuid.Nil, err
		}
		if n >= maxMessages {
			return uuid.Nil, uuid.Nil, httpx.Conflict("this conversation is full, start a new one", nil)
		}
		if _, err := tx.Exec(ctx, `UPDATE ai_threads SET updated_at = now() WHERE id = $1`, id); err != nil {
			return uuid.Nil, uuid.Nil, err
		}
	} else {
		id = uuid.New()
		if _, err := tx.Exec(ctx, `INSERT INTO ai_threads (id, workspace_id, user_id, title) VALUES ($1, $2, $3, $4)`, id, a.WorkspaceID, a.UserID, clip(question, 60)); err != nil {
			return uuid.Nil, uuid.Nil, err
		}
	}
	raw, _ := json.Marshal(sources)
	// created_at is set apart so the question always sorts before its answer.
	now := time.Now()
	asked := uuid.New()
	if _, err := tx.Exec(ctx, `INSERT INTO ai_messages (id, thread_id, role, body, created_at) VALUES ($1, $2, 'user', $3, $4)`, asked, id, question, now); err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	if err := bindFiles(ctx, tx, a, asked, files); err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	reply := uuid.New()
	var kept any
	if len(plan) > 0 {
		b, _ := json.Marshal(KeptPlan{Actions: plan, Applied: map[string]Made{}})
		kept = string(b)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO ai_messages (id, thread_id, role, body, sources, plan, created_at) VALUES ($1, $2, 'assistant', $3, $4, $5::jsonb, $6)`, reply, id, answer, raw, kept, now.Add(time.Millisecond)); err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	return id, reply, tx.Commit(ctx)
}

func (s *Service) threads(r chi.Router, actor func(*http.Request) tenant.Actor) {
	id := func(r *http.Request) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}
	r.Get("/ai/threads", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		rows, err := s.Pool.Query(r.Context(), `SELECT id, title, updated_at FROM ai_threads WHERE workspace_id = $1 AND user_id = $2 ORDER BY updated_at DESC LIMIT $3`, a.WorkspaceID, a.UserID, threadsShown)
		if err != nil {
			return err
		}
		defer rows.Close()
		out := []Thread{}
		for rows.Next() {
			var t Thread
			if err := rows.Scan(&t.ID, &t.Title, &t.UpdatedAt); err != nil {
				return err
			}
			out = append(out, t)
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
		return rows.Err()
	}))
	r.Get("/ai/threads/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		tid, err := id(r)
		if err != nil {
			return err
		}
		t, err := s.own(r.Context(), a, tid)
		if err != nil {
			return err
		}
		rows, err := s.Pool.Query(r.Context(), `SELECT id, role, body, sources, plan, created_at FROM ai_messages WHERE thread_id = $1 ORDER BY created_at, id`, tid)
		if err != nil {
			return err
		}
		defer rows.Close()
		msgs := []Message{}
		for rows.Next() {
			var m Message
			var raw, plan []byte
			if err := rows.Scan(&m.ID, &m.Role, &m.Body, &raw, &plan, &m.CreatedAt); err != nil {
				return err
			}
			m.Sources = []Source{}
			m.Attachments = []Attachment{}
			_ = json.Unmarshal(raw, &m.Sources)
			if len(plan) > 0 {
				var kp KeptPlan
				if json.Unmarshal(plan, &kp) == nil {
					if kp.Applied == nil {
						kp.Applied = map[string]Made{}
					}
					m.Plan = &kp
				}
			}
			msgs = append(msgs, m)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		files, err := s.Pool.Query(r.Context(), `SELECT message_id, id, filename, content_type, size_bytes FROM ai_attachments WHERE message_id IN (SELECT id FROM ai_messages WHERE thread_id = $1) AND status = 'ready' ORDER BY created_at, id`, tid)
		if err != nil {
			return err
		}
		defer files.Close()
		for files.Next() {
			var mid uuid.UUID
			var at Attachment
			if err := files.Scan(&mid, &at.ID, &at.Filename, &at.ContentType, &at.Size); err != nil {
				return err
			}
			for i := range msgs {
				if msgs[i].ID == mid {
					msgs[i].Attachments = append(msgs[i].Attachments, at)
				}
			}
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"thread": t, "messages": msgs})
		return files.Err()
	}))
	// The person says an action of a plan was made, and where, so it is not offered again.
	r.Put("/ai/threads/{id}/messages/{mid}/applied", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		tid, err := id(r)
		if err != nil {
			return err
		}
		mid, err := uuid.Parse(chi.URLParam(r, "mid"))
		if err != nil {
			return httpx.NotFound()
		}
		var in struct {
			Index int    `json:"index"`
			Label string `json:"label"`
			Href  string `json:"href"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if in.Index < 0 || in.Index >= maxActions || len(in.Label) > 200 || len(in.Href) > 500 || !strings.HasPrefix(in.Href, "/app/") {
			return httpx.Validation("invalid", map[string]string{"href": "a place in the app"})
		}
		if _, err := s.own(r.Context(), a, tid); err != nil {
			return err
		}
		made, _ := json.Marshal(Made{Label: in.Label, Href: in.Href})
		tag, err := s.Pool.Exec(r.Context(), `UPDATE ai_messages SET plan = jsonb_set(plan, ARRAY['applied', $3::text], $4::jsonb) WHERE id = $1 AND thread_id = $2 AND plan IS NOT NULL AND $5::int < jsonb_array_length(plan->'actions')`,
			mid, tid, strconv.Itoa(in.Index), string(made), in.Index)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound()
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	// The person took back what an action of a plan made, so the plan offers it again.
	r.Delete("/ai/threads/{id}/messages/{mid}/applied/{index}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		tid, err := id(r)
		if err != nil {
			return err
		}
		mid, err := uuid.Parse(chi.URLParam(r, "mid"))
		if err != nil {
			return httpx.NotFound()
		}
		idx, err := strconv.Atoi(chi.URLParam(r, "index"))
		if err != nil || idx < 0 || idx >= maxActions {
			return httpx.NotFound()
		}
		if _, err := s.own(r.Context(), a, tid); err != nil {
			return err
		}
		tag, err := s.Pool.Exec(r.Context(), `UPDATE ai_messages SET plan = plan #- ARRAY['applied', $3::text] WHERE id = $1 AND thread_id = $2 AND plan IS NOT NULL`, mid, tid, strconv.Itoa(idx))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound()
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Delete("/ai/threads/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		tid, err := id(r)
		if err != nil {
			return err
		}
		tag, err := s.Pool.Exec(r.Context(), `DELETE FROM ai_threads WHERE id = $1 AND workspace_id = $2 AND user_id = $3`, tid, a.WorkspaceID, a.UserID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound()
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}
