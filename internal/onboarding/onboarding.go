// Package onboarding tells an owner or admin how far along a new workspace is, from what actually exists.
//
// Progress is never reported by the browser: the steps are counted from projects, work items and invitations, so
// they cannot be claimed without being done. The outcome that matters (a project, five work items and a colleague
// invited) is recorded once, the first time it is seen, as the activation of the workspace.
package onboarding

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/audit"
	"alur.work/v2/internal/onboarding/onboardingdb"
	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// WorkItemsNeeded is how many work items make a workspace feel used.
const WorkItemsNeeded = 5

// Service computes onboarding progress.
type Service struct{ Pool *pgxpool.Pool }

// Step is one thing to do.
type Step struct {
	ID   string `json:"id"`
	Done bool   `json:"done"`
	Have int    `json:"have"`
	Need int    `json:"need"`
}

// Progress is what the checklist shows.
type Progress struct {
	// Visible says whether the checklist is shown: to owners and admins, until it is done or put away.
	Visible     bool       `json:"visible"`
	Steps       []Step     `json:"steps"`
	Activated   bool       `json:"activated"`
	ActivatedAt *time.Time `json:"activated_at"`
	Dismissed   bool       `json:"dismissed"`
}

// Get returns the progress of the actor's workspace. Anyone who is not an owner or admin gets an empty, hidden
// answer: onboarding is for the people who set the workspace up, and it counts the whole workspace.
func (s *Service) Get(ctx context.Context, a tenant.Actor) (Progress, error) {
	p := Progress{Steps: []Step{}}
	if !a.Staff() {
		return p, nil
	}
	q := onboardingdb.New(s.Pool)
	projects, err := q.CountProjects(ctx, a.WorkspaceID)
	if err != nil {
		return p, err
	}
	items, err := q.CountWorkItems(ctx, a.WorkspaceID)
	if err != nil {
		return p, err
	}
	colleagues, err := q.CountColleagues(ctx, onboardingdb.CountColleaguesParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID})
	if err != nil {
		return p, err
	}
	p.Steps = []Step{
		{ID: "project", Done: projects >= 1, Have: int(projects), Need: 1},
		{ID: "work_items", Done: items >= WorkItemsNeeded, Have: int(items), Need: WorkItemsNeeded},
		{ID: "colleague", Done: colleagues >= 1, Have: int(colleagues), Need: 1},
	}
	if at, err := q.Activated(ctx, a.WorkspaceID); err == nil {
		p.Activated, p.ActivatedAt = true, &at
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return p, err
	}
	if !p.Activated && allDone(p.Steps) {
		// First time seen: record it, once, with the transaction that audits it.
		err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
			at, err := onboardingdb.New(tx).Activate(ctx, a.WorkspaceID)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil // another request got there first
			}
			if err != nil {
				return err
			}
			p.Activated, p.ActivatedAt = true, &at
			return audit.Record(ctx, tx, a.WorkspaceID, a.UserID, "workspace.activated", "workspace", a.WorkspaceID.String(), nil)
		})
		if err != nil {
			return p, err
		}
		if !p.Activated { // lost the race: read the moment the other request wrote
			if at, err := q.Activated(ctx, a.WorkspaceID); err == nil {
				p.Activated, p.ActivatedAt = true, &at
			}
		}
	}
	if p.Dismissed, err = q.IsDismissed(ctx, onboardingdb.IsDismissedParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID}); err != nil {
		return p, err
	}
	p.Visible = !p.Dismissed && !p.Activated
	return p, nil
}

func allDone(steps []Step) bool {
	for _, s := range steps {
		if !s.Done {
			return false
		}
	}
	return true
}

// Dismiss puts the checklist away for this person in this workspace. Only owners and admins have one.
func (s *Service) Dismiss(ctx context.Context, a tenant.Actor) error {
	if !a.Staff() {
		return httpx.Forbidden("only owners and admins have a checklist")
	}
	return onboardingdb.New(s.Pool).Dismiss(ctx, onboardingdb.DismissParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID})
}

// Mount registers the routes behind tenant.ActorMiddleware.
func (s *Service) Mount(r chi.Router) {
	r.Get("/onboarding", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		p, err := s.Get(r.Context(), tenant.ActorFrom(r.Context()))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, p)
		return nil
	}))
	r.Post("/onboarding/dismiss", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		if err := s.Dismiss(r.Context(), tenant.ActorFrom(r.Context())); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}

// MinCohort is the fewest workspaces a month may hold and still be shown. A smaller group would point at the people in it.
const MinCohort = 5

// AdoptionRoute serves how far workspaces get, for the operators. It is counted over the whole installation and says
// nothing of any one workspace or person: the numbers are the event taxonomy, derived from what exists rather than
// recorded as clicks. Months with fewer than MinCohort workspaces are left out of the cohorts.
func (s *Service) AdoptionRoute(r chi.Router) {
	r.Get("/adoption", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		q := onboardingdb.New(s.Pool)
		a, err := q.Adoption(r.Context())
		if err != nil {
			return err
		}
		cohorts, err := q.AdoptionCohorts(r.Context(), MinCohort)
		if err != nil {
			return err
		}
		if cohorts == nil {
			cohorts = []onboardingdb.AdoptionCohortsRow{}
		}
		httpx.WriteJSON(w, http.StatusOK, struct {
			onboardingdb.AdoptionRow
			Cohorts []onboardingdb.AdoptionCohortsRow `json:"cohorts"`
		}{a, cohorts})
		return nil
	}))
}
