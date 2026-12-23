package tenant

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/auth"
	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant/tenantdb"
)

type actorKey struct{}

// ActorFrom returns the actor set by ActorMiddleware.
func ActorFrom(ctx context.Context) Actor {
	a, _ := ctx.Value(actorKey{}).(Actor)
	return a
}

// ActorMiddleware resolves the {ws} URL parameter into an Actor for the signed-in
// user. A non-member gets not_found. Mount it under a route with {ws}.
func ActorMiddleware(pool *pgxpool.Pool) func(http.Handler) http.Handler {
	q := tenantdb.New(pool)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, ok := auth.FromContext(r.Context())
			if !ok {
				httpx.WriteError(w, httpx.Unauthorized())
				return
			}
			slug := chi.URLParam(r, "ws")
			if t, viaToken := auth.TokenFrom(r.Context()); viaToken {
				// A token is bound to one workspace: any other looks like it does not exist.
				if !strings.EqualFold(t.WorkspaceSlug, slug) {
					httpx.WriteError(w, httpx.NotFound())
					return
				}
				if t.Scope != auth.ScopeWrite && r.Method != http.MethodGet && r.Method != http.MethodHead {
					httpx.WriteError(w, &httpx.Error{Status: http.StatusForbidden, Code: "insufficient_scope", Message: "this token can only read"})
					return
				}
			}
			a, err := Load(r.Context(), q, slug, u.ID)
			if err != nil {
				httpx.WriteError(w, err)
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), actorKey{}, a)))
		})
	}
}

// Routes mounts workspace creation and listing for the signed-in user. Every
// module that lives inside a workspace is mounted by inWorkspace, which runs
// behind ActorMiddleware under /{ws}.
func Routes(pool *pgxpool.Pool, inWorkspace func(chi.Router)) http.Handler {
	r := chi.NewRouter()
	r.Use(auth.Require)
	q := tenantdb.New(pool)
	r.Get("/", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		u, _ := auth.FromContext(r.Context())
		rows, err := q.ListWorkspacesForUser(r.Context(), u.ID)
		if err != nil {
			return err
		}
		out := make([]map[string]any, 0, len(rows))
		tok, viaToken := auth.TokenFrom(r.Context())
		for _, w := range rows {
			if viaToken && w.ID != tok.WorkspaceID {
				continue // a token only ever sees its own workspace
			}
			out = append(out, map[string]any{"id": w.ID, "slug": w.Slug, "name": w.Name, "role": w.Role, "logo_emoji": w.LogoEmoji, "logo_color": w.LogoColor})
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
		return nil
	}))
	r.Post("/", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		if _, viaToken := auth.TokenFrom(r.Context()); viaToken {
			return httpx.Forbidden("a token is bound to one workspace and cannot create workspaces")
		}
		u, _ := auth.FromContext(r.Context())
		var in struct {
			Slug string `json:"slug"`
			Name string `json:"name"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		in.Slug, in.Name = strings.ToLower(strings.TrimSpace(in.Slug)), strings.TrimSpace(in.Name)
		fields := map[string]string{}
		if in.Name == "" || len(in.Name) > 80 {
			fields["name"] = "required, at most 80 characters"
		}
		if !validSlug(in.Slug) {
			fields["slug"] = "2 to 39 characters: lowercase letters, digits and dashes"
		}
		if len(fields) > 0 {
			return httpx.Validation("invalid workspace", fields)
		}
		var ws tenantdb.CreateWorkspaceRow
		err := db.Tx(r.Context(), pool, func(tx pgx.Tx) error {
			tq := tenantdb.New(tx)
			var err error
			ws, err = tq.CreateWorkspace(r.Context(), tenantdb.CreateWorkspaceParams{ID: uuid.New(), Slug: in.Slug, Name: in.Name, CreatedBy: u.ID})
			if err != nil {
				return err
			}
			return tq.AddWorkspaceMember(r.Context(), tenantdb.AddWorkspaceMemberParams{WorkspaceID: ws.ID, UserID: u.ID, Role: RoleOwner})
		})
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return httpx.Conflict("this workspace address is taken", map[string]string{"slug": "taken"})
		}
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": ws.ID, "slug": ws.Slug, "name": ws.Name, "role": RoleOwner, "logo_emoji": "", "logo_color": ""})
		return nil
	}))
	r.Route("/{ws}", func(r chi.Router) {
		r.Use(ActorMiddleware(pool))
		if inWorkspace != nil {
			inWorkspace(r)
		}
	})
	return r
}

func validSlug(s string) bool {
	if len(s) < 2 || len(s) > 39 || s[0] == '-' {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}
