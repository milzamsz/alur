// Package proposals lets an outside agent propose a plan and a person decide what of it happens.
//
// The agent (over MCP, with a write token) sends a proposal: a bounded list of non-destructive operations on one
// project. Proposing validates everything and stores the proposal; it writes nothing else. A person opens the
// proposal in the signed-in app (a cookie session, never a token), sees what each operation would change, selects
// what they want and applies it. Applying runs all the selected operations in one database transaction under the
// person's name: either all of them happen or none do.
package proposals

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/audit"
	"alur.work/v2/internal/knowledge"
	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/proposals/proposalsdb"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems"
	"alur.work/v2/internal/workitems/workitemsdb"
)

// Service keeps the proposals.
type Service struct {
	Pool     *pgxpool.Pool
	Projects *projects.Service
	Items    *workitems.Service
	Pages    *knowledge.Service
	// BaseURL is the public address, for the link the agent hands to the person.
	BaseURL string
}

// URL is where a person opens a proposal.
func (s *Service) URL(ws string, id uuid.UUID) string {
	return s.BaseURL + "/app/" + ws + "/proposals/" + id.String()
}

// ProposeInput is what an agent sends.
type ProposeInput struct {
	Project     string
	Title       string
	SourceIdea  string
	Summary     string
	Assumptions []string
	NewLabels   []NewLabel
	Operations  []json.RawMessage
	TokenID     uuid.UUID
}

// Change is one field of an update: what it is now and what the proposal would make it.
type Change struct {
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// OpView is one operation as a person (or an agent) sees it.
type OpView struct {
	Ref     string `json:"ref"`
	Kind    string `json:"kind"`
	Summary string `json:"summary"`
	// Target is the work item the operation is about, when it names one.
	Target    string   `json:"target,omitempty"`
	Op        Op       `json:"op"`
	Changes   []Change `json:"changes"`
	DependsOn []string `json:"depends_on"`
	// Stale says the work item this operation targets changed (or went away) since the proposal was made.
	Stale   bool   `json:"stale"`
	Problem string `json:"problem,omitempty"`
}

// Applied is the outcome of one applied operation.
type Applied struct {
	Ref        string `json:"ref"`
	Kind       string `json:"kind"`
	Identifier string `json:"identifier,omitempty"`
	PageID     string `json:"page_id,omitempty"`
	Note       string `json:"note,omitempty"`
}

// Result is what applying a proposal did.
type Result struct {
	Applied       []Applied `json:"applied"`
	Skipped       []string  `json:"skipped"`
	LabelsCreated []string  `json:"labels_created"`
	// IdempotencyKey is the key the person's client sent, kept so a retry can be recognised.
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

// ProjectInfo says where a proposal is for.
type ProjectInfo struct {
	ID         uuid.UUID `json:"id"`
	Identifier string    `json:"identifier"`
	Name       string    `json:"name"`
}

// Detail is a whole proposal.
type Detail struct {
	ID          uuid.UUID   `json:"id"`
	Project     ProjectInfo `json:"project"`
	Title       string      `json:"title"`
	SourceIdea  string      `json:"source_idea"`
	Summary     string      `json:"summary"`
	Assumptions []string    `json:"assumptions"`
	NewLabels   []NewLabel  `json:"new_labels"`
	Status      string      `json:"status"`
	CreatedBy   string      `json:"created_by"`
	CreatedAt   time.Time   `json:"created_at"`
	DecidedBy   string      `json:"decided_by"`
	DecidedAt   *time.Time  `json:"decided_at"`
	Operations  []OpView    `json:"operations"`
	Result      *Result     `json:"result"`
}

// Summary is one row of the list.
type Summary struct {
	ID         uuid.UUID   `json:"id"`
	Project    ProjectInfo `json:"project"`
	Title      string      `json:"title"`
	Status     string      `json:"status"`
	Operations int32       `json:"operations"`
	CreatedBy  string      `json:"created_by"`
	CreatedAt  time.Time   `json:"created_at"`
	DecidedAt  *time.Time  `json:"decided_at"`
}

var priorities = map[string]bool{"urgent": true, "high": true, "medium": true, "low": true, "none": true}
var relations = map[string]bool{"blocks": true, "blocked_by": true, "relates_to": true, "duplicates": true}

// notFoundFor turns a refusal to let someone act on a project into "not found": a person who cannot edit the project
// must not learn the proposal exists.
func notFoundFor(err error) error {
	var he *httpx.Error
	if errors.As(err, &he) {
		return httpx.NotFound()
	}
	return err
}

func (s *Service) editor(ctx context.Context, q dbtx, a tenant.Actor, project uuid.UUID) (projects.Ref, error) {
	ref, err := s.Projects.Authorize(ctx, q, a, project.String(), tenant.Edit)
	return ref, notFoundFor(err)
}

// ---- propose ----

// Propose validates a proposal and stores it. Nothing but the proposal is written.
func (s *Service) Propose(ctx context.Context, a tenant.Actor, in ProposeInput) (Detail, error) {
	var out Detail
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		proj, err := s.Projects.Authorize(ctx, tx, a, in.Project, tenant.Edit)
		if err != nil {
			return err
		}
		plan, base, err := s.validate(ctx, tx, a, proj, in)
		if err != nil {
			return err
		}
		payload, _ := json.Marshal(plan)
		if len(payload) > MaxPayloadBytes {
			return httpx.Validation("proposal too large", map[string]string{"operations": fmt.Sprintf("the proposal is %d KiB; at most %d KiB", len(payload)>>10, MaxPayloadBytes>>10)})
		}
		assumptions := in.Assumptions
		if assumptions == nil {
			assumptions = []string{}
		}
		aj, _ := json.Marshal(assumptions)
		bj, _ := json.Marshal(base)
		row, err := proposalsdb.New(tx).Insert(ctx, proposalsdb.InsertParams{
			ID: uuid.New(), WorkspaceID: a.WorkspaceID, ProjectID: proj.ID, CreatedBy: a.UserID,
			TokenID: uuid.NullUUID{UUID: in.TokenID, Valid: in.TokenID != uuid.Nil},
			Title:   strings.TrimSpace(in.Title), SourceIdea: in.SourceIdea, Summary: in.Summary, Assumptions: aj, Payload: payload, Base: bj,
		})
		if err != nil {
			return err
		}
		full, err := proposalsdb.New(tx).Get(ctx, proposalsdb.GetParams{WorkspaceID: a.WorkspaceID, ID: row.ID})
		if err != nil {
			return err
		}
		out, err = s.detail(ctx, tx, a, full)
		return err
	})
	return out, err
}

