// Package customers owns the customers of a workspace and what they asked for.
package customers

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/customers/customersdb"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/projects/projectsdb"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems"
)

// Gate is the part of the projects module this one needs.
type Gate interface {
	Authorize(ctx context.Context, q projectsdb.DBTX, a tenant.Actor, ref string, act tenant.Action) (projects.Ref, error)
}

// Items finds work items by identifier.
type Items interface {
	Resolve(ctx context.Context, a tenant.Actor, key string, act tenant.Action) (workitems.WorkItem, error)
}

// Service holds the customer use cases.
type Service struct {
	Pool     *pgxpool.Pool
	Projects Gate
	Items    Items
}

// Customer is the API shape of a customer.
type Customer struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Domain string    `json:"domain"`
}

// Sources a request can come from; only manual and api are made by this version.
const (
	SourceManual = "manual"
	SourceAPI    = "api"
)

// Request is what a customer asked for.
type Request struct {
	ID        uuid.UUID  `json:"id"`
	Customer  Customer   `json:"customer"`
	WorkItem  *string    `json:"work_item"` // identifier such as ALUR-12, as it is now
	Module    *ModuleRef `json:"module"`
	Body      string     `json:"body"`
	Source    string     `json:"source"`
	Important bool       `json:"important"`
	CreatedAt time.Time  `json:"created_at"`
}

// ModuleRef names a module.
type ModuleRef struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

func (s *Service) seeCustomers(a tenant.Actor) error {
	if a.Role == tenant.RoleGuest {
		return httpx.Forbidden("guests do not see the customers of a workspace")
	}
	return nil
}

// CreateCustomer adds a customer. Members, admins and owners may; a name is unique ignoring case.
func (s *Service) CreateCustomer(ctx context.Context, a tenant.Actor, name, domain string) (Customer, error) {
	if err := s.seeCustomers(a); err != nil {
		return Customer{}, err
	}
	name, domain = strings.TrimSpace(name), strings.TrimSpace(domain)
	fields := map[string]string{}
	if name == "" || len(name) > 120 {
		fields["name"] = "required, at most 120 characters"
	}
	if len(domain) > 253 {
		fields["domain"] = "at most 253 characters"
	}
	if len(fields) > 0 {
		return Customer{}, httpx.Validation("invalid customer", fields)
	}
	c, err := customersdb.New(s.Pool).InsertCustomer(ctx, customersdb.InsertCustomerParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, Name: name, Domain: domain, CreatedBy: a.UserID})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return Customer{}, httpx.Conflict("a customer with this name exists", map[string]string{"name": "taken"})
	}
	if err != nil {
		return Customer{}, err
	}
	return Customer{ID: c.ID, Name: c.Name, Domain: c.Domain}, nil
}

// ListCustomers returns the workspace's customers by name.
func (s *Service) ListCustomers(ctx context.Context, a tenant.Actor) ([]Customer, error) {
	if err := s.seeCustomers(a); err != nil {
		return nil, err
	}
	rows, err := customersdb.New(s.Pool).ListCustomers(ctx, a.WorkspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]Customer, 0, len(rows))
	for _, c := range rows {
		out = append(out, Customer{ID: c.ID, Name: c.Name, Domain: c.Domain})
	}
	return out, nil
}

