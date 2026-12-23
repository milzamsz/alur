// Package billing is the funding ("urunan") model: every feature is open to every workspace, and workspaces
// chip in toward one monthly target.
//
//   - The monthly target is twice the operating cost plus what was carried in. Half of a contribution covers
//     cost, half belongs to the company.
//   - A shortfall raises the next target and a surplus lowers it. After three months in a row below target,
//     the carried shortfall is forgiven.
//   - Contributing is required after a 14 day trial. The amount is free, at least 1 USD per month. A
//     workspace that stops is read-only after a 14 day grace period.
//
// Every amount is an integer count of US cents. A payment changes state only inside one transaction that
// also writes the notification into payment_events, so a repeated notification changes nothing.
package billing

import (
	"context"
	"errors"
	"fmt"
	"github.com/go-chi/chi/v5"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/audit"
	"alur.work/v2/internal/billing/billingdb"
	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

const (
	MinimumPerMonth  = 100 // US cents
	MaximumTotal     = 10_000_000
	TrialDays        = 14
	GraceDays        = 14
	ResetAfterMisses = 3
)

// Workspace states.
const (
	StatusTrial    = "trial"
	StatusActive   = "active"
	StatusGrace    = "grace"
	StatusReadOnly = "read_only"
)

// Provider starts a payment and says where to send the payer. A nil provider means manual settlement.
type Provider interface {
	Name() string
	Checkout(ctx context.Context, orderID string, cents int64, description string) (url string, err error)
}

// EventSink records a domain event in the caller's transaction.
type EventSink interface {
	Emit(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, eventType string, payload any) error
}

// Service holds the funding use cases.
type Service struct {
	Pool     *pgxpool.Pool
	Provider Provider // nil: contributions are settled by an operator
	Events   EventSink
	// Enforce makes a workspace without a contribution read-only after its grace period.
	Enforce bool
	// Now is the clock; nil means time.Now. Tests set it.
	Now func() time.Time
	// OperatorExtra adds routes to the operators' area, behind the same rule: an operator's browser session only.
	OperatorExtra func(r chi.Router)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func monthStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}
func day(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
func date(t time.Time) string   { return t.Format("2006-01-02") }
func pgDate(t time.Time) pgtype.Date {
	return pgtype.Date{Time: day(t), Valid: true}
}

// Period is one month of the funding ledger.
type Period struct {
	Month             string `json:"month"`
	CostInfraCents    int64  `json:"cost_infra_cents"`
	CostPeopleCents   int64  `json:"cost_people_cents"`
	CostSupportCents  int64  `json:"cost_support_cents"`
	CarryInCents      int64  `json:"carry_in_cents"`
	MissedStreak      int    `json:"missed_streak"`
	TargetCents       int64  `json:"target_cents"`
	CollectedCents    int64  `json:"collected_cents"`
	CostShareCents    int64  `json:"cost_share_cents"`
	CompanyShareCents int64  `json:"company_share_cents"`
	DaysLeft          int    `json:"days_left"`
	Contributors      int    `json:"contributors"`
}

func cost(p billingdb.FundingPeriod) int64 {
	return p.CostInfraCents + p.CostPeopleCents + p.CostSupportCents
}
func target(p billingdb.FundingPeriod) int64 { return max(2*cost(p)+p.CarryInCents, 0) }

// Carry is what a closed month hands to the next: the carried amount and the streak of missed months. The
// third miss in a row forgives the shortfall.
func Carry(target, collected int64, streak int) (carry int64, nextStreak int) {
	if collected >= target {
		return target - collected, 0
	}
	if streak+1 >= ResetAfterMisses {
		return 0, 0
	}
	return target - collected, streak + 1
}

// ensurePeriod returns the period of a month. Missing months are created in order, each copying the costs of
// the one before and carrying its shortfall or surplus.
func (s *Service) ensurePeriod(ctx context.Context, q *billingdb.Queries, month time.Time) (billingdb.FundingPeriod, error) {
	cur, err := q.GetPeriod(ctx, pgDate(month))
	if err == nil {
		return cur, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return cur, err
	}
	last, err := q.LastPeriodBefore(ctx, pgDate(month))
	if errors.Is(err, pgx.ErrNoRows) {
		if err := q.InsertPeriod(ctx, billingdb.InsertPeriodParams{Month: pgDate(month)}); err != nil {
			return cur, err
		}
		return q.GetPeriod(ctx, pgDate(month))
	}
	if err != nil {
		return cur, err
	}
	for m := last.Month.Time; m.Before(month); m = m.AddDate(0, 1, 0) {
		got, err := q.Collected(ctx, billingdb.CollectedParams{PaidAt: pgTime(m), PaidAt_2: pgTime(m.AddDate(0, 1, 0))})
		if err != nil {
			return cur, err
		}
		carry, streak := Carry(target(last), got.Total, int(last.MissedStreak))
		next := billingdb.FundingPeriod{Month: pgDate(m.AddDate(0, 1, 0)), CostInfraCents: last.CostInfraCents, CostPeopleCents: last.CostPeopleCents,
			CostSupportCents: last.CostSupportCents, CarryInCents: carry, MissedStreak: int32(streak)} // #nosec G115 -- the streak is below ResetAfterMisses
		if err := q.InsertPeriod(ctx, billingdb.InsertPeriodParams{Month: next.Month, CostInfraCents: next.CostInfraCents, CostPeopleCents: next.CostPeopleCents,
			CostSupportCents: next.CostSupportCents, CarryInCents: next.CarryInCents, MissedStreak: next.MissedStreak}); err != nil {
			return cur, err
		}
		last = next
	}
	return q.GetPeriod(ctx, pgDate(month))
}

func pgTime(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func (s *Service) period(ctx context.Context, q *billingdb.Queries, now time.Time) (*Period, error) {
	month := monthStart(now)
	row, err := s.ensurePeriod(ctx, q, month)
	if err != nil {
		return nil, err
	}
	got, err := q.Collected(ctx, billingdb.CollectedParams{PaidAt: pgTime(month), PaidAt_2: pgTime(month.AddDate(0, 1, 0))})
	if err != nil {
		return nil, err
	}
	p := &Period{Month: month.Format("2006-01"), CostInfraCents: row.CostInfraCents, CostPeopleCents: row.CostPeopleCents, CostSupportCents: row.CostSupportCents,
		CarryInCents: row.CarryInCents, MissedStreak: int(row.MissedStreak), TargetCents: target(row), CollectedCents: got.Total, Contributors: int(got.Contributors),
		DaysLeft: int(month.AddDate(0, 1, 0).Sub(now).Hours()/24) + 1}
	p.CostShareCents = p.CollectedCents / 2
	p.CompanyShareCents = p.CollectedCents - p.CostShareCents
	return p, nil
}

// Current is the running month.
func (s *Service) Current(ctx context.Context) (*Period, error) {
	var out *Period
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) (err error) {
		out, err = s.period(ctx, billingdb.New(tx), s.now())
		return err
	})
	return out, err
}

// SetCosts sets the operating costs of the running month. Only operators call it.
func (s *Service) SetCosts(ctx context.Context, operator uuid.UUID, infra, people, support int64) (*Period, error) {
	if infra < 0 || people < 0 || support < 0 || infra > MaximumTotal*100 || people > MaximumTotal*100 || support > MaximumTotal*100 {
		return nil, httpx.Validation("invalid costs", map[string]string{"costs": "each at least 0 and a sane amount, in cents"})
	}
	var out *Period
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := billingdb.New(tx)
		if _, err := s.ensurePeriod(ctx, q, monthStart(s.now())); err != nil {
			return err
		}
		if err := q.SetCosts(ctx, billingdb.SetCostsParams{Month: pgDate(monthStart(s.now())), CostInfraCents: infra, CostPeopleCents: people, CostSupportCents: support, UpdatedBy: uuid.NullUUID{UUID: operator, Valid: true}}); err != nil {
			return err
		}
		var err error
		out, err = s.period(ctx, q, s.now())
		return err
	})
	return out, err
}