// dbtx is a pool or a transaction.
type dbtx = workitemsdb.DBTX

// checker holds the state of validating one proposal.
type checker struct {
	s      *Service
	ctx    context.Context
	tx     pgx.Tx
	a      tenant.Actor
	proj   projects.Ref
	fields map[string]string
	kinds  map[string]string // ref -> kind of the operations seen so far
	base   map[string]string
	snaps  map[string]workitems.Snapshot
	labels map[string]bool
	states map[string]bool
	types  map[string]bool
	err    error // a real failure, not a validation problem
}

func (c *checker) fail(path, msg string) {
	if _, ok := c.fields[path]; !ok && len(c.fields) < 30 {
		c.fields[path] = msg
	}
}

func isRefusal(err error) bool {
	var he *httpx.Error
	return errors.As(err, &he) && he.Status < 500
}

// existing checks a work item named by identifier: it exists, the actor can edit it, it is in the proposal's project
// and it is not archived. Its identifier is made canonical and its time of last change is remembered.
func (c *checker) existing(path string, t *Target) {
	snap, ok := c.snaps[strings.ToUpper(t.Key)]
	if !ok {
		var err error
		snap, err = c.s.Items.SnapshotTx(c.ctx, c.tx, c.a, t.Key, false)
		if err != nil {
			if isRefusal(err) {
				c.fail(path, fmt.Sprintf("no such work item in project %s: %s", c.proj.Identifier, t.Key))
			} else if c.err == nil {
				c.err = err
			}
			return
		}
		c.snaps[strings.ToUpper(t.Key)] = snap
	}
	if snap.ProjectID != c.proj.ID {
		c.fail(path, fmt.Sprintf("%s is not in project %s; a proposal changes one project", t.Key, c.proj.Identifier))
		return
	}
	if snap.Archived {
		c.fail(path, snap.Identifier+" is archived")
		return
	}
	t.Key = snap.Identifier
	c.base[snap.Identifier] = snap.UpdatedAt.UTC().Format(time.RFC3339Nano)
}

