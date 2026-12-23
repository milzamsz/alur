// Package github connects a workspace to GitHub. A repository webhook points at an address with a token in it and
// signs what it sends with a secret; a pull request that names a work item (ALUR-12 in its title, branch or text)
// is kept against that work item with its state. Without a webhook set up nothing happens.
package github

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/github/githubdb"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems"
)

// Items finds work items by identifier, checking access.
type Items interface {
	Resolve(ctx context.Context, a tenant.Actor, key string, act tenant.Action) (workitems.WorkItem, error)
}

// Service holds the GitHub use cases.
type Service struct {
	Pool  *pgxpool.Pool
	Items Items
}

// Settings say whether the integration is set up and where GitHub should send events.
type Settings struct {
	Enabled bool   `json:"enabled"`
	Path    string `json:"webhook_path"` // the address path; GitHub needs the site's address in front
	Secret  string `json:"secret"`       // shown only when it is made
}

// PullRequest is a pull request kept against a work item.
type PullRequest struct {
	Repository string    `json:"repository"`
	Number     int       `json:"number"`
	Title      string    `json:"title"`
	URL        string    `json:"url"`
	Author     string    `json:"author"`
	State      string    `json:"state"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func random(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func path(token string) string { return "/api/v2/public/github/" + token }

// GetSettings returns the state of the integration; owners and admins only. The secret is not shown again.
func (s *Service) GetSettings(ctx context.Context, a tenant.Actor) (Settings, error) {
	if !a.Staff() {
		return Settings{}, httpx.Forbidden("only a workspace owner or admin can set up GitHub")
	}
	g, err := githubdb.New(s.Pool).GetIntegration(ctx, a.WorkspaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Settings{}, nil
	}
	return Settings{Enabled: g.Enabled, Path: path(g.Token)}, err
}

// SetSettings turns the integration on or off. Turning it on for the first time, or asking for a new address,
// makes a new token and secret, and the secret is in the answer only.
func (s *Service) SetSettings(ctx context.Context, a tenant.Actor, enabled, rotate bool) (Settings, error) {
	if !a.Staff() {
		return Settings{}, httpx.Forbidden("only a workspace owner or admin can set up GitHub")
	}
	q := githubdb.New(s.Pool)
	_, err := q.GetIntegration(ctx, a.WorkspaceID)
	fresh := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !fresh {
		return Settings{}, err
	}
	token, err := random(20)
	if err != nil {
		return Settings{}, err
	}
	secret, err := random(24)
	if err != nil {
		return Settings{}, err
	}
	g, err := q.SetIntegration(ctx, githubdb.SetIntegrationParams{WorkspaceID: a.WorkspaceID, Token: token, Secret: "ghsec_" + secret, Enabled: enabled, Column5: rotate})
	if err != nil {
		return Settings{}, err
	}
	out := Settings{Enabled: g.Enabled, Path: path(g.Token)}
	if fresh || rotate {
		out.Secret = g.Secret
	}
	return out, nil
}

// PullRequests lists the pull requests kept against a work item.
func (s *Service) PullRequests(ctx context.Context, a tenant.Actor, key string) ([]PullRequest, error) {
	w, err := s.Items.Resolve(ctx, a, key, tenant.View)
	if err != nil {
		return nil, err
	}
	rows, err := githubdb.New(s.Pool).PullRequests(ctx, githubdb.PullRequestsParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID})
	out := make([]PullRequest, 0, len(rows))
	for _, r := range rows {
		out = append(out, PullRequest{r.Repository, int(r.Number), r.Title, r.Url, r.Author, r.State, r.UpdatedAt})
	}
	return out, err
}

var keyRE = regexp.MustCompile(`\b([A-Za-z][A-Za-z0-9]{0,9})-(\d{1,7})\b`)

// Keys finds the work item identifiers named in text, upper-cased, each once, at most 20.
func Keys(texts ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range texts {
		for _, m := range keyRE.FindAllStringSubmatch(t, -1) {
			k := strings.ToUpper(m[1]) + "-" + m[2]
			if !seen[k] && len(out) < 20 {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	return out
}

// Verify checks GitHub's signature (X-Hub-Signature-256) of a body.
func Verify(secret string, body []byte, header string) bool {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write(body)
	want := "sha256=" + hex.EncodeToString(h.Sum(nil))
	return hmac.Equal([]byte(want), []byte(header))
}

type pullRequestEvent struct {
	Action      string `json:"action"`
	PullRequest struct {
		Number  int    `json:"number"`
		Title   string `json:"title"`
		Body    string `json:"body"`
		HTMLURL string `json:"html_url"`
		State   string `json:"state"`
		Merged  bool   `json:"merged"`
		Head    struct {
			Ref string `json:"ref"`
		} `json:"head"`
		User struct {
			Login string `json:"login"`
		} `json:"user"`
	} `json:"pull_request"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

// Receive handles one delivery from GitHub. It answers how many work items a pull request was kept against.
func (s *Service) Receive(ctx context.Context, token, event, signature string, body []byte) (int, error) {
	q := githubdb.New(s.Pool)
	g, err := q.ByToken(ctx, token)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !g.Enabled) {
		return 0, httpx.NotFound()
	}
	if err != nil {
		return 0, err
	}
	if !Verify(g.Secret, body, signature) {
		return 0, httpx.Unauthorized()
	}
	if event != "pull_request" {
		return 0, nil // a ping, or an event this does not use
	}
	var e pullRequestEvent
	if err := json.Unmarshal(body, &e); err != nil {
		return 0, httpx.Validation("invalid payload", map[string]string{"body": "not a pull request event"})
	}
	pr := e.PullRequest
	state := "open"
	if pr.Merged {
		state = "merged"
	} else if pr.State == "closed" {
		state = "closed"
	}
	keys := Keys(pr.Title, pr.Head.Ref, pr.Body)
	if len(keys) == 0 || pr.Number < 1 || e.Repository.FullName == "" {
		return 0, nil
	}
	items, err := q.ItemsByKey(ctx, githubdb.ItemsByKeyParams{WorkspaceID: g.WorkspaceID, Column2: keys})
	if err != nil {
		return 0, err
	}
	title := pr.Title
	if len([]rune(title)) > 300 {
		title = string([]rune(title)[:300])
	}
	for _, it := range items {
		if err := q.UpsertPullRequest(ctx, githubdb.UpsertPullRequestParams{ID: uuid.New(), WorkspaceID: g.WorkspaceID, WorkItemID: it.ID, Repository: e.Repository.FullName, Number: int32(pr.Number), Title: title, Url: pr.HTMLURL, Author: pr.User.Login, State: state}); err != nil { // #nosec G115 -- a pull request number is far below 2^31
			return 0, err
		}
	}
	return len(items), nil
}

