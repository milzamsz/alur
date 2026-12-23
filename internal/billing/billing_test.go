package billing

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"alur.work/v2/internal/platform/testdb"
	"alur.work/v2/internal/tenant"
)

func TestParseCentsIsExactAndStrict(t *testing.T) {
	ok := map[string]int64{"0.01": 1, "12.5": 1250, "12.50": 1250, "12": 1200, "100000.00": 10_000_000}
	for in, want := range ok {
		if got, good := ParseCents(in); !good || got != want {
			t.Errorf("%q = %d %v, want %d", in, got, good, want)
		}
	}
	for _, in := range []string{"", "-1", "+1", "1e3", "1.001", "1.", ".5", "1,5", " 1", "1 ", "0x10", "9999999999999.00", "NaN", "1.5.0"} {
		if _, good := ParseCents(in); good {
			t.Errorf("%q must be refused", in)
		}
	}
	for _, c := range []int64{1, 99, 100, 1250, 123456789} {
		if back, good := ParseCents(FormatCents(c)); !good || back != c {
			t.Errorf("%d does not survive format and parse: %d", c, back)
		}
	}
}

func TestCarryRaisesLowersAndForgives(t *testing.T) {
	if c, s := Carry(1000, 400, 0); c != 600 || s != 1 {
		t.Errorf("a shortfall is carried: %d %d", c, s)
	}
	if c, s := Carry(1000, 1300, 2); c != -300 || s != 0 {
		t.Errorf("a surplus lowers the next target and ends the streak: %d %d", c, s)
	}
	if c, s := Carry(1000, 1000, 1); c != 0 || s != 0 {
		t.Errorf("meeting the target: %d %d", c, s)
	}
	if c, s := Carry(1000, 0, ResetAfterMisses-1); c != 0 || s != 0 {
		t.Errorf("the third miss in a row forgives the shortfall: %d %d", c, s)
	}
}

func TestStateMachineNeverUndoesMoney(t *testing.T) {
	cases := []struct {
		status, outcome, next string
		apply                 bool
	}{
		{"pending", "paid", "paid", true}, {"failed", "paid", "paid", true}, {"paid", "paid", "paid", false}, {"refunded", "paid", "paid", false},
		{"pending", "failed", "failed", true}, {"paid", "failed", "failed", false}, {"refunded", "failed", "failed", false}, {"failed", "failed", "failed", false},
		{"paid", "refunded", "refunded", true}, {"pending", "refunded", "refunded", false}, {"failed", "refunded", "refunded", false}, {"refunded", "refunded", "refunded", false},
		{"pending", "pending", "", false}, {"paid", "weird", "", false},
	}
	for _, c := range cases {
		if next, apply := transition(c.status, c.outcome); next != c.next || apply != c.apply {
			t.Errorf("%s + %s = %q %v, want %q %v", c.status, c.outcome, next, apply, c.next, c.apply)
		}
	}
}