// AddRequest records that a customer asked for a work item (an identifier) or a module (its id), in their words.
// Exactly one of the two is given, and the actor needs comment access to its project.
func (s *Service) AddRequest(ctx context.Context, a tenant.Actor, customerID uuid.UUID, workItem string, moduleID uuid.NullUUID, body string, important bool, source string) (Request, error) {
	if err := s.seeCustomers(a); err != nil {
		return Request{}, err
	}
	if (strings.TrimSpace(workItem) == "") == !moduleID.Valid {
		return Request{}, httpx.Validation("name what was asked for", map[string]string{"work_item": "give a work item or a module, not both and not neither"})
	}
	if len(body) > 20000 {
		return Request{}, httpx.Validation("invalid request", map[string]string{"body": "at most 20000 characters"})
	}
	q := customersdb.New(s.Pool)
	cust, err := q.GetCustomer(ctx, customersdb.GetCustomerParams{WorkspaceID: a.WorkspaceID, ID: customerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Request{}, httpx.Validation("no such customer", map[string]string{"customer_id": "not a customer of this workspace"})
	}
	if err != nil {
		return Request{}, err
	}
	p := customersdb.InsertRequestParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, CustomerID: cust.ID, Body: strings.TrimSpace(body), Source: source, Important: important, CreatedBy: a.UserID}
	out := Request{Customer: Customer{ID: cust.ID, Name: cust.Name, Domain: cust.Domain}, Body: p.Body, Source: source, Important: important}
	if moduleID.Valid {
		mod, err := q.ModuleProject(ctx, customersdb.ModuleProjectParams{WorkspaceID: a.WorkspaceID, ID: moduleID.UUID})
		if errors.Is(err, pgx.ErrNoRows) {
			return Request{}, httpx.Validation("no such module", map[string]string{"module_id": "not a module of this workspace"})
		}
		if err != nil {
			return Request{}, err
		}
		if _, err := s.Projects.Authorize(ctx, s.Pool, a, mod.ProjectID.String(), tenant.Comment); err != nil {
			if isNotFound(err) {
				return Request{}, httpx.Validation("no such module", map[string]string{"module_id": "not a module of this workspace"})
			}
			return Request{}, err
		}
		p.ModuleID = moduleID
		out.Module = &ModuleRef{ID: moduleID.UUID, Name: mod.Name}
	} else {
		w, err := s.Items.Resolve(ctx, a, workItem, tenant.Comment)
		if err != nil {
			if isNotFound(err) {
				return Request{}, httpx.Validation("no such work item", map[string]string{"work_item": workItem + " does not exist"})
			}
			return Request{}, err
		}
		p.WorkItemID = uuid.NullUUID{UUID: w.ID, Valid: true}
		key := w.Identifier
		out.WorkItem = &key
	}
	r, err := q.InsertRequest(ctx, p)
	if err != nil {
		return Request{}, err
	}
	out.ID, out.CreatedAt = r.ID, r.CreatedAt
	return out, nil
}

func isNotFound(err error) bool {
	var e *httpx.Error
	return errors.As(err, &e) && e.Status == 404
}

// Filter narrows a list of requests.
type Filter struct {
	CustomerID uuid.NullUUID
	WorkItem   string
	ModuleID   uuid.NullUUID
	Important  bool
}

// ListRequests returns what customers asked for, newest first, leaving out what lives in projects the actor cannot see.
func (s *Service) ListRequests(ctx context.Context, a tenant.Actor, f Filter) ([]Request, error) {
	if err := s.seeCustomers(a); err != nil {
		return nil, err
	}
	p := customersdb.ListRequestsParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID, Role: a.Role, Customer: f.CustomerID, Module: f.ModuleID, OnlyImportant: f.Important}
	if strings.TrimSpace(f.WorkItem) != "" {
		w, err := s.Items.Resolve(ctx, a, f.WorkItem, tenant.View)
		if err != nil {
			return nil, err
		}
		p.WorkItem = uuid.NullUUID{UUID: w.ID, Valid: true}
	}
	rows, err := customersdb.New(s.Pool).ListRequests(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Request, 0, len(rows))
	for _, r := range rows {
		x := Request{ID: r.ID, Customer: Customer{ID: r.CustomerID, Name: r.CustomerName}, Body: r.Body, Source: r.Source, Important: r.Important, CreatedAt: r.CreatedAt}
		if r.WorkItemID.Valid {
			k := r.ProjectIdentifier + "-" + strconv.Itoa(int(r.Sequence.Int32))
			x.WorkItem = &k
		}
		if r.ModuleID.Valid {
			x.Module = &ModuleRef{ID: r.ModuleID.UUID, Name: r.ModuleName.String}
		}
		out = append(out, x)
	}
	return out, nil
}