// item checks a target that must be a work item: an existing one, or the ref of an earlier create_work_item.
func (c *checker) item(path string, t *Target, required bool) {
	switch {
	case t == nil:
		if required {
			c.fail(path, "required")
		}
	case t.Ref != "":
		if c.kinds[t.Ref] != KindCreateItem {
			c.fail(path, fmt.Sprintf("{ref: %q} must name an earlier create_work_item operation", t.Ref))
		}
	case t.Key == "":
		c.fail(path, "required")
	default:
		c.existing(path, t)
	}
}

func (c *checker) labelsKnown(path string, names []string) {
	var unknown []string
	for _, n := range names {
		if !c.labels[strings.ToLower(strings.TrimSpace(n))] {
			unknown = append(unknown, fmt.Sprintf("%q", n))
		}
	}
	if len(unknown) > 0 {
		c.fail(path, "no such label in this project (and not in new_labels): "+strings.Join(unknown, ", "))
	}
}

func (c *checker) validate(i int, op Op) {
	p := func(field string) string { return fmt.Sprintf("operations[%d] (%s).%s", i, op.Ref, field) }
	title := func(field string, max int, required bool) {
		if op.Title == nil {
			if required {
				c.fail(p(field), "required")
			}
			return
		}
		if t := strings.TrimSpace(*op.Title); t == "" || len(t) > max {
			c.fail(p(field), fmt.Sprintf("required, at most %d characters", max))
		}
	}
	priority := func() {
		if op.Priority != nil && !priorities[*op.Priority] {
			c.fail(p("priority"), "urgent, high, medium, low or none")
		}
	}
	texts := func(field string, l []string, required bool) {
		if required && len(l) == 0 {
			c.fail(p(field), "give at least one text")
		}
		if _, err := workitems.CheckCriteria(field, l); err != nil {
			c.fail(p(field), "each text is 1 to 500 characters, at most 50 in all")
		}
	}
	switch op.Kind {
	case KindCreateItem:
		title("title", 500, true)
		priority()
		c.labelsKnown(p("labels"), op.Labels)
		c.item(p("parent"), op.Parent, false)
		texts("acceptance_criteria", op.Criteria, false)
		if op.Type != nil && !c.types[strings.ToLower(strings.TrimSpace(*op.Type))] {
			c.fail(p("type"), fmt.Sprintf("no such work item type in this project: %q", *op.Type))
		}
	case KindUpdateItem:
		if op.Target != nil && op.Target.Ref != "" {
			c.fail(p("target"), "an update changes an existing work item; name it by its identifier")
		} else {
			c.item(p("target"), op.Target, true)
		}
		title("title", 500, false)
		priority()
		if op.State != nil && !c.states[strings.ToLower(strings.TrimSpace(*op.State))] {
			c.fail(p("state"), fmt.Sprintf("no such state in this project: %q", *op.State))
		}
		c.labelsKnown(p("add_labels"), op.AddLabels)
		c.labelsKnown(p("remove_labels"), op.RemoveLabels)
		if op.Title == nil && op.Description == nil && op.Priority == nil && op.State == nil && len(op.AddLabels) == 0 && len(op.RemoveLabels) == 0 {
			c.fail(fmt.Sprintf("operations[%d] (%s)", i, op.Ref), "changes nothing; give title, description, priority, state, add_labels or remove_labels")
		}
	case KindAddRelation:
		c.item(p("from"), op.From, true)
		c.item(p("to"), op.To, true)
		if !relations[op.Relation] {
			c.fail(p("relation"), "blocks, blocked_by, relates_to or duplicates")
		}
		if op.From != nil && op.To != nil && *op.From == *op.To {
			c.fail(p("to"), "an item cannot relate to itself")
		}
	case KindLinkPage:
		c.item(p("work_item"), op.WorkItem, true)
		c.page(p("page_id"), op.PageID)
	case KindCreatePage:
		title("title", 200, true)
		if op.Content != nil && len(*op.Content) > 1<<20 {
			c.fail(p("content"), "at most 1 MiB")
		}
		c.item(p("work_item"), op.WorkItem, false)
	case KindAddCriteria:
		c.item(p("work_item"), op.WorkItem, true)
		texts("items", op.Items, true)
	}
}