// Contribution is the API shape of a contribution.
type Contribution struct {
	ID          uuid.UUID  `json:"id"`
	AmountCents int64      `json:"amount_cents"`
	Months      int        `json:"months"`
	Status      string     `json:"status"`
	Provider    string     `json:"provider"`
	CreatedAt   time.Time  `json:"created_at"`
	PaidAt      *time.Time `json:"paid_at"`
}

func view(c billingdb.Contribution) Contribution {
	out := Contribution{ID: c.ID, AmountCents: c.AmountCents, Months: int(c.Months), Status: c.Status, Provider: c.Provider, CreatedAt: c.CreatedAt}
	if c.PaidAt.Valid {
		t := c.PaidAt.Time
		out.PaidAt = &t
	}
	return out
}

// Status is what a workspace sees about its own funding.
type Status struct {
	Status         string         `json:"status"`
	TrialEndsAt    string         `json:"trial_ends_at"`
	PaidUntil      *string        `json:"paid_until"`
	ReadOnlyFrom   string         `json:"read_only_from"`
	SuggestedCents int64          `json:"suggested_cents"`
	MinimumCents   int64          `json:"minimum_cents"`
	PaidThisMonth  bool           `json:"paid_this_month"`
	Enforced       bool           `json:"enforced"`
	History        []Contribution `json:"history"`
}

