package auth

import (
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"alur.work/v2/internal/auth/authdb"
	"alur.work/v2/internal/platform/httpx"
)

// SessionInfo is one place a person is signed in.
type SessionInfo struct {
	ID         uuid.UUID `json:"id"`
	UserAgent  string    `json:"user_agent"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	Current    bool      `json:"current"`
}

// AccountRoutes mounts what a person does with their own account: change the name, see where they are signed in
// and sign a device out. Like tokens, only from the signed-in app, never with a token.
func (s *Service) AccountRoutes() http.Handler {
	r := chi.NewRouter()
	r.Use(Require)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, viaToken := TokenFrom(r.Context()); viaToken {
				httpx.WriteError(w, httpx.Forbidden("the account is managed from the signed-in app, not with a token"))
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	r.Patch("/", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		u, _ := FromContext(r.Context())
		var in struct {
			Name string `json:"name"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		name := strings.TrimSpace(in.Name)
		if name == "" || utf8.RuneCountInString(name) > 80 {
			return httpx.Validation("invalid name", map[string]string{"name": "1 to 80 characters"})
		}
		if err := authdb.New(s.Pool).UpdateUserName(r.Context(), authdb.UpdateUserNameParams{ID: u.ID, Name: name}); err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"name": name})
		return nil
	}))
	r.Get("/sessions", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		u, _ := FromContext(r.Context())
		q := authdb.New(s.Pool)
		var current uuid.UUID
		if c, err := r.Cookie(cookieName); err == nil {
			if row, err := q.GetSessionUser(r.Context(), hash(c.Value)); err == nil {
				current = row.SessionID
			}
		}
		rows, err := q.ListSessions(r.Context(), u.ID)
		if err != nil {
			return err
		}
		items := make([]SessionInfo, 0, len(rows))
		for _, x := range rows {
			items = append(items, SessionInfo{ID: x.ID, UserAgent: x.UserAgent, CreatedAt: x.CreatedAt, LastSeenAt: x.LastSeenAt, Current: x.ID == current})
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
		return nil
	}))
	r.Delete("/sessions/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		u, _ := FromContext(r.Context())
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return httpx.NotFound()
		}
		n, err := authdb.New(s.Pool).DeleteSessionByID(r.Context(), authdb.DeleteSessionByIDParams{ID: id, UserID: u.ID})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound() // not theirs, or already gone: the same answer
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	return r
}