// page checks the page of a link_page: an existing page of the project or the wiki that the actor may see, or the ref of
// an earlier create_page.
func (c *checker) page(path string, t *Target) {
	switch {
	case t == nil:
		c.fail(path, "required")
	case t.Ref != "":
		if c.kinds[t.Ref] != KindCreatePage {
			c.fail(path, fmt.Sprintf("{ref: %q} must name an earlier create_page operation", t.Ref))
		}
	default:
		id, err := uuid.Parse(t.Key)
		if err != nil {
			c.fail(path, "use the id of a page, or {ref} of an earlier create_page")
			return
		}
		if err := c.s.Items.PageLinkable(c.ctx, c.tx, c.a, c.proj.ID, id); err != nil {
			if isRefusal(err) {
				c.fail(path, "no such page in this project or the wiki")
			} else if c.err == nil {
				c.err = err
			}
		}
	}
}

// validate checks the whole proposal against the project and returns what is stored. Nothing is written.
func (s *Service) validate(ctx context.Context, tx pgx.Tx, a tenant.Actor, proj projects.Ref, in ProposeInput) (Plan, map[string]string, error) {
	fields := map[string]string{}
	if t := strings.TrimSpace(in.Title); t == "" || len([]rune(t)) > 200 {
		fields["title"] = "required, at most 200 characters"
	}
	if len([]rune(in.SourceIdea)) > 20000 {
		fields["source_idea"] = "at most 20000 characters"
	}
	if len([]rune(in.Summary)) > 20000 {
		fields["summary"] = "at most 20000 characters"
	}
	if len(in.Assumptions) > maxAssumptions {
		fields["assumptions"] = fmt.Sprintf("at most %d", maxAssumptions)
	}
	for i, t := range in.Assumptions {
		if len([]rune(t)) > 2000 || strings.TrimSpace(t) == "" {
			fields[fmt.Sprintf("assumptions[%d]", i)] = "1 to 2000 characters"
		}
	}
	if n := len(in.Operations); n == 0 || n > MaxOperations {
		fields["operations"] = fmt.Sprintf("give 1 to %d operations", MaxOperations)
	}
	if len(in.NewLabels) > maxNewLabels {
		fields["new_labels"] = fmt.Sprintf("at most %d", maxNewLabels)
	}
	if len(fields) > 0 {
		return Plan{}, nil, httpx.Validation("invalid proposal", fields)
	}

	c := &checker{s: s, ctx: ctx, tx: tx, a: a, proj: proj, fields: fields, kinds: map[string]string{}, base: map[string]string{},
		snaps: map[string]workitems.Snapshot{}, labels: map[string]bool{}, states: map[string]bool{}, types: map[string]bool{}}

	known, err := s.Items.ListLabelsTx(ctx, tx, a, proj.Identifier)
	if err != nil {
		return Plan{}, nil, err
	}
	for _, l := range known {
		c.labels[strings.ToLower(l.Name)], c.labels[l.ID.String()] = true, true
	}
	var newLabels []NewLabel
	seenNew := map[string]bool{}
	for i, nl := range in.NewLabels {
		name := strings.TrimSpace(nl.Name)
		path := fmt.Sprintf("new_labels[%d]", i)
		switch {
		case name == "" || len(name) > 60:
			fields[path] = "name is required, at most 60 characters"
		case len(nl.Color) > 20:
			fields[path] = "color is at most 20 characters"
		case seenNew[strings.ToLower(name)]:
			fields[path] = "listed twice"
		default:
			seenNew[strings.ToLower(name)] = true
			c.labels[strings.ToLower(name)] = true
			newLabels = append(newLabels, NewLabel{Name: name, Color: nl.Color})
		}
	}
	states, err := s.Projects.ListStates(ctx, a, proj.Identifier)
	if err != nil {
		return Plan{}, nil, err
	}
	for _, st := range states {
		c.states[strings.ToLower(st.Name)], c.states[st.ID.String()] = true, true
	}
	types, err := s.Items.ListTypes(ctx, a, proj.Identifier)
	if err != nil {
		return Plan{}, nil, err
	}
	for _, t := range types {
		c.types[strings.ToLower(t.Name)], c.types[t.ID.String()] = true, true
	}

	ops := parseOps(in.Operations, fields)
	updated := map[string]string{}
	for i, op := range ops {
		if op.Kind == "" { // parseOps already said why
			continue
		}
		path := fmt.Sprintf("operations[%d] (%s)", i, op.Ref)
		switch {
		case !refPattern.MatchString(op.Ref):
			c.fail(path, "ref is required: letters, digits, - and _, at most 40")
			continue
		case c.kinds[op.Ref] != "":
			c.fail(path, "ref is used by an earlier operation; refs must be unique")
			continue
		}
		c.validate(i, op)
		if op.Kind == KindUpdateItem && op.Target != nil && op.Target.Ref == "" {
			if first, dup := updated[strings.ToUpper(op.Target.Key)]; dup {
				c.fail(path+".target", fmt.Sprintf("%s is already changed by operation %s; put both changes in one operation", op.Target.Key, first))
			}
			updated[strings.ToUpper(op.Target.Key)] = op.Ref
		}
		c.kinds[op.Ref] = op.Kind
	}
	if c.err != nil {
		return Plan{}, nil, c.err
	}
	if len(fields) > 0 {
		return Plan{}, nil, httpx.Validation("invalid proposal: nothing was stored", fields)
	}
	return Plan{NewLabels: newLabels, Operations: ops}, c.base, nil
}

