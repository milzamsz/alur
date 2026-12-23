package billing

import (
	"context"
	"crypto/md5" // #nosec G501 -- Payssion's signature scheme is md5; it is only used to check what the provider sent
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Payssion talks to the Payssion payment API. The request shapes and both signatures follow Payssion's
// official PHP SDK (lib/PayssionClient.php and samples/sample_postback.php):
//
//   - create: POST {base}/payment/create, form encoded, with
//     api_sig = md5(api_key|pm_id|amount|currency|order_id|secret_key). A good answer has result_code 200
//     and a redirect_url.
//   - notification: Payssion posts pm_id, amount, currency, order_id, state and
//     notify_sig = md5(api_key|pm_id|amount|currency|order_id|state|secret_key). State "completed" is paid.
type Payssion struct {
	APIKey, SecretKey string
	PaymentMethod     string
	BaseURL           string // LivePayssionURL or SandboxPayssionURL
	ReturnURL         string
	HTTP              *http.Client
}

const (
	LivePayssionURL    = "https://www.payssion.com/api/v1/"
	SandboxPayssionURL = "http://sandbox.payssion.com/api/v1/"
)

var (
	ErrCreate    = errors.New("payssion: payment could not be created")
	ErrSignature = errors.New("payssion: bad notification signature")
)

func sign(parts ...string) string {
	sum := md5.Sum([]byte(strings.Join(parts, "|"))) // #nosec G401 -- the provider's scheme, see above
	return hex.EncodeToString(sum[:])
}

// FormatCents writes US cents the way Payssion takes and signs them: "12.50".
func FormatCents(cents int64) string { return fmt.Sprintf("%d.%02d", cents/100, cents%100) }

var amountRE = regexp.MustCompile(`^(\d{1,12})(?:\.(\d{1,2}))?$`)

// ParseCents reads "12.5" or "12.50" as 1250 exactly. Anything else, such as a third decimal, an exponent or a
// sign, is refused: money is never rounded.
func ParseCents(s string) (int64, bool) {
	m := amountRE.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	whole, _ := strconv.ParseInt(m[1], 10, 64)
	frac := m[2]
	for len(frac) < 2 {
		frac += "0"
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	return whole*100 + f, true
}

func (p *Payssion) Name() string { return "payssion" }

// Checkout starts a payment for the contribution and returns the page to pay on.
func (p *Payssion) Checkout(ctx context.Context, orderID string, cents int64, description string) (string, error) {
	amount := FormatCents(cents)
	form := url.Values{
		"api_key": {p.APIKey}, "pm_id": {p.PaymentMethod}, "amount": {amount}, "currency": {"USD"},
		"description": {description}, "order_id": {orderID}, "return_url": {p.ReturnURL},
		"api_sig": {sign(p.APIKey, p.PaymentMethod, amount, "USD", orderID, p.SecretKey)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.BaseURL, "/")+"/payment/create", strings.NewReader(form.Encode())) // #nosec G704 -- the base URL is operator configuration, never user input
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := p.HTTP
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := client.Do(req) // #nosec G704 -- the base URL is operator configuration, never user input
	if err != nil {
		return "", ErrCreate
	}
	defer resp.Body.Close()
	var answer struct {
		ResultCode  json.Number `json:"result_code"`
		RedirectURL string      `json:"redirect_url"`
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if json.Unmarshal(body, &answer) != nil || answer.ResultCode.String() != "200" || !strings.HasPrefix(answer.RedirectURL, "https://") && !strings.HasPrefix(answer.RedirectURL, "http://") {
		return "", ErrCreate
	}
	return answer.RedirectURL, nil
}

// Notification is a signed notification from the provider.
type Notification struct {
	OrderID string
	State   string
	Cents   int64
}

// Verify checks the signature of a notification and reads it. The amount must be an exact US dollar amount.
func (p *Payssion) Verify(values map[string]string) (*Notification, error) {
	want := sign(p.APIKey, values["pm_id"], values["amount"], values["currency"], values["order_id"], values["state"], p.SecretKey)
	if subtle.ConstantTimeCompare([]byte(want), []byte(strings.ToLower(values["notify_sig"]))) != 1 {
		return nil, ErrSignature
	}
	if values["currency"] != "USD" {
		return nil, ErrSignature
	}
	cents, ok := ParseCents(values["amount"])
	if !ok || cents <= 0 {
		return nil, ErrSignature
	}
	return &Notification{OrderID: values["order_id"], State: values["state"], Cents: cents}, nil
}

// Outcome maps the provider's state to what it means for a contribution.
func (n Notification) Outcome() string {
	switch n.State {
	case "completed":
		return "paid"
	case "failed", "expired", "error", "cancelled", "cancelled_by_user", "rejected_by_bank":
		return "failed"
	case "refunded", "chargeback":
		return "refunded"
	}
	return "pending" // still waiting: nothing to apply
}