// resolve says where a workspace stands on a given day.
func resolve(created time.Time, paidUntil *time.Time, today time.Time) (state string, trialEnd, readOnlyFrom time.Time) {
	trialEnd = day(created).AddDate(0, 0, TrialDays)
	covered := trialEnd
	if paidUntil != nil && paidUntil.After(covered) {
		covered = *paidUntil
	}
	readOnlyFrom = covered.AddDate(0, 0, GraceDays+1)
	switch {
	case paidUntil != nil && !today.After(*paidUntil):
		state = StatusActive
	case !today.After(trialEnd):
		state = StatusTrial
	case today.Before(readOnlyFrom):
		state = StatusGrace
	default:
		state = StatusReadOnly
	}
	return
}

func (s *Service) paidUntil(ctx context.Context, q *billingdb.Queries, ws uuid.UUID) (*time.Time, error) {
	d, err := q.GetPaidUntil(ctx, ws)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d.Time, nil
}

// Status resolves the funding state of the actor's workspace. Only owners and admins see the history.
func (s *Service) Status(ctx context.Context, a tenant.Actor) (*Status, error) {
	q := billingdb.New(s.Pool)
	ws, err := q.WorkspaceCreatedAt(ctx, a.WorkspaceID)
	if err != nil {
		return nil, err
	}
	paid, err := s.paidUntil(ctx, q, a.WorkspaceID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	state, trialEnd, readOnly := resolve(ws.CreatedAt, paid, day(now))
	out := &Status{Status: state, TrialEndsAt: date(trialEnd), ReadOnlyFrom: date(readOnly), MinimumCents: MinimumPerMonth, Enforced: s.Enforce, History: []Contribution{}}
	if paid != nil {
		v := date(*paid)
		out.PaidUntil = &v
	}
	var period *Period
	if err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) (err error) { period, err = s.period(ctx, billingdb.New(tx), now); return err }); err != nil {
		return nil, err
	}
	members, err := q.CountMembers(ctx, a.WorkspaceID)
	if err != nil {
		return nil, err
	}
	all, err := q.CountAllMembers(ctx)
	if err != nil {
		return nil, err
	}
	out.SuggestedCents = MinimumPerMonth
	if all > 0 {
		out.SuggestedCents = max(period.TargetCents*members/all, MinimumPerMonth)
	}
	rows, err := q.ListContributions(ctx, a.WorkspaceID)
	if err != nil {
		return nil, err
	}
	month := monthStart(now)
	for _, c := range rows {
		if c.Status == "paid" && c.PaidAt.Valid && !c.PaidAt.Time.Before(month) {
			out.PaidThisMonth = true
		}
		if a.Staff() {
			out.History = append(out.History, view(c))
		}
	}
	return out, nil
}

// ErrReadOnly says a workspace may not change data until it contributes.
var ErrReadOnly = &httpx.Error{Status: 402, Code: "workspace_read_only", Message: "this workspace is read-only until it contributes"}

// CanWrite reports whether the workspace may change data. Always true while enforcement is off.
func (s *Service) CanWrite(ctx context.Context, ws uuid.UUID) (bool, error) {
	if !s.Enforce {
		return true, nil
	}
	q := billingdb.New(s.Pool)
	row, err := q.WorkspaceCreatedAt(ctx, ws)
	if err != nil {
		return false, err
	}
	paid, err := s.paidUntil(ctx, q, ws)
	if err != nil {
		return false, err
	}
	state, _, _ := resolve(row.CreatedAt, paid, day(s.now()))
	return state != StatusReadOnly, nil
}

