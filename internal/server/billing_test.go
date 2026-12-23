package server_test

import (
	"context"
	"crypto/md5" // #nosec G501 -- the test signs notifications the way the provider does
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"alur.work/v2/internal/platform/config"
)

func md5hex(parts ...string) string {
	sum := md5.Sum([]byte(strings.Join(parts, "|"))) // #nosec G401 -- see above
	return hex.EncodeToString(sum[:])
}

// fakePayssion answers /payment/create like the real thing and remembers what it was asked.
type fakePayssion struct {
	srv  *httptest.Server
	mu   sync.Mutex
	last url.Values
	fail bool
}

func newFakePayssion(t *testing.T) *fakePayssion {
	f := &fakePayssion{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		f.last = r.PostForm
		fail := f.fail
		f.mu.Unlock()
		if r.URL.Path != "/payment/create" || fail {
			_, _ = io.WriteString(w, `{"result_code":500}`)
			return
		}
		_, _ = io.WriteString(w, `{"result_code":200,"redirect_url":"https://pay.example/checkout/`+r.PostForm.Get("order_id")+`"}`)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

const (
	payKey    = "test-api-key"
	paySecret = "test-secret-key"
)

func withBilling(t *testing.T, f *fakePayssion, ops ...string) {
	configure = func(c *config.Config) {
		c.OperatorEmails = ops
		c.PublicSiteOrigins = []string{"https://alur.work"}
		if f != nil {
			c.PayssionAPIKey, c.PayssionSecretKey, c.PayssionMethod, c.PayssionBaseURL = payKey, paySecret, "paypal", f.srv.URL
		}
	}
	t.Cleanup(func() { configure = nil })
}

func payNotice(e *env, order, state, amount, currency string) int {
	form := url.Values{"pm_id": {"paypal"}, "amount": {amount}, "currency": {currency}, "order_id": {order}, "state": {state}}
	form.Set("notify_sig", md5hex(payKey, "paypal", amount, currency, order, state, paySecret))
	return post(e, form)
}

func post(e *env, form url.Values) int {
	res, err := http.Post(e.srv.URL+"/webhooks/payssion", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	return res.StatusCode
}

func rows(t *testing.T, e *env, q string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestContributionsByHandAndWhoMaySettle(t *testing.T) {
	withBilling(t, nil, "ops@example.com")
	e, login, _ := setup(t)
	ada, bob, ops := login("ada@example.com"), login("bob@example.com"), login("ops@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ws := "/api/v2/workspaces/acme"
	ada.do("POST", ws+"/invitations", map[string]any{"email": "bob@example.com", "role": "member"}, nil)
	bob.do("POST", "/api/v2/invitations/accept", map[string]any{"token": inviteToken(e, "bob@example.com")}, nil)

	// a new workspace is on trial, has paid nothing, and is asked for at least a dollar a month
	code, st := ada.do("GET", ws+"/billing", nil, nil)
	if code != 200 || st["status"] != "trial" || st["paid_until"] != nil || st["minimum_cents"] != float64(100) || st["enforced"] != false {
		t.Fatalf("status: %d %v", code, st)
	}

	// only owners and admins contribute, and the amount is checked
	if code, _ := bob.do("POST", ws+"/billing/contributions", map[string]any{"amount_cents": 500, "months": 1}, nil); code != 403 {
		t.Fatalf("a member contributing: %d", code)
	}
	for name, body := range map[string]map[string]any{
		"under the minimum": {"amount_cents": 99, "months": 1}, "minimum per month": {"amount_cents": 250, "months": 3},
		"no months": {"amount_cents": 500, "months": 0}, "too many months": {"amount_cents": 5000, "months": 25},
		"too large": {"amount_cents": 10_000_001, "months": 1}, "a fraction of a cent": {"amount_cents": 5.5, "months": 1},
		"unknown field": {"amount_cents": 500, "months": 1, "currency": "EUR"},
	} {
		if code, b := ada.do("POST", ws+"/billing/contributions", body, nil); code != 422 {
			t.Errorf("%s: %d %v", name, code, b)
		}
	}
	code, co := ada.do("POST", ws+"/billing/contributions", map[string]any{"amount_cents": 1500, "months": 3}, nil)
	c, _ := co["contribution"].(map[string]any)
	if code != 201 || c["status"] != "pending" || c["provider"] != "manual" || co["url"] != "" || c["amount_cents"] != float64(1500) {
		t.Fatalf("contribute: %d %v", code, co)
	}
	id := c["id"].(string)

	// a member sees the state but not the history
	if _, s := bob.do("GET", ws+"/billing", nil, nil); len(s["history"].([]any)) != 0 {
		t.Fatalf("a member must not see who paid what: %v", s)
	}
	if _, s := ada.do("GET", ws+"/billing", nil, nil); len(s["history"].([]any)) != 1 {
		t.Fatalf("the owner sees the history: %v", s)
	}

	// the operator pages do not exist for anyone else, not for a token of the operator either
	for name, p := range map[string]*person{"owner": ada, "member": bob} {
		for _, path := range []string{"/funding", "/contributions/pending", "/adoption"} {
			if code, _ := p.do("GET", "/api/v2/operator"+path, nil, nil); code != 404 {
				t.Errorf("%s %s = %d, want 404", name, path, code)
			}
		}
		if code, _ := p.do("POST", "/api/v2/operator/contributions/"+id+"/settle", map[string]any{"paid": true}, nil); code != 404 {
			t.Errorf("%s settling = %d, want 404", name, code)
		}
	}
	if code, _ := (&person{e: e, client: http.DefaultClient}).do("GET", "/api/v2/operator/funding", nil, nil); code != 401 {
		t.Errorf("anonymous operator call = %d", code)
	}
	ops.do("POST", "/api/v2/workspaces", map[string]string{"slug": "ops-ws", "name": "Ops"}, nil)
	_, tk := ops.do("POST", "/api/v2/tokens", map[string]any{"name": "agent", "workspace": "ops-ws", "scope": "write"}, nil)
	if code, _ := bearer(e, tk["token"].(string)).do("GET", "/api/v2/operator/funding", nil, nil); code != 404 {
		t.Errorf("an operator's API token reaches the operator pages: %d", code)
	}
	if code, _ := bearer(e, tk["token"].(string)).do("GET", "/api/v2/operator/adoption", nil, nil); code != 404 {
		t.Errorf("an operator's API token reaches the adoption numbers: %d", code)
	}

	// the operator sees how far workspaces get, as numbers that name no workspace and no person
	code, ad := ops.do("GET", "/api/v2/operator/adoption", nil, nil)
	if code != 200 || ad["workspaces"].(float64) < 2 || ad["activated"].(float64) != 0 || ad["with_colleague"].(float64) < 1 {
		t.Fatalf("adoption: %d %v", code, ad)
	}
	for k, v := range ad {
		if k == "cohorts" {
			continue // months and counts, checked by the cohort test
		}
		if _, isNumber := v.(float64); !isNumber {
			t.Errorf("adoption field %s is not a number: %v (the numbers must not name anyone)", k, v)
		}
	}

	// the operator sees it pending and settles it
	_, pend := ops.do("GET", "/api/v2/operator/contributions/pending", nil, nil)
	items := pend["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["workspace_slug"] != "acme" {
		t.Fatalf("pending: %v", pend)
	}
	if code, b := ops.do("POST", "/api/v2/operator/contributions/"+id+"/settle", map[string]any{}, nil); code != 422 {
		t.Fatalf("settle without saying paid: %d %v", code, b)
	}
	if code, b := ops.do("POST", "/api/v2/operator/contributions/"+id+"/settle", map[string]any{"paid": true}, nil); code != 200 || b["result"] != "applied" {
		t.Fatalf("settle: %d %v", code, b)
	}
	_, st = ada.do("GET", ws+"/billing", nil, nil)
	want := plusMonths(time.Now().UTC(), 3)
	if st["status"] != "active" || st["paid_until"] != want || st["paid_this_month"] != true {
		t.Fatalf("after settling: %v (want paid until %s)", st, want)
	}
	// settling again changes nothing: one payment, three months
	if code, b := ops.do("POST", "/api/v2/operator/contributions/"+id+"/settle", map[string]any{"paid": true}, nil); code != 200 || b["result"] != "duplicate" {
		t.Fatalf("second settle: %d %v", code, b)
	}
	if _, s2 := ada.do("GET", ws+"/billing", nil, nil); s2["paid_until"] != want {
		t.Fatalf("a repeat extended the time again: %v", s2)
	}
	if n := rows(t, e, `SELECT count(*) FROM audit_log WHERE action = 'billing.contribution_paid'`); n != 1 {
		t.Fatalf("one audit entry for one payment, got %d", n)
	}
	if code, _ := ops.do("POST", "/api/v2/operator/contributions/"+"00000000-0000-0000-0000-000000000000"+"/settle", map[string]any{"paid": true}, nil); code != 404 {
		t.Fatalf("an unknown contribution: %d", code)
	}

	// costs: the target is twice the cost, and a bad cost is refused
	if code, b := ops.do("PUT", "/api/v2/operator/funding/costs", map[string]any{"infra_cents": -1, "people_cents": 0, "support_cents": 0}, nil); code != 422 {
		t.Fatalf("negative cost: %d %v", code, b)
	}
	code, p := ops.do("PUT", "/api/v2/operator/funding/costs", map[string]any{"infra_cents": 20000, "people_cents": 50000, "support_cents": 10000}, nil)
	if code != 200 || p["target_cents"] != float64(160000) || p["collected_cents"] != float64(1500) || p["cost_share_cents"] != float64(750) || p["company_share_cents"] != float64(750) || p["contributors"] != float64(1) {
		t.Fatalf("costs: %d %v", code, p)
	}
	if code, p := ops.do("GET", "/api/v2/operator/funding", nil, nil); code != 200 || p["target_cents"] != float64(160000) {
		t.Fatalf("funding: %d %v", code, p)
	}
}

func TestPayssionPaymentsAreVerifiedAndAppliedOnce(t *testing.T) {
	fake := newFakePayssion(t)
	withBilling(t, fake, "ops@example.com")
	e, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ws := "/api/v2/workspaces/acme"
	contribute := func(cents, months int) (string, string) {
		code, co := ada.do("POST", ws+"/billing/contributions", map[string]any{"amount_cents": cents, "months": months}, nil)
		if code != 201 {
			t.Fatalf("contribute: %d %v", code, co)
		}
		return co["contribution"].(map[string]any)["id"].(string), co["url"].(string)
	}
	status := func(id string) string {
		var s string
		if err := e.pool.QueryRow(context.Background(), `SELECT status FROM contributions WHERE id = $1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	paidUntil := func() string {
		_, s := ada.do("GET", ws+"/billing", nil, nil)
		if s["paid_until"] == nil {
			return ""
		}
		return s["paid_until"].(string)
	}

	id, link := contribute(1250, 1)
	if link != "https://pay.example/checkout/"+id {
		t.Fatalf("the payer is sent to the provider's page: %q", link)
	}
	// what the provider was asked: the exact amount and a signature that is the documented one
	f := fake.last
	if f.Get("amount") != "12.50" || f.Get("currency") != "USD" || f.Get("order_id") != id ||
		f.Get("api_sig") != md5hex(payKey, "paypal", "12.50", "USD", id, paySecret) {
		t.Fatalf("create request: %v", f)
	}

	// a notification that fails its signature changes nothing and is refused
	bad := url.Values{"pm_id": {"paypal"}, "amount": {"12.50"}, "currency": {"USD"}, "order_id": {id}, "state": {"completed"}, "notify_sig": {strings.Repeat("0", 32)}}
	if code := post(e, bad); code != 400 {
		t.Fatalf("a forged notification: %d", code)
	}
	// so does a notification that was signed for something else
	other := url.Values{"pm_id": {"paypal"}, "amount": {"0.01"}, "currency": {"USD"}, "order_id": {id}, "state": {"completed"}, "notify_sig": {md5hex(payKey, "paypal", "12.50", "USD", id, "completed", paySecret)}}
	if code := post(e, other); code != 400 {
		t.Fatalf("a signature reused for another amount: %d", code)
	}
	if status(id) != "pending" || rows(t, e, `SELECT count(*) FROM payment_events`) != 0 {
		t.Fatal("a refused notification must leave no trace in the ledger")
	}
	// a signed notification in another currency is not ours
	if code := payNotice(e, id, "completed", "12.50", "EUR"); code != 400 || status(id) != "pending" {
		t.Fatalf("EUR: %d %s", code, status(id))
	}
	// the wrong amount is signed and genuine, but it is not this contribution: recorded, not applied
	if code := payNotice(e, id, "completed", "12.40", "USD"); code != 200 || status(id) != "pending" {
		t.Fatalf("a short payment: %d %s", code, status(id))
	}
	if n := rows(t, e, `SELECT count(*) FROM payment_events WHERE outcome = 'rejected_amount'`); n != 1 {
		t.Fatalf("the mismatch is recorded: %d", n)
	}
	// more than one decimal place is never rounded into a match
	if code := payNotice(e, id, "completed", "12.501", "USD"); code != 400 || status(id) != "pending" {
		t.Fatalf("a third decimal: %d", code)
	}
	// an order that is not ours is answered but touches nothing
	if code := payNotice(e, "not-a-uuid", "completed", "12.50", "USD"); code != 200 {
		t.Fatalf("unknown order: %d", code)
	}
	if code := payNotice(e, "11111111-1111-1111-1111-111111111111", "completed", "12.50", "USD"); code != 200 || status(id) != "pending" {
		t.Fatalf("unknown uuid: %d", code)
	}

	// a notification from the provider for a contribution that belongs to another provider (one meant to be
	// settled by hand) is signed and genuine, but it is not for the provider to settle
	var wsID string
	if err := e.pool.QueryRow(context.Background(), `SELECT id FROM workspaces WHERE slug = 'acme'`).Scan(&wsID); err != nil {
		t.Fatal(err)
	}
	manualID := "22222222-2222-2222-2222-222222222222"
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO contributions (id, workspace_id, amount_cents, months, provider) VALUES ($1, $2, 700, 1, 'manual')`, manualID, wsID); err != nil {
		t.Fatal(err)
	}
	if code := payNotice(e, manualID, "completed", "7.00", "USD"); code != 200 || status(manualID) != "pending" ||
		rows(t, e, `SELECT count(*) FROM payment_events WHERE outcome = 'rejected_provider'`) != 1 {
		t.Fatalf("a provider settling a manual contribution: %d %s", code, status(manualID))
	}

	// the real notification pays, once, however often the provider repeats it
	if code := payNotice(e, id, "pending", "12.50", "USD"); code != 200 || status(id) != "pending" {
		t.Fatalf("still waiting: %d %s", code, status(id))
	}
	for i := 0; i < 3; i++ {
		if code := payNotice(e, id, "completed", "12.50", "USD"); code != 200 {
			t.Fatalf("completed #%d: %d", i, code)
		}
	}
	want := plusMonths(time.Now().UTC(), 1)
	if status(id) != "paid" || paidUntil() != want {
		t.Fatalf("paid: %s until %s, want %s", status(id), paidUntil(), want)
	}
	if n := rows(t, e, `SELECT count(*) FROM payment_events WHERE contribution_id = $1 AND outcome = 'applied_paid'`, id); n != 1 {
		t.Fatalf("one payment, %d recorded", n)
	}
	// out of order: a "failed" that arrives after the payment must not undo it
	if code := payNotice(e, id, "failed", "12.50", "USD"); code != 200 || status(id) != "paid" || paidUntil() != want {
		t.Fatalf("a late failure undid a payment: %d %s %s", code, status(id), paidUntil())
	}
	// a chargeback reverses it: the status and the time paid for both go back
	if code := payNotice(e, id, "chargeback", "12.50", "USD"); code != 200 || status(id) != "refunded" {
		t.Fatalf("chargeback: %d %s", code, status(id))
	}
	if paidUntil() == want {
		t.Fatal("a refunded contribution must stop covering the workspace")
	}
	// and nothing brings it back: not a repeated payment, not a failure
	payNotice(e, id, "completed", "12.50", "USD")
	payNotice(e, id, "failed", "12.50", "USD")
	if status(id) != "refunded" {
		t.Fatalf("a refunded contribution came back: %s", status(id))
	}

	// failed first, paid later: the money did arrive, so it counts
	id2, _ := contribute(500, 1)
	payNotice(e, id2, "failed", "5.00", "USD")
	if status(id2) != "failed" {
		t.Fatalf("failed: %s", status(id2))
	}
	payNotice(e, id2, "completed", "5.00", "USD")
	if status(id2) != "paid" {
		t.Fatalf("a payment after a failure was ignored: %s", status(id2))
	}

	// a provider that is down fails the contribution instead of leaving it waiting forever
	fake.mu.Lock()
	fake.fail = true
	fake.mu.Unlock()
	if code, b := ada.do("POST", ws+"/billing/contributions", map[string]any{"amount_cents": 500, "months": 1}, nil); code != 502 || errCode(b) != "payment_unavailable" {
		t.Fatalf("provider down: %d %v", code, b)
	}
	if n := rows(t, e, `SELECT count(*) FROM contributions WHERE status = 'pending' AND provider = 'payssion'`); n != 0 {
		t.Fatalf("a contribution the provider never saw must not stay pending: %d", n)
	}

	// the ledger is append-only, even for the database role the server uses
	if _, err := e.pool.Exec(context.Background(), `UPDATE payment_events SET outcome = 'x'`); err == nil {
		t.Fatal("payment_events must not be updatable")
	}
	if _, err := e.pool.Exec(context.Background(), `DELETE FROM payment_events`); err == nil {
		t.Fatal("payment_events must not be deletable")
	}
	if _, err := e.pool.Exec(context.Background(), `TRUNCATE payment_events`); err == nil {
		t.Fatal("payment_events must not be truncatable")
	}
	// and money records outlive the workspace's data: an owner may delete the workspace (migration 078), but its
	// contributions and the ledger keep their rows and their workspace id for accounting
	before := rows(t, e, `SELECT count(*) FROM contributions c JOIN workspaces w ON w.id = c.workspace_id WHERE w.slug = 'acme'`)
	if before == 0 {
		t.Fatal("the test workspace should have contributions by now")
	}
	if _, err := e.pool.Exec(context.Background(), `DELETE FROM workspaces WHERE slug = 'acme'`); err != nil {
		t.Fatalf("an owner may delete a workspace that has contributions: %v", err)
	}
	if n := rows(t, e, `SELECT count(*) FROM workspaces WHERE slug = 'acme'`); n != 0 {
		t.Fatalf("the workspace is gone: %d left", n)
	}
	if after := rows(t, e, `SELECT count(*) FROM contributions WHERE workspace_id = $1`, wsID); after != before {
		t.Fatalf("contributions must outlive their workspace: %d before, %d after", before, after)
	}
	if n := rows(t, e, `SELECT count(*) FROM contributions WHERE id = $1::uuid OR id = $2::uuid OR id = $3::uuid`, id, id2, manualID); n != 3 {
		t.Fatalf("the money records outlived the wrong thing: %d of 3 contributions left", n)
	}
	if n := rows(t, e, `SELECT count(*) FROM payment_events WHERE contribution_id = $1`, id); n == 0 {
		t.Fatal("the payment ledger was deleted with the workspace")
	}
}

func TestWithoutAProviderTheWebhookDoesNotExist(t *testing.T) {
	withBilling(t, nil)
	e, _, _ := setup(t)
	if code := post(e, url.Values{"order_id": {"x"}}); code != 404 {
		t.Fatalf("webhook without a provider: %d", code)
	}
}

func TestPublicFundingNamesNoOneAndCachesAndSharesWithTheSite(t *testing.T) {
	withBilling(t, nil)
	e, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "secret-corp", "name": "Secret Corp"}, nil)

	get := func(path, origin string) (*http.Response, string) {
		req, _ := http.NewRequest("GET", e.srv.URL+path, nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}
	res, body := get("/api/v2/public/funding", "https://alur.work")
	if res.StatusCode != 200 || res.Header.Get("Cache-Control") != "public, max-age=60" || res.Header.Get("Access-Control-Allow-Origin") != "https://alur.work" ||
		res.Header.Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("public funding: %d %v %s", res.StatusCode, res.Header, body)
	}
	for _, leak := range []string{"secret", "Secret", "cost_", "carry"} {
		if strings.Contains(body, leak) {
			t.Fatalf("the public totals leak %q: %s", leak, body)
		}
	}
	if res, _ := get("/api/v2/public/funding", "https://evil.example"); res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("an origin that is not the site's must not be allowed")
	}
	// the v1 address and shape, for the site that still reads it
	res, body = get("/api/v1/public/funding", "https://alur.work")
	if res.StatusCode != 200 || !strings.Contains(body, `"target":`) || !strings.Contains(body, `"raised":`) || strings.Contains(body, "_cents") {
		t.Fatalf("v1 shape: %d %s", res.StatusCode, body)
	}
}

func TestAWorkspaceThatHasNotContributedIsReadOnlyButCanPay(t *testing.T) {
	configure = func(c *config.Config) { c.BillingEnforce, c.OperatorEmails = true, []string{"ops@example.com"} }
	t.Cleanup(func() { configure = nil })
	e, login, sql := setup(t)
	ada, ops := login("ada@example.com"), login("ops@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ws := "/api/v2/workspaces/acme"
	ada.do("POST", ws+"/projects", map[string]any{"identifier": "APP", "name": "App"}, nil)
	_, tk := ada.do("POST", "/api/v2/tokens", map[string]any{"name": "agent", "workspace": "acme", "scope": "write"}, nil)
	agent := bearer(e, tk["token"].(string))

	// during the trial everything works
	if code, _ := ada.do("POST", ws+"/projects/APP/work-items", map[string]any{"title": "one"}, nil); code != 201 {
		t.Fatalf("a write during the trial: %d", code)
	}
	if r := tool(t, agent, "create_work_item", map[string]any{"project": "APP", "title": "by agent"}); toolErrCode(r) != "" {
		t.Fatalf("an agent write during the trial: %v", r)
	}

	// the workspace is old, has never paid, and its grace period is over
	sql(`UPDATE workspaces SET created_at = now() - interval '60 days' WHERE slug = 'acme'`)
	_, st := ada.do("GET", ws+"/billing", nil, nil)
	if st["status"] != "read_only" || st["enforced"] != true {
		t.Fatalf("status: %v", st)
	}
	// every change is refused with 402 and its own code, through the API...
	for name, call := range map[string]func() (int, map[string]any){
		"create a work item": func() (int, map[string]any) {
			return ada.do("POST", ws+"/projects/APP/work-items", map[string]any{"title": "two"}, nil)
		},
		"edit a work item": func() (int, map[string]any) {
			return ada.do("PATCH", ws+"/projects/APP/work-items/1", map[string]any{"title": "x"}, nil)
		},
		"create a project": func() (int, map[string]any) {
			return ada.do("POST", ws+"/projects", map[string]any{"identifier": "B", "name": "B"}, nil)
		},
		"invite someone": func() (int, map[string]any) {
			return ada.do("POST", ws+"/invitations", map[string]any{"email": "x@example.com", "role": "member"}, nil)
		},
		"save a view": func() (int, map[string]any) {
			return ada.do("POST", ws+"/projects/APP/views", map[string]any{"name": "v"}, nil)
		},
		"write with a token": func() (int, map[string]any) {
			return agent.do("POST", ws+"/projects/APP/work-items", map[string]any{"title": "three"}, nil)
		},
	} {
		if code, b := call(); code != 402 || errCode(b) != "workspace_read_only" {
			t.Errorf("%s: %d %v, want 402 workspace_read_only", name, code, b)
		}
	}
	// ...and through MCP, before any approval is even asked for
	if code := toolErrCode(tool(t, agent, "create_work_item", map[string]any{"project": "APP", "title": "four"})); code != "workspace_read_only" {
		t.Errorf("an agent write: %q", code)
	}
	if code := toolErrCode(tool(t, agent, "archive_project", map[string]any{"project": "APP", "confirm": true})); code != "workspace_read_only" {
		t.Errorf("an agent archiving: %q (a blocked write must not ask a person to approve)", code)
	}
	// reading is untouched, and so is paying
	if code, l := ada.do("GET", ws+"/projects/APP/work-items", nil, nil); code != 200 || len(l["items"].([]any)) != 2 {
		t.Fatalf("reading a read-only workspace: %d %v", code, l)
	}
	if r := tool(t, agent, "list_work_items", map[string]any{"project": "APP"}); toolErrCode(r) != "" {
		t.Fatalf("an agent reading: %v", r)
	}
	code, co := ada.do("POST", ws+"/billing/contributions", map[string]any{"amount_cents": 300, "months": 1}, nil)
	if code != 201 {
		t.Fatalf("a read-only workspace must be able to contribute: %d %v", code, co)
	}
	// until the operator confirms the payment it stays read-only; then everything works again
	if code, _ := ada.do("POST", ws+"/projects/APP/work-items", map[string]any{"title": "five"}, nil); code != 402 {
		t.Fatalf("a pending contribution opened the workspace: %d", code)
	}
	id := co["contribution"].(map[string]any)["id"].(string)
	if code, b := ops.do("POST", "/api/v2/operator/contributions/"+id+"/settle", map[string]any{"paid": true}, nil); code != 200 {
		t.Fatalf("settle: %d %v", code, b)
	}
	if code, _ := ada.do("POST", ws+"/projects/APP/work-items", map[string]any{"title": "six"}, nil); code != 201 {
		t.Fatalf("paying must reopen the workspace: %d", code)
	}
	if r := tool(t, agent, "create_work_item", map[string]any{"project": "APP", "title": "seven"}); toolErrCode(r) != "" {
		t.Fatalf("an agent after paying: %v", r)
	}
}

func TestWithoutEnforcementNothingIsReadOnly(t *testing.T) {
	e, login, sql := setup(t)
	_ = e
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "APP", "name": "App"}, nil)
	sql(`UPDATE workspaces SET created_at = now() - interval '400 days' WHERE slug = 'acme'`)
	if code, _ := ada.do("POST", "/api/v2/workspaces/acme/projects/APP/work-items", map[string]any{"title": "x"}, nil); code != 201 {
		t.Fatalf("an old unpaid workspace while enforcement is off: %d", code)
	}
}

func TestAdoptionCohortsShowOnlyGroupsTooBigToPointAtAnyone(t *testing.T) {
	withBilling(t, nil, "ops@example.com")
	_, login, sql := setup(t)
	ada, ops := login("ada@example.com"), login("ops@example.com")
	cohorts := func() []any {
		code, ad := ops.do("GET", "/api/v2/operator/adoption", nil, nil)
		if code != 200 {
			t.Fatalf("adoption: %d", code)
		}
		return ad["cohorts"].([]any)
	}
	for i := 1; i <= 4; i++ {
		ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": fmt.Sprintf("ws-%d", i), "name": "W"}, nil)
	}
	if c := cohorts(); len(c) != 0 {
		t.Fatalf("four workspaces in a month are shown: %v", c)
	}
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "ws-5", "name": "W"}, nil)
	c := cohorts()
	if len(c) != 1 || c[0].(map[string]any)["workspaces"] != float64(5) || c[0].(map[string]any)["activated"] != float64(0) {
		t.Fatalf("five workspaces in a month: %v", c)
	}
	sql(`UPDATE workspaces SET created_at = '2020-01-15' WHERE slug = 'ws-5'`)
	if c := cohorts(); len(c) != 0 {
		t.Fatalf("a month of four and a month of one are shown: %v", c)
	}
}

