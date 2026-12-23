package config

import (
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadRequiresDatabaseURL(t *testing.T) {
	if _, err := Load(env(nil)); err == nil {
		t.Fatal("expected an error without DATABASE_URL")
	}
}

func TestLoadDefaultsAndValidation(t *testing.T) {
	c, err := Load(env(map[string]string{"DATABASE_URL": "postgres://x", "BASE_URL": "https://app.example/"}))
	if err != nil || c.Addr != ":8090" || c.Env != EnvDevelopment || c.BaseURL != "https://app.example" {
		t.Fatalf("c=%+v err=%v", c, err)
	}
	if _, err := Load(env(map[string]string{"DATABASE_URL": "x", "APP_ENV": "staging"})); err == nil {
		t.Fatal("expected an error for a bad APP_ENV")
	}
}

func TestProviderCredentialsComeInPairs(t *testing.T) {
	base := map[string]string{"DATABASE_URL": "x"}
	with := func(k, v string) map[string]string {
		m := map[string]string{}
		for a, b := range base {
			m[a] = b
		}
		m[k] = v
		return m
	}
	if _, err := Load(env(with("GOOGLE_CLIENT_ID", "id"))); err == nil {
		t.Fatal("a client id without its secret must fail")
	}
	if _, err := Load(env(with("GITHUB_CLIENT_SECRET", "s"))); err == nil {
		t.Fatal("a client secret without its id must fail")
	}
	m := with("GITHUB_CLIENT_ID", "id")
	m["GITHUB_CLIENT_SECRET"] = "s"
	if c, err := Load(env(m)); err != nil || c.GitHubClientID != "id" {
		t.Fatalf("c=%+v err=%v", c, err)
	}
}

func TestProdNeedsAMailRelay(t *testing.T) {
	m := map[string]string{"DATABASE_URL": prodURL, "APP_ENV": "production", "CLIENT_IP_HEADER": "remote"}
	if _, err := Load(env(m)); err == nil {
		t.Fatal("prod without SMTP must fail")
	}
	m["SMTP_HOST"] = "smtp.example.com"
	if _, err := Load(env(m)); err == nil {
		t.Fatal("SMTP_HOST without SMTP_FROM must fail")
	}
	m["SMTP_FROM"] = "Alur <no-reply@alur.work>"
	m["SMTP_USER"] = "u"
	if _, err := Load(env(m)); err == nil {
		t.Fatal("a user without a password must fail")
	}
	m["SMTP_PASSWORD"] = "p"
	c, err := Load(env(m))
	if err != nil || c.SMTPPort != "587" {
		t.Fatalf("c=%+v err=%v", c, err)
	}
}

const prodURL = "postgres://app:secret@db.example.com/alur?sslmode=verify-full"

func prodEnv(extra map[string]string) map[string]string {
	m := map[string]string{"APP_ENV": "production", "DATABASE_URL": prodURL, "SMTP_HOST": "smtp.example.com", "SMTP_FROM": "Alur <no-reply@alur.work>", "CLIENT_IP_HEADER": "CF-Connecting-IP"}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func TestProductionRequiresVerifyFullTLS(t *testing.T) {
	for _, bad := range []string{
		"postgres://app:secret@db.example.com/alur",
		"postgres://app:secret@db.example.com/alur?sslmode=require",
		"postgres://app:secret@db.example.com/alur?sslmode=disable",
		"postgres://app:secret@db.example.com/alur?sslmode=verify-ca",
	} {
		_, err := Load(env(prodEnv(map[string]string{"DATABASE_URL": bad})))
		if err == nil {
			t.Fatalf("%s must be refused in production", bad)
		}
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("the error must not echo the URL: %v", err)
		}
	}
	if _, err := Load(env(prodEnv(map[string]string{"MIGRATION_DATABASE_URL": "postgres://owner:p@db.example.com/alur?sslmode=require"}))); err == nil {
		t.Fatal("the migration URL needs verify-full too")
	}
	if _, err := Load(env(prodEnv(nil))); err != nil {
		t.Fatal(err)
	}
	// development and test may use a plain local connection
	if _, err := Load(env(map[string]string{"DATABASE_URL": "postgres://a@localhost/x?sslmode=disable", "APP_ENV": "test"})); err != nil {
		t.Fatal(err)
	}
}

func TestMigrationURLIsSeparateInProduction(t *testing.T) {
	c, err := Load(env(prodEnv(nil)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.MigrationURL(); err == nil {
		t.Fatal("production must not fall back to the runtime role for migrations")
	}
	same := prodEnv(map[string]string{"MIGRATION_DATABASE_URL": prodURL})
	if _, err := Load(env(same)); err == nil {
		t.Fatal("the migration role must differ from the runtime role")
	}
	owner := "postgres://owner:p@db.example.com/alur?sslmode=verify-full"
	c, err = Load(env(prodEnv(map[string]string{"MIGRATION_DATABASE_URL": owner})))
	if got, err := c.MigrationURL(); err != nil || got != owner {
		t.Fatalf("got %q err=%v", got, err)
	}
	dev, _ := Load(env(map[string]string{"DATABASE_URL": "postgres://a@localhost/x"}))
	if got, err := dev.MigrationURL(); err != nil || got != dev.DatabaseURL {
		t.Fatalf("development falls back to DATABASE_URL, got %q err=%v", got, err)
	}
}

func TestMetricsAddressRulesInProduction(t *testing.T) {
	for addr, withToken := range map[string]bool{
		"127.0.0.1:9091": false, "localhost:9091": false, "[::1]:9091": false, // this machine only: no token needed
		":9091": true, "0.0.0.0:9091": true, "10.0.0.5:9091": true, // reachable by others: a token is required
	} {
		_, err := Load(env(prodEnv(map[string]string{"METRICS_ADDR": addr})))
		if withToken && err == nil {
			t.Errorf("%s is reachable from outside and has no token: must be refused", addr)
		}
		if !withToken && err != nil {
			t.Errorf("%s is loopback and needs no token: %v", addr, err)
		}
		if withToken {
			if _, err := Load(env(prodEnv(map[string]string{"METRICS_ADDR": addr, "METRICS_TOKEN": "t"}))); err != nil {
				t.Errorf("%s with a token: %v", addr, err)
			}
		}
	}
	// outside production the scraper address is the developer's business
	if _, err := Load(env(map[string]string{"DATABASE_URL": "postgres://a@localhost/x", "METRICS_ADDR": ":9091"})); err != nil {
		t.Errorf("development: %v", err)
	}
}

func TestProductionMustSayWhereTheCallersAddressIs(t *testing.T) {
	m := prodEnv(nil)
	delete(m, "CLIENT_IP_HEADER")
	_, err := Load(env(m))
	if err == nil || !strings.Contains(err.Error(), "CLIENT_IP_HEADER") {
		t.Fatalf("production without CLIENT_IP_HEADER must be refused: %v", err)
	}
	// "remote" is an answer, and so is a header name
	for _, v := range []string{"remote", "CF-Connecting-IP", "X-Forwarded-For"} {
		m["CLIENT_IP_HEADER"] = v
		if c, err := Load(env(m)); err != nil || c.ClientIPHeader != v {
			t.Errorf("%s: %+v %v", v, c, err)
		}
	}
	// development has a default, so a developer does not have to know
	c, err := Load(env(map[string]string{"DATABASE_URL": "postgres://a@localhost/x"}))
	if err != nil || c.ClientIPHeader != "remote" {
		t.Errorf("development default: %+v %v", c, err)
	}
}

func TestRateLimitDefaults(t *testing.T) {
	d := RateLimits{}.WithDefaults()
	if d.AuthPerMinute != 20 || d.APIPerMinute != 600 || d.MCPPerMinute != 300 || d.Off {
		t.Errorf("defaults: %+v", d)
	}
	if got := (RateLimits{AuthPerMinute: 3}).WithDefaults(); got.AuthPerMinute != 3 || got.APIPerMinute != 600 {
		t.Errorf("a set value is kept and the rest defaulted: %+v", got)
	}
	if Burst(20) != 5 || Burst(600) != 150 || Burst(4) != 5 {
		t.Errorf("burst: %d %d %d", Burst(20), Burst(600), Burst(4))
	}
}

func TestRateLimitsCanBeSetFromTheEnvironment(t *testing.T) {
	env := func(kv map[string]string) func(string) string {
		return func(k string) string {
			if k == "DATABASE_URL" {
				return "postgres://x"
			}
			return kv[k]
		}
	}
	c, err := Load(env(map[string]string{"RATE_LIMIT_API_PER_MINUTE": "6000", "RATE_LIMIT_AUTH_PER_MINUTE": "5"}))
	if err != nil || c.RateLimits.APIPerMinute != 6000 || c.RateLimits.AuthPerMinute != 5 || c.RateLimits.MCPPerMinute != 0 {
		t.Fatalf("limits: %v %+v", err, c.RateLimits)
	}
	if d := c.RateLimits.WithDefaults(); d.MCPPerMinute != 300 {
		t.Fatalf("the unset one keeps its default: %+v", d)
	}
	for _, bad := range []string{"0", "-3", "ten", "1.5", "2000000", " "} {
		if _, err := Load(env(map[string]string{"RATE_LIMIT_API_PER_MINUTE": bad})); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}

func TestOIDCSettingsComeTogetherAndMustBeSafe(t *testing.T) {
	load := func(extra map[string]string) (Config, error) {
		m := map[string]string{"DATABASE_URL": "x"}
		for k, v := range extra {
			m[k] = v
		}
		return Load(env(m))
	}
	full := map[string]string{"OIDC_ISSUER": "https://id.example", "OIDC_CLIENT_ID": "cid", "OIDC_CLIENT_SECRET": "shh"}
	c, err := load(full)
	if err != nil || c.OIDCName != "casdoor" || c.OIDCAllowUnverifiedEmail {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	for name, bad := range map[string]map[string]string{
		"only the issuer":       {"OIDC_ISSUER": "https://id.example"},
		"no secret":             {"OIDC_ISSUER": "https://id.example", "OIDC_CLIENT_ID": "cid"},
		"a name of a built-in":  {"OIDC_ISSUER": "https://id.example", "OIDC_CLIENT_ID": "cid", "OIDC_CLIENT_SECRET": "s", "OIDC_NAME": "google"},
		"an odd name":           {"OIDC_ISSUER": "https://id.example", "OIDC_CLIENT_ID": "cid", "OIDC_CLIENT_SECRET": "s", "OIDC_NAME": "Casdoor!"},
		"plain http in prod":    {"OIDC_ISSUER": "http://id.example", "OIDC_CLIENT_ID": "cid", "OIDC_CLIENT_SECRET": "s", "APP_ENV": "production"},
		"a file path as issuer": {"OIDC_ISSUER": "/etc/passwd", "OIDC_CLIENT_ID": "cid", "OIDC_CLIENT_SECRET": "s"},
	} {
		if _, err := load(bad); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	// plain http is for a local identity provider, outside production
	if _, err := load(map[string]string{"OIDC_ISSUER": "http://localhost:8000", "OIDC_CLIENT_ID": "c", "OIDC_CLIENT_SECRET": "s"}); err != nil {
		t.Errorf("http outside production: %v", err)
	}
}

func TestOperatorMFADefaultsToOnInProductionAndBreakGlassIsShortAndInTheFuture(t *testing.T) {
	load := func(extra map[string]string) (Config, error) {
		m := map[string]string{"DATABASE_URL": "x"}
		for k, v := range extra {
			m[k] = v
		}
		return Load(env(m))
	}
	if c, err := load(nil); err != nil || c.OperatorRequireMFA {
		t.Fatalf("development: %v %v", c.OperatorRequireMFA, err)
	}
	if c, err := load(map[string]string{"OPERATOR_REQUIRE_MFA": "1"}); err != nil || !c.OperatorRequireMFA {
		t.Fatalf("switched on: %v %v", c.OperatorRequireMFA, err)
	}
	if _, err := load(map[string]string{"OPERATOR_REQUIRE_MFA": "maybe"}); err == nil {
		t.Error("a value that is neither 1 nor 0 was accepted")
	}
	soon := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	if c, err := load(map[string]string{"OPERATOR_BREAKGLASS_UNTIL": soon}); err != nil || c.OperatorBreakGlassUntil.IsZero() {
		t.Fatalf("an emergency window: %v", err)
	}
	for name, v := range map[string]string{
		"in the past":  time.Now().Add(-time.Hour).UTC().Format(time.RFC3339),
		"too far away": time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339),
		"not a time":   "tomorrow",
	} {
		if _, err := load(map[string]string{"OPERATOR_BREAKGLASS_UNTIL": v}); err == nil {
			t.Errorf("break-glass %s was accepted", name)
		}
	}
}
