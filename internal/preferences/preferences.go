// Package preferences keeps what one person chose for themselves in a workspace: the order of the sidebar and the
// items it hides, and the same for the widgets of Home. Nobody else can read or change them.
package preferences

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/preferences/preferencesdb"
	"alur.work/v2/internal/tenant"
)

// Layout is an order of item keys and the keys that are hidden. The keys belong to the web app (home, inbox,
// my-work...); the server only checks that they look like keys, so a new sidebar item needs no change here.
type Layout struct {
	Order  []string `json:"order"`
	Hidden []string `json:"hidden"`
}

// Preferences is what the API returns and accepts.
type Preferences struct {
	Nav  Layout `json:"nav"`
	Home Layout `json:"home"`
}

var keyRE = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)

const maxKeys = 50

func (l *Layout) clean() {
	if l.Order == nil {
		l.Order = []string{}
	}
	if l.Hidden == nil {
		l.Hidden = []string{}
	}
}

func (l Layout) check(field string, fields map[string]string) {
	for name, keys := range map[string][]string{"order": l.Order, "hidden": l.Hidden} {
		if len(keys) > maxKeys {
			fields[field+"."+name] = "at most 50 keys"
			continue
		}
		seen := map[string]bool{}
		for _, k := range keys {
			if !keyRE.MatchString(k) || seen[k] {
				fields[field+"."+name] = "keys are lower-case words, each once"
				break
			}
			seen[k] = true
		}
	}
}

// Service serves the preferences.
type Service struct{ Pool *pgxpool.Pool }

// Get returns the actor's preferences in the workspace, empty when they never chose anything.
func (s *Service) Get(r *http.Request) (Preferences, error) {
	a := tenant.ActorFrom(r.Context())
	p := Preferences{}
	row, err := preferencesdb.New(s.Pool).Get(r.Context(), preferencesdb.GetParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return p, err
	}
	if err == nil {
		_ = json.Unmarshal(row.Nav, &p.Nav)
		_ = json.Unmarshal(row.Home, &p.Home)
	}
	p.Nav.clean()
	p.Home.clean()
	return p, nil
}

// Mount registers GET and PUT /preferences. It belongs outside the read-only guard: a workspace that has not
// contributed still lets a person arrange their own sidebar.
func (s *Service) Mount(r chi.Router) {
	r.Get("/preferences", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		p, err := s.Get(r)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, p)
		return nil
	}))
	r.Put("/preferences", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in Preferences
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		in.Nav.clean()
		in.Home.clean()
		fields := map[string]string{}
		in.Nav.check("nav", fields)
		in.Home.check("home", fields)
		if len(fields) > 0 {
			return httpx.Validation("invalid preferences", fields)
		}
		nav, _ := json.Marshal(in.Nav)
		home, _ := json.Marshal(in.Home)
		a := tenant.ActorFrom(r.Context())
		if err := preferencesdb.New(s.Pool).Put(r.Context(), preferencesdb.PutParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID, Nav: nav, Home: home}); err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, in)
		return nil
	}))
}
