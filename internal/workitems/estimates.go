package workitems

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems/workitemsdb"
)

// EstimatePoint is one size a work item can have.
type EstimatePoint struct {
	ID    uuid.UUID `json:"id"`
	Label string    `json:"label"`
	Value int       `json:"value"` // what it adds up to
}

// Estimate is a project's scale. Kind is empty while estimates are off.
type Estimate struct {
	Kind   string          `json:"kind"`
	Points []EstimatePoint `json:"points"`
}

type preset struct {
	labels []string
	values []int
}

var presets = map[string]preset{
	"points": {[]string{"1", "2", "3", "5", "8", "13"}, []int{1, 2, 3, 5, 8, 13}},
	"sizes":  {[]string{"XS", "S", "M", "L", "XL"}, []int{1, 2, 3, 5, 8}},
}

const maxPoints = 20

// GetEstimate returns the project's scale. Anyone who can see the project may read it.
func (s *Service) GetEstimate(ctx context.Context, a tenant.Actor, projectRef string) (Estimate, error) {
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.View)
	if err != nil {
		return Estimate{}, err
	}
	return readEstimate(ctx, workitemsdb.New(s.Pool), a.WorkspaceID, ref.ID)
}

func readEstimate(ctx context.Context, q *workitemsdb.Queries, ws, project uuid.UUID) (Estimate, error) {
	out := Estimate{Points: []EstimatePoint{}}
	kind, err := q.ProjectEstimate(ctx, workitemsdb.ProjectEstimateParams{WorkspaceID: ws, ProjectID: project})
	if err == pgx.ErrNoRows {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Kind = kind
	rows, err := q.ListEstimatePoints(ctx, workitemsdb.ListEstimatePointsParams{WorkspaceID: ws, ProjectID: project})
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		out.Points = append(out.Points, EstimatePoint{r.ID, r.Label, int(r.Value)})
	}
	return out, nil
}

// EstimateInput sets the scale: a preset ("points" or "sizes"), "custom" with its own labels in order, or "" to
// turn estimates off.
type EstimateInput struct {
	Kind   string   `json:"kind"`
	Labels []string `json:"labels"`
}

// SetEstimate replaces the project's scale. Only a project admin may. The sizes of the items that used the old
// scale are cleared.
func (s *Service) SetEstimate(ctx context.Context, a tenant.Actor, projectRef string, in EstimateInput) (Estimate, error) {
	labels, values := []string{}, []int{}
	switch in.Kind {
	case "":
	case "points", "sizes":
		labels, values = presets[in.Kind].labels, presets[in.Kind].values
	case "custom":
		seen := map[string]bool{}
		for i, l := range in.Labels {
			l = strings.TrimSpace(l)
			if l == "" || utf8.RuneCountInString(l) > 20 || seen[strings.ToLower(l)] {
				return Estimate{}, httpx.Validation("invalid estimate", map[string]string{"labels": "each label is 1 to 20 characters and used once"})
			}
			seen[strings.ToLower(l)] = true
			labels = append(labels, l)
			values = append(values, i+1)
		}
		if len(labels) < 2 || len(labels) > maxPoints {
			return Estimate{}, httpx.Validation("invalid estimate", map[string]string{"labels": "between 2 and 20 labels"})
		}
	default:
		return Estimate{}, httpx.Validation("invalid estimate", map[string]string{"kind": "points, sizes, custom, or empty to turn estimates off"})
	}
	var out Estimate
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		ref, err := s.Projects.Authorize(ctx, tx, a, projectRef, tenant.Admin)
		if err != nil {
			return err
		}
		q := workitemsdb.New(tx)
		if err := q.DeleteProjectEstimate(ctx, workitemsdb.DeleteProjectEstimateParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID}); err != nil {
			return err
		}
		if in.Kind != "" {
			if err := q.UpsertProjectEstimate(ctx, workitemsdb.UpsertProjectEstimateParams{ProjectID: ref.ID, WorkspaceID: a.WorkspaceID, Kind: in.Kind}); err != nil {
				return err
			}
			for i, l := range labels {
				if err := q.InsertEstimatePoint(ctx, workitemsdb.InsertEstimatePointParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, Label: l, Value: int32(values[i]), Position: int32(i)}); err != nil { // #nosec G115 -- at most 20 points, each value small
					return err
				}
			}
		}
		out, err = readEstimate(ctx, q, a.WorkspaceID, ref.ID)
		if err != nil {
			return err
		}
		return s.emit(ctx, tx, a.WorkspaceID, "project.updated", map[string]any{"project_id": ref.ID, "actor_id": a.UserID})
	})
	return out, err
}

// pointOf checks that a size belongs to the project's scale and returns its label.
func pointOf(ctx context.Context, q *workitemsdb.Queries, ws, project, id uuid.UUID) (string, error) {
	p, err := q.GetEstimatePoint(ctx, workitemsdb.GetEstimatePointParams{WorkspaceID: ws, ProjectID: project, ID: id})
	if err == pgx.ErrNoRows {
		return "", httpx.Validation("invalid work item", map[string]string{"estimate_point_id": "not a size of this project"})
	}
	return p.Label, err
}

func labelOf(ctx context.Context, q *workitemsdb.Queries, ws, project uuid.UUID, id uuid.NullUUID) string {
	if !id.Valid {
		return ""
	}
	p, err := q.GetEstimatePoint(ctx, workitemsdb.GetEstimatePointParams{WorkspaceID: ws, ProjectID: project, ID: id.UUID})
	if err != nil {
		return ""
	}
	return p.Label
}