func d(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestTrialGraceAndReadOnlyDays(t *testing.T) {
	created := d("2026-01-01")
	trialEnd := d("2026-01-15")
	check := func(today, paid, want string) {
		t.Helper()
		var p *time.Time
		if paid != "" {
			v := d(paid)
			p = &v
		}
		if got, _, _ := resolve(created, p, d(today)); got != want {
			t.Errorf("created Jan 1, paid until %q, on %s: %s, want %s", paid, today, got, want)
		}
	}
	check("2026-01-01", "", StatusTrial)
	check(trialEnd.Format("2006-01-02"), "", StatusTrial) // the last day of the trial is still trial
	check("2026-01-16", "", StatusGrace)
	check("2026-01-29", "", StatusGrace) // 14 days of grace after the trial
	check("2026-01-30", "", StatusReadOnly)
	check("2026-03-01", "2026-03-10", StatusActive)
	check("2026-03-10", "2026-03-10", StatusActive) // paid through that day
	check("2026-03-11", "2026-03-10", StatusGrace)
	check("2026-03-24", "2026-03-10", StatusGrace) // 14 days of grace after what was paid
	check("2026-03-25", "2026-03-10", StatusReadOnly)
	// paying early inside the trial does not shorten it
	check("2026-01-10", "2026-01-12", StatusActive)
	check("2026-01-14", "2026-01-12", StatusTrial)
}

func TestPayssionSignaturesAndOutcomes(t *testing.T) {
	p := &Payssion{APIKey: "k", SecretKey: "s"}
	good := map[string]string{"pm_id": "paypal", "amount": "12.50", "currency": "USD", "order_id": "o1", "state": "completed"}
	good["notify_sig"] = sign("k", "paypal", "12.50", "USD", "o1", "completed", "s")
	n, err := p.Verify(good)
	if err != nil || n.Cents != 1250 || n.Outcome() != "paid" {
		t.Fatalf("verify: %v %+v", err, n)
	}
	upper := map[string]string{}
	for k, v := range good {
		upper[k] = v
	}
	upper["notify_sig"] = "" + upper["notify_sig"]
	for k, tweak := range map[string]func(map[string]string){
		"amount": func(m map[string]string) { m["amount"] = "12.51" }, "state": func(m map[string]string) { m["state"] = "failed" },
		"order": func(m map[string]string) { m["order_id"] = "o2" }, "pm": func(m map[string]string) { m["pm_id"] = "card" },
		"missing sig": func(m map[string]string) { delete(m, "notify_sig") }, "empty": func(m map[string]string) { clear(m) },
	} {
		m := map[string]string{}
		for kk, v := range good {
			m[kk] = v
		}
		tweak(m)
		if _, err := p.Verify(m); err == nil {
			t.Errorf("a notification with a changed %s must not verify", k)
		}
	}
	if _, err := (&Payssion{APIKey: "k", SecretKey: "other"}).Verify(good); err == nil {
		t.Error("a notification signed with another secret must not verify")
	}
	for state, want := range map[string]string{"completed": "paid", "failed": "failed", "expired": "failed", "cancelled_by_user": "failed", "refunded": "refunded", "chargeback": "refunded", "pending": "pending", "": "pending", "paid": "pending"} {
		if got := (Notification{State: state}).Outcome(); got != want {
			t.Errorf("state %q = %s, want %s", state, got, want)
		}
	}
}

// fixture makes a workspace with an owner and returns an actor for it.
func fixture(t *testing.T, s *Service, created string) tenant.Actor {
	t.Helper()
	ctx := context.Background()
	user, ws := uuid.New(), uuid.New()
	if _, err := s.Pool.Exec(ctx, `INSERT INTO users (id, email) VALUES ($1, $2)`, user, user.String()+"@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, `INSERT INTO workspaces (id, slug, name, created_by, created_at) VALUES ($1, $2, 'W', $3, $4)`, ws, "w"+ws.String()[:8], user, d(created)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1, $2, 'owner')`, ws, user); err != nil {
		t.Fatal(err)
	}
	return tenant.Actor{UserID: user, WorkspaceID: ws, Role: tenant.RoleOwner}
}

func TestMonthsCarryTheirShortfallAndForgiveItAfterThreeMisses(t *testing.T) {
	ctx := context.Background()
	now := d("2026-01-10")
	s := &Service{Pool: testdb.New(t), Now: func() time.Time { return now }}
	a := fixture(t, s, "2026-01-01")
	op := a.UserID

	// January: costs of 100.00 make a target of 200.00; 50.00 comes in
	p, err := s.SetCosts(ctx, op, 6000, 3000, 1000)
	if err != nil || p.TargetCents != 20000 {
		t.Fatalf("january: %v %+v", err, p)
	}
	pay := func(cents int64, when string) {
		t.Helper()
		if _, err := s.Pool.Exec(ctx, `INSERT INTO contributions (id, workspace_id, amount_cents, months, status, provider, paid_at) VALUES ($1, $2, $3, 1, 'paid', 'manual', $4)`,
			uuid.New(), a.WorkspaceID, cents, d(when).Add(12*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	pay(5000, "2026-01-20")
	// February copies the costs and carries the 150.00 shortfall: target 200 + 150
	now = d("2026-02-05")
	p, err = s.Current(ctx)
	if err != nil || p.Month != "2026-02" || p.CarryInCents != 15000 || p.TargetCents != 35000 || p.MissedStreak != 1 || p.CollectedCents != 0 {
		t.Fatalf("february: %v %+v", err, p)
	}
	// February is missed again, and so is March: a third miss in a row forgives the carry
	now = d("2026-03-05")
	p, _ = s.Current(ctx)
	if p.CarryInCents != 35000 || p.MissedStreak != 2 || p.TargetCents != 55000 {
		t.Fatalf("march: %+v", p)
	}
	now = d("2026-04-05")
	p, _ = s.Current(ctx)
	if p.CarryInCents != 0 || p.MissedStreak != 0 || p.TargetCents != 20000 {
		t.Fatalf("april forgives the shortfall: %+v", p)
	}
	// a surplus in April lowers May's target below twice the cost
	pay(30000, "2026-04-20")
	now = d("2026-05-05")
	p, _ = s.Current(ctx)
	if p.CarryInCents != -10000 || p.TargetCents != 10000 || p.MissedStreak != 0 {
		t.Fatalf("may: %+v", p)
	}
	// skipping the app for two months still walks through each month
	now = d("2026-07-05")
	p, _ = s.Current(ctx)
	if p.Month != "2026-07" || p.MissedStreak != 2 {
		t.Fatalf("july after silence: %+v", p)
	}
	// the costs are the operator's to set, and the setter is on record
	var by uuid.UUID
	if err := s.Pool.QueryRow(ctx, `SELECT updated_by FROM funding_periods WHERE month = '2026-01-01'`).Scan(&by); err != nil || by != op {
		t.Fatalf("who set the costs: %v %v", by, err)
	}
	// a negative target never happens
	if _, err := s.SetCosts(ctx, op, 0, 0, 0); err != nil {
		t.Fatal(err)
	}
	p, _ = s.Current(ctx)
	if p.TargetCents != max(p.CarryInCents, 0) {
		t.Fatalf("with no costs the target is only the carry, never below zero: %+v", p)
	}
}

func TestEnforcementTurnsAnUnpaidWorkspaceReadOnlyAndPayingReopensIt(t *testing.T) {
	ctx := context.Background()
	now := d("2026-01-10")
	s := &Service{Pool: testdb.New(t), Now: func() time.Time { return now }, Enforce: true}
	a := fixture(t, s, "2026-01-01")
	can := func(want bool, why string) {
		t.Helper()
		got, err := s.CanWrite(ctx, a.WorkspaceID)
		if err != nil || got != want {
			t.Fatalf("%s: can write = %v (%v), want %v", why, got, err, want)
		}
	}
	can(true, "in the trial")
	now = d("2026-01-29")
	can(true, "in the grace period")
	now = d("2026-01-30")
	can(false, "after the grace period")
	st, err := s.Status(ctx, a)
	if err != nil || st.Status != StatusReadOnly || !st.Enforced || st.PaidUntil != nil {
		t.Fatalf("status: %v %+v", err, st)
	}
	// contributing for two months opens it again, from today
	co, err := s.Contribute(ctx, a, 400, 2)
	if err != nil || co.Contribution.Provider != "manual" {
		t.Fatalf("contribute: %v %+v", err, co)
	}
	can(false, "a contribution that is only pending")
	if res, err := s.SettleByHand(ctx, a.UserID, co.Contribution.ID, true); err != nil || res != Applied {
		t.Fatalf("settle: %v %v", err, res)
	}
	can(true, "after paying")
	st, _ = s.Status(ctx, a)
	if st.Status != StatusActive || *st.PaidUntil != "2026-03-30" {
		t.Fatalf("paid for two months from Jan 30: %+v", st)
	}
	// paying again extends from the end of what was paid, not from today
	co2, _ := s.Contribute(ctx, a, 100, 1)
	_, _ = s.SettleByHand(ctx, a.UserID, co2.Contribution.ID, true)
	if st, _ = s.Status(ctx, a); *st.PaidUntil != "2026-04-30" {
		t.Fatalf("paying ahead stacks: %+v", st)
	}
	// and with enforcement off nothing is ever read-only
	s.Enforce = false
	now = d("2030-01-01")
	can(true, "enforcement off")
	// a failed settlement by hand changes no dates
	co3, _ := s.Contribute(ctx, a, 100, 1)
	if res, err := s.SettleByHand(ctx, a.UserID, co3.Contribution.ID, false); err != nil || res != Applied {
		t.Fatalf("fail by hand: %v %v", err, res)
	}
	if st, _ = s.Status(ctx, a); *st.PaidUntil != "2026-04-30" {
		t.Fatalf("a failed contribution moved the date: %+v", st)
	}
}