// The provider may deliver the same notification again and again, and sometimes at once. However many arrive together,
// the money counts once: one ledger row, one paid contribution, one month added.
func TestTheSamePaymentNotificationArrivingManyTimesAtOnceCountsOnce(t *testing.T) {
	fake := newFakePayssion(t)
	withBilling(t, fake, "ops@example.com")
	e, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ws := "/api/v2/workspaces/acme"
	_, co := ada.do("POST", ws+"/billing/contributions", map[string]any{"amount_cents": 1250, "months": 1}, nil)
	id := co["contribution"].(map[string]any)["id"].(string)

	const many = 12
	var wg sync.WaitGroup
	codes := make([]int, many)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = payNotice(e, id, "completed", "12.50", "USD")
		}()
	}
	wg.Wait()
	for i, c := range codes {
		if c != 200 {
			t.Errorf("notification %d answered %d: the provider would retry a notification that was applied", i, c)
		}
	}
	if n := rows(t, e, `SELECT count(*) FROM payment_events`); n != 1 {
		t.Fatalf("%d ledger rows for one payment", n)
	}
	var status string
	_ = e.pool.QueryRow(context.Background(), `SELECT status FROM contributions WHERE id = $1`, id).Scan(&status)
	if status != "paid" {
		t.Fatalf("status %q", status)
	}
	if n := rows(t, e, `SELECT count(*) FROM contributions WHERE status = 'paid'`); n != 1 {
		t.Fatalf("%d paid contributions", n)
	}
	// a late duplicate after the fact changes nothing either
	if code := payNotice(e, id, "completed", "12.50", "USD"); code != 200 || rows(t, e, `SELECT count(*) FROM payment_events`) != 1 {
		t.Fatalf("a late duplicate: %d", code)
	}
}