// Mount registers the routes of a workspace.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	r.Get("/integrations/github", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.GetSettings(r.Context(), actor(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Put("/integrations/github", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Enabled bool `json:"enabled"`
			Rotate  bool `json:"rotate"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.SetSettings(r.Context(), actor(r), in.Enabled, in.Rotate)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Get("/projects/{ref}/work-items/{seq}/pull-requests", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := strconv.Atoi(chi.URLParam(r, "seq"))
		if err != nil || seq < 1 {
			return httpx.NotFound()
		}
		l, err := s.PullRequests(r.Context(), actor(r), chi.URLParam(r, "ref")+"-"+strconv.Itoa(seq))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
}

// MountPublic registers the address GitHub sends to.
func (s *Service) MountPublic(r chi.Router) {
	r.Post("/public/github/{token}", func(w http.ResponseWriter, r *http.Request) {
		httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 5<<20))
			if err != nil {
				return httpx.Validation("too big", map[string]string{"body": "at most 5 MB"})
			}
			n, err := s.Receive(r.Context(), chi.URLParam(r, "token"), r.Header.Get("X-GitHub-Event"), r.Header.Get("X-Hub-Signature-256"), body)
			if err != nil {
				return err
			}
			httpx.WriteJSON(w, http.StatusOK, map[string]int{"linked": n})
			return nil
		})(w, r)
	})
}