// Checkout is a started contribution and where to pay it.
type Checkout struct {
	Contribution Contribution `json:"contribution"`
	URL          string       `json:"url"`
}

// Contribute starts a contribution. Only owners and admins contribute for a workspace. The row exists before
// the provider is called, so a payment that completes after a crash still has a record to land on.
func (s *Service) Contribute(ctx context.Context, a tenant.Actor, cents int64, months int) (*Checkout, error) {
	if !a.Staff() {
		return nil, httpx.Forbidden("only owners and admins can contribute for the workspace")
	}
	if months < 1 || months > 24 {
		return nil, httpx.Validation("invalid contribution", map[string]string{"months": "between 1 and 24"})
	}
	if cents < int64(months)*MinimumPerMonth || cents > MaximumTotal {
		return nil, httpx.Validation("invalid contribution", map[string]string{"amount_cents": fmt.Sprintf("at least %d per month, at most %d", MinimumPerMonth, MaximumTotal)})
	}
	provider := "manual"
	if s.Provider != nil {
		provider = s.Provider.Name()
	}
	id := uuid.New()
	q := billingdb.New(s.Pool)
	row, err := q.InsertContribution(ctx, billingdb.InsertContributionParams{ID: id, WorkspaceID: a.WorkspaceID, AmountCents: cents, Months: int32(months),
		Provider: provider, ProviderRef: id.String(), CreatedBy: uuid.NullUUID{UUID: a.UserID, Valid: true}})
	if err != nil {
		return nil, err
	}
	out := &Checkout{Contribution: view(row)}
	if s.Provider == nil {
		return out, nil
	}
	ws, err := q.WorkspaceCreatedAt(ctx, a.WorkspaceID)
	if err != nil {
		return nil, err
	}
	url, err := s.Provider.Checkout(ctx, id.String(), cents, "alur.work contribution for "+ws.Name)
	if err != nil {
		_ = q.MarkFailed(ctx, billingdb.MarkFailedParams{ID: id})
		return nil, &httpx.Error{Status: 502, Code: "payment_unavailable", Message: "the payment provider could not start the payment"}
	}
	out.URL = url
	return out, nil
}

// Settlement is what happened to a notification.
type Settlement string

const (
	Applied   Settlement = "applied"
	Duplicate Settlement = "duplicate"
	Ignored   Settlement = "ignored"  // a valid notification that must not change anything, such as paid after refunded
	Rejected  Settlement = "rejected" // a signed notification that does not match the contribution
)

