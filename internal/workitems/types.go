package workitems

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems/workitemsdb"
)

const maxTypes = 20

// ItemType is a kind of work a project defines.
type ItemType struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Icon string    `json:"icon"` // a short emoji, may be empty
}

func toType(t workitemsdb.WorkItemType) ItemType { return ItemType{t.ID, t.Name, t.Icon} }

// TypeInput is what a type is made or changed with; a missing field keeps its value on a change.
type TypeInput struct {
	Name *string `json:"name"`
	Icon *string `json:"icon"`
}

func checkType(in TypeInput, creating bool) error {
	fields := map[string]string{}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || utf8.RuneCountInString(n) > 40 {
			fields["name"] = "required, at most 40 characters"
		}
		*in.Name = n
	} else if creating {
		fields["name"] = "required, at most 40 characters"
	}
	if in.Icon != nil {
		i := strings.TrimSpace(*in.Icon)
		if utf8.RuneCountInString(i) > 8 || strings.IndexFunc(i, unicode.IsControl) >= 0 {
			fields["icon"] = "a short emoji, at most 8 characters"
		}
		*in.Icon = i
	}
	if len(fields) > 0 {
		return httpx.Validation("invalid type", fields)
	}
	return nil
}

// ListTypes returns a project's types in order. Anyone who can see the project may read them.
func (s *Service) ListTypes(ctx context.Context, a tenant.Actor, projectRef string) ([]ItemType, error) {
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.View)
	if err != nil {
		return nil, err
	}
	rows, err := workitemsdb.New(s.Pool).ListTypes(ctx, workitemsdb.ListTypesParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID})
	if err != nil {
		return nil, err
	}
	out := make([]ItemType, 0, len(rows))
	for _, t := range rows {
		out = append(out, toType(t))
	}
	return out, nil
}

// CreateType adds a type. Only a project admin may.
func (s *Service) CreateType(ctx context.Context, a tenant.Actor, projectRef string, in TypeInput) (ItemType, error) {
	if err := checkType(in, true); err != nil {
		return ItemType{}, err
	}
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.Admin)
	if err != nil {
		return ItemType{}, err
	}
	q := workitemsdb.New(s.Pool)
	n, err := q.CountTypes(ctx, workitemsdb.CountTypesParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID})
	if err != nil {
		return ItemType{}, err
	}
	if n >= maxTypes {
		return ItemType{}, httpx.Validation("too many types", map[string]string{"name": "at most 20 types in a project"})
	}
	icon := ""
	if in.Icon != nil {
		icon = *in.Icon
	}
	t, err := q.InsertType(ctx, workitemsdb.InsertTypeParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, Name: *in.Name, Icon: icon})
	if isUnique(err) {
		return ItemType{}, httpx.Validation("invalid type", map[string]string{"name": "a type with this name exists"})
	}
	return toType(t), err
}

// UpdateType changes a type. Only a project admin may.
func (s *Service) UpdateType(ctx context.Context, a tenant.Actor, projectRef string, id uuid.UUID, in TypeInput) (ItemType, error) {
	if err := checkType(in, false); err != nil {
		return ItemType{}, err
	}
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.Admin)
	if err != nil {
		return ItemType{}, err
	}
	opt := func(p *string) pgtype.Text {
		if p == nil {
			return pgtype.Text{}
		}
		return pgtype.Text{String: *p, Valid: true}
	}
	t, err := workitemsdb.New(s.Pool).UpdateType(ctx, workitemsdb.UpdateTypeParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: id, Name: opt(in.Name), Icon: opt(in.Icon)})
	if isNoRows(err) {
		return ItemType{}, httpx.NotFound()
	}
	if isUnique(err) {
		return ItemType{}, httpx.Validation("invalid type", map[string]string{"name": "a type with this name exists"})
	}
	return toType(t), err
}

// DeleteType removes a type; its items keep existing and have no type. Only a project admin may.
func (s *Service) DeleteType(ctx context.Context, a tenant.Actor, projectRef string, id uuid.UUID) error {
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.Admin)
	if err != nil {
		return err
	}
	n, err := workitemsdb.New(s.Pool).DeleteType(ctx, workitemsdb.DeleteTypeParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: id})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound()
	}
	return nil
}

// typeCheck makes sure a type belongs to the project.
func typeCheck(ctx context.Context, q *workitemsdb.Queries, ws, project, id uuid.UUID) error {
	if _, err := q.GetType(ctx, workitemsdb.GetTypeParams{WorkspaceID: ws, ProjectID: project, ID: id}); err != nil {
		if err == pgx.ErrNoRows {
			return httpx.Validation("invalid work item", map[string]string{"type_id": "not a type of this project"})
		}
		return err
	}
	return nil
}

func typeName(ctx context.Context, q *workitemsdb.Queries, ws, project uuid.UUID, id uuid.NullUUID) string {
	if !id.Valid {
		return ""
	}
	t, err := q.GetType(ctx, workitemsdb.GetTypeParams{WorkspaceID: ws, ProjectID: project, ID: id.UUID})
	if err != nil {
		return ""
	}
	return t.Name
}