// ---- reading ----

func decodePlan(raw []byte) (Plan, error) {
	var p Plan
	err := json.Unmarshal(raw, &p)
	if p.Operations == nil {
		p.Operations = []Op{}
	}
	return p, err
}

// Get returns a proposal with its preview, recomputed against the current state. Only someone who can edit the
// project may; anyone else gets not found.
func (s *Service) Get(ctx context.Context, a tenant.Actor, id uuid.UUID) (Detail, error) {
	row, err := proposalsdb.New(s.Pool).Get(ctx, proposalsdb.GetParams{WorkspaceID: a.WorkspaceID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, httpx.NotFound()
	}
	if err != nil {
		return Detail{}, err
	}
	if _, err := s.editor(ctx, s.Pool, a, row.ProjectID); err != nil {
		return Detail{}, err
	}
	return s.detail(ctx, s.Pool, a, row)
}

// List returns the proposals of the workspace the actor may see (those of projects they can edit), newest first.
func (s *Service) List(ctx context.Context, a tenant.Actor, status string) ([]Summary, error) {
	if status != "" && status != "proposed" && status != "applied" && status != "rejected" {
		return nil, httpx.Validation("invalid filter", map[string]string{"status": "proposed, applied or rejected"})
	}
	rows, err := proposalsdb.New(s.Pool).List(ctx, proposalsdb.ListParams{WorkspaceID: a.WorkspaceID, Status: pgtype.Text{String: status, Valid: status != ""}})
	if err != nil {
		return nil, err
	}
	may := map[uuid.UUID]bool{}
	out := []Summary{}
	for _, r := range rows {
		ok, seen := may[r.ProjectID]
		if !seen {
			_, err := s.editor(ctx, s.Pool, a, r.ProjectID)
			if err != nil && !isRefusal(err) {
				return nil, err
			}
			ok = err == nil
			may[r.ProjectID] = ok
		}
		if !ok {
			continue
		}
		sm := Summary{ID: r.ID, Project: ProjectInfo{ID: r.ProjectID, Identifier: r.ProjectIdentifier, Name: r.ProjectName}, Title: r.Title,
			Status: r.Status, Operations: r.Operations, CreatedBy: r.CreatorName, CreatedAt: r.CreatedAt}
		if r.DecidedAt.Valid {
			t := r.DecidedAt.Time
			sm.DecidedAt = &t
		}
		out = append(out, sm)
	}
	return out, nil
}

func (s *Service) detail(ctx context.Context, q dbtx, a tenant.Actor, row proposalsdb.GetRow) (Detail, error) {
	plan, err := decodePlan(row.Payload)
	if err != nil {
		return Detail{}, err
	}
	d := Detail{
		ID: row.ID, Project: ProjectInfo{ID: row.ProjectID, Identifier: row.ProjectIdentifier, Name: row.ProjectName}, Title: row.Title,
		SourceIdea: row.SourceIdea, Summary: row.Summary, Status: row.Status, CreatedBy: row.CreatorName, CreatedAt: row.CreatedAt,
		DecidedBy: row.DeciderName, NewLabels: plan.NewLabels,
	}
	if d.NewLabels == nil {
		d.NewLabels = []NewLabel{}
	}
	_ = json.Unmarshal(row.Assumptions, &d.Assumptions)
	if d.Assumptions == nil {
		d.Assumptions = []string{}
	}
	if row.DecidedAt.Valid {
		t := row.DecidedAt.Time
		d.DecidedAt = &t
	}
	if len(row.Result) > 0 {
		var r Result
		if json.Unmarshal(row.Result, &r) == nil {
			d.Result = &r
		}
	}
	var base map[string]string
	_ = json.Unmarshal(row.Base, &base)
	d.Operations, err = s.preview(ctx, q, a, plan, base, row.Status == "proposed")
	return d, err
}

func opSummary(o Op) string {
	t := func(p *string) string { return `"` + shorten(str(p), 80) + `"` }
	switch o.Kind {
	case KindCreateItem:
		return "Create work item " + t(o.Title)
	case KindUpdateItem:
		return "Update " + o.Target.String()
	case KindAddRelation:
		return fmt.Sprintf("Add relation: %s %s %s", o.From, strings.ReplaceAll(o.Relation, "_", " "), o.To)
	case KindLinkPage:
		return fmt.Sprintf("Link page %s to %s", o.PageID, o.WorkItem)
	case KindCreatePage:
		if o.WorkItem != nil {
			return "Create page " + t(o.Title) + " and link it to " + o.WorkItem.String()
		}
		return "Create page " + t(o.Title)
	case KindAddCriteria:
		return fmt.Sprintf("Add %d acceptance criteria to %s", len(o.Items), o.WorkItem)
	}
	return o.Kind
}

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// preview describes every operation. With live set (the proposal has not been decided) it compares with the current
// state: the before of each update, and whether the target changed since the proposal was made.
func (s *Service) preview(ctx context.Context, q dbtx, a tenant.Actor, plan Plan, base map[string]string, live bool) ([]OpView, error) {
	out := make([]OpView, 0, len(plan.Operations))
	for _, op := range plan.Operations {
		v := OpView{Ref: op.Ref, Kind: op.Kind, Summary: opSummary(op), Op: op, Changes: []Change{}, DependsOn: op.DependsOn()}
		if ts := op.itemTargets(); len(ts) > 0 && ts[0] != nil {
			v.Target = ts[0].String()
		}
		for _, key := range op.existingKeys() {
			if !live {
				break
			}
			snap, err := s.Items.SnapshotTx(ctx, q, a, key, false)
			switch {
			case err != nil && isRefusal(err):
				v.Stale, v.Problem = true, key+" is gone, or you can no longer change it"
			case err != nil:
				return nil, err
			case snap.Archived:
				v.Stale, v.Problem = true, key+" is archived"
			case op.Kind == KindUpdateItem && base[snap.Identifier] != snap.UpdatedAt.UTC().Format(time.RFC3339Nano):
				v.Stale, v.Problem = true, key+" changed after the proposal was made"
			}
			if op.Kind == KindUpdateItem && err == nil {
				v.Changes = updateChanges(op, snap)
			}
		}
		if op.Kind == KindUpdateItem && !live {
			v.Changes = updateChanges(op, workitems.Snapshot{})
			for i := range v.Changes {
				v.Changes[i].Before = ""
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// updateChanges lists what an update would change on the item as it is now.
func updateChanges(op Op, snap workitems.Snapshot) []Change {
	var l []Change
	add := func(field, before string, after *string) {
		if after != nil && *after != before {
			l = append(l, Change{field, before, *after})
		}
	}
	add("title", snap.Title, op.Title)
	add("description", snap.Description, op.Description)
	add("priority", snap.Priority, op.Priority)
	if op.State != nil && !strings.EqualFold(*op.State, snap.State) {
		l = append(l, Change{"state", snap.State, *op.State})
	}
	if len(op.AddLabels) > 0 || len(op.RemoveLabels) > 0 {
		after := finalLabels(snap.Labels, op.AddLabels, op.RemoveLabels)
		if strings.Join(after, ", ") != strings.Join(snap.Labels, ", ") {
			l = append(l, Change{"labels", strings.Join(snap.Labels, ", "), strings.Join(after, ", ")})
		}
	}
	if l == nil {
		l = []Change{}
	}
	return l
}

func finalLabels(cur, add, remove []string) []string {
	drop := map[string]bool{}
	for _, r := range remove {
		drop[strings.ToLower(strings.TrimSpace(r))] = true
	}
	var out []string
	have := map[string]bool{}
	for _, n := range append(append([]string{}, cur...), add...) {
		k := strings.ToLower(strings.TrimSpace(n))
		if !drop[k] && !have[k] {
			have[k] = true
			out = append(out, strings.TrimSpace(n))
		}
	}
	sort.Strings(out)
	return out
}

// ---- reject and apply ----

// Reject turns a proposal down. A rejected proposal can never be applied. Rejecting twice changes nothing.
func (s *Service) Reject(ctx context.Context, a tenant.Actor, id uuid.UUID) (Detail, error) {
	var out Detail
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := proposalsdb.New(tx)
		cur, err := q.GetForUpdate(ctx, proposalsdb.GetForUpdateParams{WorkspaceID: a.WorkspaceID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		if _, err := s.editor(ctx, tx, a, cur.ProjectID); err != nil {
			return err
		}
		switch cur.Status {
		case "applied":
			return httpx.Conflict("this proposal was applied already", map[string]string{"status": "applied"})
		case "proposed":
			if _, err := q.MarkRejected(ctx, proposalsdb.MarkRejectedParams{WorkspaceID: a.WorkspaceID, ID: id, DecidedBy: uuid.NullUUID{UUID: a.UserID, Valid: true}}); err != nil {
				return err
			}
			if err := audit.Record(ctx, tx, a.WorkspaceID, a.UserID, "proposal.rejected", "plan_proposal", id.String(), map[string]any{"title": cur.Title}); err != nil {
				return err
			}
		}
		row, err := q.Get(ctx, proposalsdb.GetParams{WorkspaceID: a.WorkspaceID, ID: id})
		if err != nil {
			return err
		}
		out, err = s.detail(ctx, tx, a, row)
		return err
	})
	return out, err
}

func staleErr(refs []string, msg string) *httpx.Error {
	return &httpx.Error{Status: http.StatusConflict, Code: "stale", Message: msg, Fields: map[string]string{"refs": strings.Join(refs, ", ")}}
}

func opErr(ref string, err error) error {
	var he *httpx.Error
	if errors.As(err, &he) {
		c := *he
		c.Message = "operation " + ref + ": " + he.Message
		if c.Code == "stale" {
			c.Fields = map[string]string{"refs": ref}
		}
		return &c
	}
	return err
}

// Apply runs the selected operations in ONE transaction, under the name of the person applying. The proposal row is
// locked first. Already applied: the stored result is returned and nothing runs again. Rejected: 409. A selected
// operation whose dependency is not selected: 422 naming the missing refs. A selected update whose target changed since
// the proposal was made: 409 naming the refs. Any failure rolls everything back.
func (s *Service) Apply(ctx context.Context, a tenant.Actor, id uuid.UUID, refs []string, key string) (Detail, error) {
	if len(key) > 100 {
		return Detail{}, httpx.Validation("invalid request", map[string]string{"idempotency_key": "at most 100 characters"})
	}
	var out Detail
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := proposalsdb.New(tx)
		cur, err := q.GetForUpdate(ctx, proposalsdb.GetForUpdateParams{WorkspaceID: a.WorkspaceID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		proj, err := s.editor(ctx, tx, a, cur.ProjectID)
		if err != nil {
			return err
		}
		switch cur.Status {
		case "applied":
			row, err := q.Get(ctx, proposalsdb.GetParams{WorkspaceID: a.WorkspaceID, ID: id})
			if err != nil {
				return err
			}
			out, err = s.detail(ctx, tx, a, row)
			return err
		case "rejected":
			return httpx.Conflict("this proposal was rejected and cannot be applied", map[string]string{"status": "rejected"})
		}
		plan, err := decodePlan(cur.Payload)
		if err != nil {
			return err
		}
		var base map[string]string
		_ = json.Unmarshal(cur.Base, &base)

		// What was selected.
		byRef := map[string]Op{}
		for _, op := range plan.Operations {
			byRef[op.Ref] = op
		}
		selected := map[string]bool{}
		var unknown []string
		for _, r := range refs {
			if _, ok := byRef[r]; !ok {
				unknown = append(unknown, r)
			}
			selected[r] = true
		}
		if len(selected) == 0 {
			return httpx.Validation("nothing selected", map[string]string{"refs": "select at least one operation"})
		}
		if len(unknown) > 0 {
			return httpx.Validation("unknown operations", map[string]string{"refs": "this proposal has no operation " + strings.Join(unknown, ", ")})
		}
		var missing []string
		for _, op := range plan.Operations {
			if !selected[op.Ref] {
				continue
			}
			for _, dep := range op.DependsOn() {
				if !selected[dep] {
					missing = append(missing, fmt.Sprintf("%s (needed by %s)", dep, op.Ref))
				}
			}
		}
		if len(missing) > 0 {
			return httpx.Validation("a selected operation needs one that is not selected", map[string]string{"refs": "select also: " + strings.Join(missing, ", ")})
		}

		// Targets that changed since the proposal was made.
		var stale []string
		for _, op := range plan.Operations {
			if !selected[op.Ref] || op.Kind != KindUpdateItem {
				continue
			}
			snap, err := s.Items.SnapshotTx(ctx, tx, a, op.Target.Key, true)
			if err != nil && !isRefusal(err) {
				return err
			}
			if err != nil || snap.Archived || base[snap.Identifier] != snap.UpdatedAt.UTC().Format(time.RFC3339Nano) {
				stale = append(stale, op.Ref)
			}
		}
		if len(stale) > 0 {
			return staleErr(stale, "A work item changed after this proposal was made. Nothing was applied; ask for a new proposal.")
		}

		res := Result{Applied: []Applied{}, Skipped: []string{}, LabelsCreated: []string{}, IdempotencyKey: key}
		ex := &executor{s: s, ctx: ctx, tx: tx, a: a, proj: proj, refItem: map[string]string{}, refPage: map[string]uuid.UUID{}, res: &res}
		if err := ex.run(plan, selected); err != nil {
			return err
		}
		for _, op := range plan.Operations {
			if !selected[op.Ref] {
				res.Skipped = append(res.Skipped, op.Ref)
			}
		}
		rj, _ := json.Marshal(res)
		if _, err := q.MarkApplied(ctx, proposalsdb.MarkAppliedParams{WorkspaceID: a.WorkspaceID, ID: id, Result: rj, DecidedBy: uuid.NullUUID{UUID: a.UserID, Valid: true}}); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, a.WorkspaceID, a.UserID, "proposal.applied", "plan_proposal", id.String(),
			map[string]any{"title": cur.Title, "applied": len(res.Applied), "skipped": len(res.Skipped)}); err != nil {
			return err
		}
		row, err := q.Get(ctx, proposalsdb.GetParams{WorkspaceID: a.WorkspaceID, ID: id})
		if err != nil {
			return err
		}
		out, err = s.detail(ctx, tx, a, row)
		return err
	})
	return out, err
}