// Settle applies a verified outcome ("paid", "failed" or "refunded") to a contribution, once per
// (provider, event key). amountCents is what the notifier says was paid: it must equal the contribution.
// operator is the person who settled it by hand, or uuid.Nil for a provider notification.
func (s *Service) Settle(ctx context.Context, provider, eventKey, state, outcome string, id uuid.UUID, amountCents int64, operator uuid.UUID) (Settlement, error) {
	result := Applied
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := billingdb.New(tx)
		c, err := q.LockContribution(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			result = Rejected
			_, err := q.InsertPaymentEvent(ctx, billingdb.InsertPaymentEventParams{Provider: provider, EventKey: eventKey, State: state, AmountCents: amountCents, Outcome: "rejected_unknown_order"})
			return ignoreNoRows(err)
		}
		if err != nil {
			return err
		}
		record := func(outcome string) (bool, error) {
			_, err := q.InsertPaymentEvent(ctx, billingdb.InsertPaymentEventParams{Provider: provider, EventKey: eventKey, ContributionID: uuid.NullUUID{UUID: id, Valid: true},
				State: state, AmountCents: amountCents, Outcome: outcome})
			if errors.Is(err, pgx.ErrNoRows) {
				return false, nil // the key exists: this notification was handled before
			}
			return err == nil, err
		}
		switch {
		case c.Provider != provider:
			result = Rejected
			_, err := record("rejected_provider")
			return err
		case amountCents != c.AmountCents:
			result = Rejected
			_, err := record("rejected_amount")
			return err
		}
		next, apply := transition(c.Status, outcome)
		if !apply {
			result = Ignored
			if next == "" { // an unknown or "still waiting" outcome
				_, err := record("ignored_" + outcome)
				return err
			}
			fresh, err := record("ignored_" + outcome + "_after_" + c.Status)
			if err == nil && !fresh {
				result = Duplicate
			}
			return err
		}
		fresh, err := record("applied_" + next)
		if err != nil {
			return err
		}
		if !fresh {
			result = Duplicate
			return nil
		}
		now := s.now()
		by := uuid.NullUUID{UUID: operator, Valid: operator != uuid.Nil}
		switch next {
		case "paid":
			if _, err := s.ensurePeriod(ctx, q, monthStart(now)); err != nil {
				return err
			}
			if err := q.MarkPaid(ctx, billingdb.MarkPaidParams{ID: id, PaidAt: pgTime(now), SettledBy: by}); err != nil {
				return err
			}
			if err := q.ExtendPaidUntil(ctx, billingdb.ExtendPaidUntilParams{WorkspaceID: c.WorkspaceID, Today: pgDate(now), Months: c.Months}); err != nil {
				return err
			}
		case "failed":
			if err := q.MarkFailed(ctx, billingdb.MarkFailedParams{ID: id, SettledBy: by}); err != nil {
				return err
			}
		case "refunded":
			if err := q.MarkRefunded(ctx, billingdb.MarkRefundedParams{ID: id, RefundedAt: pgTime(now), SettledBy: by}); err != nil {
				return err
			}
			if err := q.ShortenPaidUntil(ctx, billingdb.ShortenPaidUntilParams{WorkspaceID: c.WorkspaceID, Months: c.Months}); err != nil {
				return err
			}
		}
		if err := audit.Record(ctx, tx, c.WorkspaceID, operator, "billing.contribution_"+next, "contribution", id.String(),
			map[string]any{"amount_cents": c.AmountCents, "months": c.Months, "provider": provider, "state": state}); err != nil {
			return err
		}
		if s.Events != nil {
			return s.Events.Emit(ctx, tx, c.WorkspaceID, "contribution."+next, map[string]any{"contribution_id": id, "amount_cents": c.AmountCents, "months": c.Months})
		}
		return nil
	})
	return result, err
}

func ignoreNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

// transition is the state machine. paid and refunded are never undone by a late "failed"; a late "paid" after
// "failed" is accepted (the money did arrive); nothing leaves "refunded".
func transition(status, outcome string) (next string, apply bool) {
	switch outcome {
	case "paid":
		switch status {
		case "pending", "failed":
			return "paid", true
		}
		return "paid", false
	case "failed":
		if status == "pending" {
			return "failed", true
		}
		return "failed", false
	case "refunded":
		if status == "paid" {
			return "refunded", true
		}
		return "refunded", false
	}
	return "", false
}

// PendingContribution is a contribution waiting for payment, for operators.
type PendingContribution struct {
	Contribution
	WorkspaceID   uuid.UUID `json:"workspace_id"`
	WorkspaceName string    `json:"workspace_name"`
	WorkspaceSlug string    `json:"workspace_slug"`
}

// Pending lists what waits for payment.
func (s *Service) Pending(ctx context.Context) ([]PendingContribution, error) {
	rows, err := billingdb.New(s.Pool).ListPending(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PendingContribution, 0, len(rows))
	for _, r := range rows {
		c := billingdb.Contribution{ID: r.ID, AmountCents: r.AmountCents, Months: r.Months, Status: r.Status, Provider: r.Provider, CreatedAt: r.CreatedAt, PaidAt: r.PaidAt}
		out = append(out, PendingContribution{Contribution: view(c), WorkspaceID: r.WorkspaceID, WorkspaceName: r.WorkspaceName, WorkspaceSlug: r.WorkspaceSlug})
	}
	return out, nil
}

// SettleByHand lets an operator confirm (or fail) a contribution outside a provider, such as a bank transfer.
func (s *Service) SettleByHand(ctx context.Context, operator uuid.UUID, id uuid.UUID, paid bool) (Settlement, error) {
	q := billingdb.New(s.Pool)
	c, err := q.GetContribution(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", httpx.NotFound()
	}
	if err != nil {
		return "", err
	}
	state, outcome := "settled_by_operator", "paid"
	if !paid {
		state, outcome = "failed_by_operator", "failed"
	}
	return s.Settle(ctx, c.Provider, "operator|"+id.String()+"|"+outcome, state, outcome, id, c.AmountCents, operator)
}