// plusMonths is what the database does: the same day of a later month, or that month's last day when it has no such day
// (29 November plus three months is 28 February, where Go's AddDate would say 1 March). The tests that waited for a
// particular date failed on the days of the month that some later months do not have.
func plusMonths(t time.Time, n int) string {
	first := time.Date(t.Year(), t.Month()+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	day := t.Day()
	if day > last {
		day = last
	}
	return time.Date(first.Year(), first.Month(), day, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
}

func TestPlusMonthsClampsToTheEndOfAShorterMonthLikeTheDatabase(t *testing.T) {
	for _, c := range []struct {
		from string
		n    int
		want string
	}{
		{"2026-11-29", 3, "2027-02-28"}, {"2028-01-31", 1, "2028-02-29"}, {"2026-11-30", 3, "2027-02-28"},
		{"2026-01-31", 1, "2026-02-28"}, {"2026-05-31", 1, "2026-06-30"}, {"2026-11-28", 3, "2027-02-28"},
		{"2026-12-15", 1, "2027-01-15"}, {"2026-10-31", 4, "2027-02-28"},
	} {
		from, _ := time.Parse("2006-01-02", c.from)
		if got := plusMonths(from, c.n); got != c.want {
			t.Errorf("%s + %d months = %s, want %s", c.from, c.n, got, c.want)
		}
	}
}
