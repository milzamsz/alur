// Package config reads process configuration from the environment.
package config

import (
	"alur.work/v2/internal/platform/storage"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Values of APP_ENV.
const (
	EnvDevelopment = "development"
	EnvProduction  = "production"
	EnvTest        = "test"
)

// IsProduction reports whether the strict production rules apply.
func (c Config) IsProduction() bool { return c.Env == EnvProduction }

// MigrationURL is the database URL for schema changes.
func (c Config) MigrationURL() (string, error) {
	if c.MigrationDatabaseURL != "" {
		return c.MigrationDatabaseURL, nil
	}
	if c.IsProduction() {
		return "", errors.New("MIGRATION_DATABASE_URL is required in production: schema changes must not use the runtime role")
	}
	return c.DatabaseURL, nil
}

// Config is the whole runtime configuration. No field has a secret default.
type Config struct {
	Env         string // EnvDevelopment, EnvProduction or EnvTest
	Addr        string
	DatabaseURL string // runtime role: no DDL
	// MigrationDatabaseURL is the owner role used by "alur migrate" and "alur etl".
	// In production it must be set for those commands; elsewhere it falls back to DatabaseURL.
	MigrationDatabaseURL string
	BaseURL              string
	SessionTTL           time.Duration

	// Metrics are served on their own address, never on the public one. In production an address that
	// is not loopback needs MetricsToken. BackupStatusFile, when set, is read for backup age.
	MetricsAddr, MetricsToken, BackupStatusFile string

	// ClientIPHeader says where the caller's address is found, for rate limiting: a header the proxy sets
	// (CF-Connecting-IP behind Cloudflare, X-Forwarded-For behind one proxy) or "remote" for the address of
	// the connection. Trust a header only when the server cannot be reached except through that proxy.
	ClientIPHeader string
	RateLimits     RateLimits

	// Sign in with Google or GitHub is on for a provider when its id and secret are set.
	GoogleClientID, GoogleClientSecret string
	GitHubClientID, GitHubClientSecret string
	// The assistant is on when a model key is set. AIModel names the model; AIBaseURL is for a gateway or a test.
	AnthropicAPIKey, AIModel, AIBaseURL string
	// Sign in through an OpenID Connect provider (Casdoor): on when issuer, id and secret are all set. OIDCName is the
	// provider's name in sign-in URLs and stored identities (default casdoor) and must stay tied to this issuer.
	OIDCIssuer, OIDCClientID, OIDCClientSecret, OIDCName string
	// OIDCAllowUnverifiedEmail accepts an id_token that does not say the address is verified. Off by default: only for a
	// provider that confirms addresses at sign-up but leaves the claim out.
	OIDCAllowUnverifiedEmail bool
	// OIDCMFAClaim names the id_token claim that says a second factor was used (default: the standard amr). For Casdoor,
	// preferredMfaType.
	OIDCMFAClaim string

	// Operators of the platform (OperatorEmails) must have signed in with more than one factor when OperatorRequireMFA is
	// on, which it is by default in production. OperatorBreakGlassUntil, when set, sets that requirement aside until then
	// (at most 24 hours from when the server starts) for an emergency, and every use is written to operator_audit.
	OperatorRequireMFA      bool
	OperatorBreakGlassUntil time.Time

	// InviteOnly (SIGNUP=invite) gives an account only to people invited to a workspace, and to OperatorEmails.
	InviteOnly bool

	// Funding. Payssion is on when its keys are set; without it contributions are settled by an operator.
	PayssionAPIKey, PayssionSecretKey, PayssionMethod string
	PayssionSandbox                                   bool
	// PayssionBaseURL replaces the Payssion API address, for a sandbox proxy or a test double.
	PayssionBaseURL string
	// OperatorEmails may open the operator pages (funding costs, manual settlement). Browser session only.
	OperatorEmails []string
	// BillingEnforce makes a workspace without a contribution read-only after its trial and grace period.
	BillingEnforce bool
	// Collaborative editing is on when both secrets are set (each at least 32 characters, and different). The first signs
	// the short-lived tokens browsers get; the second is what the collaboration server shows to call the internal API.
	CollabTokenSecret, CollabInternalSecret string
	// CollabURL is where the collaboration server answers, so that a change to a page's text made another way can tell it to
	// drop the live document (for example http://127.0.0.1:8091).
	CollabURL string
	// PublicSiteOrigins may read the public funding totals from a browser, without credentials.
	PublicSiteOrigins []string

	// Object storage for attachments (an S3-compatible bucket, R2 in production). Attachments are off, and say so, until
	// all four of endpoint, bucket and the two keys are set. AttachmentMaxBytes caps one file.
	Storage            storage.Config
	AttachmentMaxBytes int64

	// SMTP relay for sign-in e-mails. Required when APP_ENV=production.
	SMTPHost, SMTPPort, SMTPUser, SMTPPassword, SMTPFrom string
}

// Load reads the environment. DATABASE_URL is required. In production both
// database URLs must use sslmode=verify-full.
func Load(getenv func(string) string) (Config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	c := Config{
		Env:                  or(getenv("APP_ENV"), EnvDevelopment),
		Addr:                 or(getenv("HTTP_ADDR"), ":8090"),
		DatabaseURL:          getenv("DATABASE_URL"),
		MigrationDatabaseURL: getenv("MIGRATION_DATABASE_URL"),
		BaseURL:              strings.TrimRight(or(getenv("BASE_URL"), "http://localhost:8090"), "/"),
		SessionTTL:           30 * 24 * time.Hour,

		ClientIPHeader: or(getenv("CLIENT_IP_HEADER"), "remote"),
		MetricsAddr:    getenv("METRICS_ADDR"), MetricsToken: getenv("METRICS_TOKEN"), BackupStatusFile: getenv("BACKUP_STATUS_FILE"),

		GoogleClientID: getenv("GOOGLE_CLIENT_ID"), GoogleClientSecret: getenv("GOOGLE_CLIENT_SECRET"),
		GitHubClientID: getenv("GITHUB_CLIENT_ID"), GitHubClientSecret: getenv("GITHUB_CLIENT_SECRET"),
		AnthropicAPIKey: getenv("ANTHROPIC_API_KEY"), AIModel: or(getenv("AI_MODEL"), "claude-sonnet-5-5"), AIBaseURL: getenv("AI_BASE_URL"),
		OIDCIssuer: getenv("OIDC_ISSUER"), OIDCClientID: getenv("OIDC_CLIENT_ID"), OIDCClientSecret: getenv("OIDC_CLIENT_SECRET"), OIDCName: getenv("OIDC_NAME"),
		OIDCAllowUnverifiedEmail: getenv("OIDC_ALLOW_UNVERIFIED_EMAIL") == "true", OIDCMFAClaim: getenv("OIDC_MFA_CLAIM"),

		PayssionAPIKey: getenv("PAYSSION_API_KEY"), PayssionSecretKey: getenv("PAYSSION_SECRET_KEY"), PayssionMethod: or(getenv("PAYSSION_PM_ID"), "paypal"),
		PayssionSandbox: getenv("PAYSSION_SANDBOX") == "1", PayssionBaseURL: getenv("PAYSSION_BASE_URL"), OperatorEmails: csv(getenv("OPERATOR_EMAILS")),
		BillingEnforce: getenv("BILLING_ENFORCE") == "1", CollabTokenSecret: getenv("COLLAB_TOKEN_SECRET"), CollabInternalSecret: getenv("COLLAB_INTERNAL_SECRET"), CollabURL: getenv("COLLAB_URL"), PublicSiteOrigins: csv(getenv("PUBLIC_SITE_ORIGINS")),

		Storage: storage.Config{Endpoint: getenv("STORAGE_ENDPOINT"), Bucket: getenv("STORAGE_BUCKET"), AccessKeyID: getenv("STORAGE_ACCESS_KEY_ID"),
			SecretAccessKey: getenv("STORAGE_SECRET_ACCESS_KEY"), Region: getenv("STORAGE_REGION")},

		SMTPHost: getenv("SMTP_HOST"), SMTPPort: or(getenv("SMTP_PORT"), "587"), SMTPUser: getenv("SMTP_USER"),
		SMTPPassword: getenv("SMTP_PASSWORD"), SMTPFrom: getenv("SMTP_FROM"),
	}
	if (c.GoogleClientID == "") != (c.GoogleClientSecret == "") || (c.GitHubClientID == "") != (c.GitHubClientSecret == "") {
		return Config{}, errors.New("set both the client id and the client secret of a sign-in provider, or neither")
	}
	if set := countSet(c.OIDCIssuer, c.OIDCClientID, c.OIDCClientSecret); set != 0 && set != 3 {
		return Config{}, errors.New("set OIDC_ISSUER, OIDC_CLIENT_ID and OIDC_CLIENT_SECRET together, or none of them")
	}
	if c.OIDCIssuer != "" {
		if c.OIDCName == "" {
			c.OIDCName = "casdoor"
		}
		if !oidcName.MatchString(c.OIDCName) || c.OIDCName == "google" || c.OIDCName == "github" {
			return Config{}, errors.New("OIDC_NAME must be lowercase letters, digits, - or _, start with a letter, and not be google or github")
		}
		if !strings.HasPrefix(c.OIDCIssuer, "https://") && !(!c.IsProduction() && strings.HasPrefix(c.OIDCIssuer, "http://")) {
			return Config{}, errors.New("OIDC_ISSUER must be an https address (http only outside production)")
		}
	}
	switch getenv("OPERATOR_REQUIRE_MFA") {
	case "1", "true":
		c.OperatorRequireMFA = true
	case "0", "false":
		c.OperatorRequireMFA = false
	case "":
		c.OperatorRequireMFA = c.IsProduction()
	default:
		return Config{}, errors.New("OPERATOR_REQUIRE_MFA must be 1 or 0")
	}
	switch getenv("SIGNUP") {
	case "", "open":
	case "invite":
		c.InviteOnly = true
	default:
		return Config{}, errors.New("SIGNUP must be open or invite")
	}
	if v := getenv("OPERATOR_BREAKGLASS_UNTIL"); v != "" {
		until, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return Config{}, errors.New("OPERATOR_BREAKGLASS_UNTIL must be a time such as 2026-11-28T18:00:00Z")
		}
		if !until.After(time.Now()) || until.After(time.Now().Add(24*time.Hour)) {
			return Config{}, errors.New("OPERATOR_BREAKGLASS_UNTIL must be in the future and at most 24 hours away: the switch is for an emergency, not a setting")
		}
		c.OperatorBreakGlassUntil = until
	}
	if (c.PayssionAPIKey == "") != (c.PayssionSecretKey == "") {
		return Config{}, errors.New("set both PAYSSION_API_KEY and PAYSSION_SECRET_KEY, or neither")
	}
	if c.CollabTokenSecret != "" || c.CollabInternalSecret != "" {
		if len(c.CollabTokenSecret) < 32 || len(c.CollabInternalSecret) < 32 {
			return Config{}, errors.New("COLLAB_TOKEN_SECRET and COLLAB_INTERNAL_SECRET must both be set, each at least 32 characters")
		}
		if c.CollabTokenSecret == c.CollabInternalSecret {
			return Config{}, errors.New("COLLAB_TOKEN_SECRET and COLLAB_INTERNAL_SECRET must differ: one signs what browsers hold, the other is held only by the collaboration server")
		}
	}
	for name, dst := range map[string]*int{"RATE_LIMIT_AUTH_PER_MINUTE": &c.RateLimits.AuthPerMinute, "RATE_LIMIT_API_PER_MINUTE": &c.RateLimits.APIPerMinute, "RATE_LIMIT_MCP_PER_MINUTE": &c.RateLimits.MCPPerMinute} {
		v := getenv(name)
		if v == "" {
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1_000_000 {
			return Config{}, fmt.Errorf("%s must be a whole number of requests per minute, at least 1", name)
		}
		*dst = n
	}
	if c.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	if set := countSet(c.Storage.Endpoint, c.Storage.Bucket, c.Storage.AccessKeyID, c.Storage.SecretAccessKey); set != 0 && set != 4 {
		return Config{}, errors.New("set STORAGE_ENDPOINT, STORAGE_BUCKET, STORAGE_ACCESS_KEY_ID and STORAGE_SECRET_ACCESS_KEY together, or none of them")
	}
	c.AttachmentMaxBytes = 25 << 20
	if v := getenv("ATTACHMENT_MAX_BYTES"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 || n > 5<<30 {
			return Config{}, errors.New("ATTACHMENT_MAX_BYTES must be a number of bytes from 1 to 5 GiB")
		}
		c.AttachmentMaxBytes = n
	}
	if c.SMTPHost != "" && c.SMTPFrom == "" {
		return Config{}, errors.New("SMTP_FROM is required when SMTP_HOST is set")
	}
	if (c.SMTPUser == "") != (c.SMTPPassword == "") {
		return Config{}, errors.New("set both SMTP_USER and SMTP_PASSWORD, or neither")
	}
	switch c.Env {
	case EnvDevelopment, EnvTest:
	case EnvProduction:
		if c.PayssionSandbox || c.PayssionBaseURL != "" {
			return Config{}, errors.New("PAYSSION_SANDBOX and PAYSSION_BASE_URL are not for production: contributions would go to a test provider")
		}
		if c.SMTPHost == "" {
			return Config{}, errors.New("APP_ENV=production needs an SMTP relay: set SMTP_HOST and SMTP_FROM")
		}
		for name, u := range map[string]string{"DATABASE_URL": c.DatabaseURL, "MIGRATION_DATABASE_URL": c.MigrationDatabaseURL} {
			if u == "" {
				continue
			}
			if err := requireVerifyFull(u); err != nil {
				return Config{}, fmt.Errorf("%s: %w", name, err)
			}
		}
		if getenv("CLIENT_IP_HEADER") == "" {
			return Config{}, errors.New("CLIENT_IP_HEADER is required in production: name the header your proxy sets with the caller's address (CF-Connecting-IP, X-Forwarded-For), or remote to use the connection's address. Behind a proxy the connection's address is the proxy, and every caller would share one rate limit")
		}
		if c.MetricsAddr != "" && c.MetricsToken == "" && !loopback(c.MetricsAddr) {
			return Config{}, errors.New("METRICS_ADDR is not a loopback address: set METRICS_TOKEN so that only the scraper can read it")
		}
		if c.MigrationDatabaseURL != "" && c.MigrationDatabaseURL == c.DatabaseURL {
			return Config{}, errors.New("MIGRATION_DATABASE_URL must be a different role from DATABASE_URL")
		}
	default:
		return Config{}, errors.New("APP_ENV must be development, production or test")
	}
	return c, nil
}

// RateLimits are requests per minute per caller; a zero value takes the default, Off turns limiting off.
// The burst is a quarter of the minute's allowance, at least five.
type RateLimits struct {
	Off           bool
	AuthPerMinute int // sign-in, token and client registration calls (POST only), per client address
	APIPerMinute  int // the API, per person or per token
	MCPPerMinute  int // MCP calls, per bearer token
}

// WithDefaults fills the zero values.
func (r RateLimits) WithDefaults() RateLimits {
	if r.AuthPerMinute == 0 {
		r.AuthPerMinute = 20
	}
	if r.APIPerMinute == 0 {
		r.APIPerMinute = 600
	}
	if r.MCPPerMinute == 0 {
		r.MCPPerMinute = 300
	}
	return r
}

// Burst is how many requests a caller may make at once for a given allowance per minute.
func Burst(perMinute int) int { return max(5, perMinute/4) }

// loopback reports whether a listen address binds only to this machine. An empty host (":9091") binds
// to every interface.
func loopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// requireVerifyFull refuses a database URL that does not verify the server certificate and host name.
// Neither the URL nor any part of it is put into the error: it carries a password.
func requireVerifyFull(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("is not a valid URL")
	}
	if u.Query().Get("sslmode") != "verify-full" {
		return errors.New("production needs sslmode=verify-full")
	}
	return nil
}

func or(v, d string) string {
	if v != "" {
		return v
	}
	return d
}

func csv(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

var oidcName = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,30}$`)

func countSet(values ...string) int {
	n := 0
	for _, v := range values {
		if v != "" {
			n++
		}
	}
	return n
}
