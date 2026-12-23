// Package search finds work items, pages and projects by their words, for the people who may see them.
// Semantic search (by meaning) is not available yet.
package search

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/search/searchdb"
	"alur.work/v2/internal/tenant"
)

// Hit is one result.
type Hit struct {
	Kind       string     `json:"kind"` // work_item, page or project
	ID         uuid.UUID  `json:"id"`
	ProjectID  *uuid.UUID `json:"project_id"`
	Identifier string     `json:"identifier"`
	Title      string     `json:"title"`
	Match      string     `json:"match"`
	Score      float64    `json:"score"`
}

// Service searches.
type Service struct{ Pool *pgxpool.Pool }

var escape = strings.NewReplacer(`\\`, `\\\\`, `%`, `\\%`, `_`, `\\_`)

var (
	wordRe = regexp.MustCompile(`[\p{L}\p{N}]+`)
	keyRe  = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]{0,9})-([0-9]{1,9})$`)
)

// maxTokens bounds the work one query can ask for.
const maxTokens = 8

// words returns the lowercase letter-and-digit runs of the query, which is all a tsquery is built from.
func words(query string) []string {
	w := wordRe.FindAllString(strings.ToLower(query), -1)
	if len(w) > maxTokens {
		w = w[:maxTokens]
	}
	return w
}

// prefixQuery turns "depl plan" into "depl:* & plan:*": every word must be there, and a word may be
// unfinished. Only letters and digits survive, so the string carries no tsquery operators.
func prefixQuery(w []string) string {
	parts := make([]string, len(w))
	for i, x := range w {
		parts[i] = x + ":*"
	}
	return strings.Join(parts, " & ")
}

// Run searches by keyword. Mode "semantic" and "hybrid" are refused until the workspace can search by
// meaning; an empty mode means keyword.
func (s *Service) Run(ctx context.Context, a tenant.Actor, query, mode string) ([]Hit, error) {
	query = strings.TrimSpace(query)
	if len(query) < 2 || len(query) > 200 {
		return nil, httpx.Validation("invalid search", map[string]string{"query": "2 to 200 characters"})
	}
	if mode != "" && mode != "keyword" {
		return nil, httpx.Validation("this search mode is not available yet", map[string]string{"mode": "only keyword search is available yet"})
	}
	pat := "%" + escape.Replace(query) + "%"
	toks := words(query)
	tsq := prefixQuery(toks)
	var keyProject string
	var keySeq int32
	if m := keyRe.FindStringSubmatch(query); m != nil {
		n, _ := strconv.ParseInt(m[2], 10, 32)
		keyProject, keySeq = m[1], int32(n) // #nosec G115 -- at most 9 digits, parsed as 32-bit
	}
	q := searchdb.New(s.Pool)
	role := a.Role
	var out []Hit
	projects, err := q.Projects(ctx, searchdb.ProjectsParams{UserID: a.UserID, WorkspaceID: a.WorkspaceID, Pattern: pat, Tsq: tsq, Role: role})
	if err != nil {
		return nil, err
	}
	for _, p := range projects {
		id := p.ID
		out = append(out, Hit{"project", p.ID, &id, p.Identifier, p.Name, "keyword", score(p.Name, query, toks)})
	}
	items, err := q.WorkItems(ctx, searchdb.WorkItemsParams{UserID: a.UserID, WorkspaceID: a.WorkspaceID, Pattern: pat, Tsq: tsq, KeyProject: keyProject, KeySeq: keySeq, Role: role})
	if err != nil {
		return nil, err
	}
	for _, w := range items {
		pid := w.ProjectID
		key := w.Identifier + "-" + strconv.Itoa(int(w.Sequence))
		sc := score(w.Title, query, toks)
		if keySeq > 0 && strings.EqualFold(key, query) {
			sc = 1 // asking for a key and getting that item is as good as a match gets
		}
		out = append(out, Hit{"work_item", w.ID, &pid, key, w.Title, "keyword", sc})
	}
	pages, err := q.Pages(ctx, searchdb.PagesParams{UserID: a.UserID, WorkspaceID: a.WorkspaceID, Pattern: pat, Tsq: tsq, Role: role})
	if err != nil {
		return nil, err
	}
	for _, g := range pages {
		var pid *uuid.UUID
		if g.ProjectID.Valid {
			v := uuid.UUID(g.ProjectID.UUID)
			pid = &v
		}
		ident := "WIKI"
		if g.Identifier.Valid {
			ident = g.Identifier.String
		}
		out = append(out, Hit{"page", g.ID, pid, ident, g.Title, "keyword", score(g.Title, query, toks)})
	}
	return out, nil
}

// score is 1 for a title that is the query, 0.8 when the title contains the query or has a word
// starting with each of its words, 0.4 when only the body matched.
func score(title, query string, toks []string) float64 {
	t, q := strings.ToLower(title), strings.ToLower(query)
	switch {
	case t == q:
		return 1
	case strings.Contains(t, q):
		return 0.8
	}
	tw := words(t)
	for _, tok := range toks {
		found := false
		for _, w := range tw {
			if strings.HasPrefix(w, tok) {
				found = true
				break
			}
		}
		if !found {
			return 0.4
		}
	}
	if len(toks) > 0 {
		return 0.8
	}
	return 0.4
}

// Mount registers GET /search?q=&mode= behind tenant.ActorMiddleware.
func (s *Service) Mount(r chi.Router) {
	r.Get("/search", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		hits, err := s.Run(r.Context(), tenant.ActorFrom(r.Context()), r.URL.Query().Get("q"), r.URL.Query().Get("mode"))
		if err != nil {
			return err
		}
		if hits == nil {
			hits = []Hit{}
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": hits})
		return nil
	}))
}
