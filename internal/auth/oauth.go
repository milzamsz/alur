package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/auth/authdb"
	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
)

// Provider is one OAuth 2.0 sign-in provider (Google or GitHub).
type Provider struct {
	Name         string // "google" or "github"
	ClientID     string
	ClientSecret string
	AuthURL      string
	TokenURL     string
	UserURL      string
	EmailsURL    string // GitHub only: the list of the person's emails
	Scope        string
	// Issuer makes this an OpenID Connect provider: its endpoints are discovered from the issuer, the person is
	// identified by the signed id_token (signature, issuer, audience, expiry and nonce checked), not by a user-info call.
	Issuer string
	// AllowUnverifiedEmail lets an id_token without a verified e-mail claim sign someone in. Off unless the operator
	// knows the provider confirms addresses itself but does not say so in its tokens.
	AllowUnverifiedEmail bool
	// MFAClaim names the id_token claim that says a second factor was used. Empty or "amr" reads the standard
	// authentication methods (RFC 8176). Any other name is read as "present and not empty means yes", which is how
	// Casdoor says it: its tokens carry no amr, but preferredMfaType is filled for a person who has enrolled, and
	// Casdoor then asks for that factor at every sign-in.
	MFAClaim string
}

// OIDC returns an OpenID Connect provider, such as the Casdoor instance of the deployment. The name is the one in
// the sign-in URL and in the stored identities: it must stay tied to one issuer.
func OIDC(name, issuer, id, secret string) Provider {
	return Provider{Name: name, Issuer: issuer, ClientID: id, ClientSecret: secret, Scope: "openid email profile"}
}

// Google returns the standard Google provider.
func Google(id, secret string) Provider {
	return Provider{Name: "google", ClientID: id, ClientSecret: secret, Scope: "openid email profile",
		AuthURL: "https://accounts.google.com/o/oauth2/v2/auth", TokenURL: "https://oauth2.googleapis.com/token",
		UserURL: "https://openidconnect.googleapis.com/v1/userinfo"}
}

// GitHub returns the standard GitHub provider.
func GitHub(id, secret string) Provider {
	return Provider{Name: "github", ClientID: id, ClientSecret: secret, Scope: "read:user user:email",
		AuthURL: "https://github.com/login/oauth/authorize", TokenURL: "https://github.com/login/oauth/access_token",
		UserURL: "https://api.github.com/user", EmailsURL: "https://api.github.com/user/emails"}
}

// Profile is what a provider tells us about the person.
type Profile struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	MFA           bool // the id_token says more than one factor was used
}

const oauthCookie = "alur_oauth"

func randomToken() string { t, _ := newToken(); return t }

func (s *Service) provider(name string) (Provider, error) {
	p, ok := s.Providers[name]
	if !ok || p.ClientID == "" {
		return Provider{}, httpx.NotFound()
	}
	return p, nil
}

func (s *Service) redirectURI(p Provider) string {
	return s.BaseURL + "/api/v2/auth/" + p.Name + "/callback"
}

// discover reads an OpenID Connect provider's configuration once and keeps it.
func (s *Service) discover(ctx context.Context, p Provider) (*oidc.Provider, error) {
	s.oidcMu.Lock()
	defer s.oidcMu.Unlock()
	key := p.Name + "|" + p.Issuer // a name that now points at another issuer is a different provider
	if prov, ok := s.oidcProviders[key]; ok {
		return prov, nil
	}
	prov, err := oidc.NewProvider(oidc.ClientContext(ctx, s.httpClient()), p.Issuer)
	if err != nil {
		return nil, err
	}
	if s.oidcProviders == nil {
		s.oidcProviders = map[string]*oidc.Provider{}
	}
	s.oidcProviders[key] = prov
	return prov, nil
}

// StartOAuth begins a sign-in: it stores a single-use state, sets a cookie that
// binds it to this browser and returns the provider URL to send the person to.
// For an OpenID Connect provider it also sends a nonce, which must come back inside the signed id_token.
func (s *Service) StartOAuth(ctx context.Context, name string, w http.ResponseWriter, secure bool) (string, error) {
	p, err := s.provider(name)
	if err != nil {
		return "", err
	}
	authURL, nonce := p.AuthURL, ""
	if p.Issuer != "" {
		prov, err := s.discover(ctx, p)
		if err != nil {
			return "", err
		}
		authURL, nonce = prov.Endpoint().AuthURL, randomToken()
	}
	state, cookie, verifier := randomToken(), randomToken(), randomToken()+randomToken()
	if err := authdb.New(s.Pool).InsertOAuthState(ctx, authdb.InsertOAuthStateParams{
		StateHash: hash(state), CookieHash: hash(cookie), Provider: p.Name, Verifier: verifier, Nonce: nonce, ExpiresAt: s.now().Add(10 * time.Minute),
	}); err != nil {
		return "", err
	}
	http.SetCookie(w, &http.Cookie{Name: oauthCookie, Value: cookie, Path: "/api/v2/auth", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: 600}) // #nosec G124 -- HttpOnly and SameSite are set; Secure follows the environment (off only for local http)
	challenge := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"client_id": {p.ClientID}, "redirect_uri": {s.redirectURI(p)}, "response_type": {"code"}, "scope": {p.Scope},
		"state": {state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"},
	}
	if nonce != "" {
		q.Set("nonce", nonce)
	}
	return authURL + "?" + q.Encode(), nil
}

func (s *Service) httpClient() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func (s *Service) getJSON(ctx context.Context, urlStr, bearer string, dst any) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Accept", "application/json")
	res, err := s.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("provider answered %d", res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(dst)
}

// exchange trades the code for the person's profile.
func (s *Service) exchange(ctx context.Context, p Provider, code, verifier, nonce string) (Profile, error) {
	if p.Issuer != "" {
		return s.exchangeOIDC(ctx, p, code, verifier, nonce)
	}
	return s.exchangeOAuth2(ctx, p, code, verifier)
}

// exchangeOIDC trades the code for an id_token and trusts only what its signature vouches for: the issuer, the audience
// (this client), the expiry and the nonce of this very attempt are checked before the person is read from it.
func (s *Service) exchangeOIDC(ctx context.Context, p Provider, code, verifier, nonce string) (Profile, error) {
	prov, err := s.discover(ctx, p)
	if err != nil {
		return Profile{}, err
	}
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {s.redirectURI(p)},
		"client_id": {p.ClientID}, "client_secret": {p.ClientSecret}, "code_verifier": {verifier},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, prov.Endpoint().TokenURL, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := s.httpClient().Do(req)
	if err != nil {
		return Profile{}, err
	}
	defer res.Body.Close()
	var tok struct {
		IDToken string `json:"id_token"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&tok) != nil || tok.IDToken == "" {
		return Profile{}, errors.New("token exchange failed")
	}
	idToken, err := prov.Verifier(&oidc.Config{ClientID: p.ClientID}).Verify(oidc.ClientContext(ctx, s.httpClient()), tok.IDToken)
	if err != nil {
		return Profile{}, err
	}
	if nonce == "" || subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(nonce)) != 1 {
		return Profile{}, errors.New("id_token nonce does not match this sign-in")
	}
	var c struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
	}
	if err := idToken.Claims(&c); err != nil {
		return Profile{}, err
	}
	var raw map[string]any
	if err := idToken.Claims(&raw); err != nil {
		return Profile{}, err
	}
	return Profile{Subject: idToken.Subject, Email: c.Email, EmailVerified: c.EmailVerified || p.AllowUnverifiedEmail, Name: c.Name, MFA: usedASecondFactor(raw, p.MFAClaim)}, nil
}

func (s *Service) exchangeOAuth2(ctx context.Context, p Provider, code, verifier string) (Profile, error) {
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {s.redirectURI(p)},
		"client_id": {p.ClientID}, "client_secret": {p.ClientSecret}, "code_verifier": {verifier},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, p.TokenURL, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := s.httpClient().Do(req)
	if err != nil {
		return Profile{}, err
	}
	defer res.Body.Close()
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&tok) != nil || tok.AccessToken == "" {
		return Profile{}, errors.New("token exchange failed")
	}
	if p.Name == "github" {
		var u struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		}
		if err := s.getJSON(ctx, p.UserURL, tok.AccessToken, &u); err != nil {
			return Profile{}, err
		}
		var emails []struct {
			Email    string `json:"email"`
			Primary  bool   `json:"primary"`
			Verified bool   `json:"verified"`
		}
		if err := s.getJSON(ctx, p.EmailsURL, tok.AccessToken, &emails); err != nil {
			return Profile{}, err
		}
		for _, e := range emails { // only the primary, verified address counts
			if e.Primary && e.Verified {
				return Profile{Subject: fmt.Sprint(u.ID), Email: e.Email, EmailVerified: true, Name: u.Name}, nil
			}
		}
		return Profile{Subject: fmt.Sprint(u.ID)}, nil
	}
	var u struct {
		Sub           string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
	}
	if err := s.getJSON(ctx, p.UserURL, tok.AccessToken, &u); err != nil {
		return Profile{}, err
	}
	return Profile{Subject: u.Sub, Email: u.Email, EmailVerified: u.EmailVerified, Name: u.Name}, nil
}

// errNotInvited may be told to the person: the provider has just vouched that the address is theirs.
var errNotInvited = httpx.Forbidden("this server is by invitation only")

// FinishOAuth completes a sign-in. The state must be unused, unexpired and the one this browser started, and the
// provider's address must be verified. It returns a session token, or linkSent when this identity is new to us but its
// address already has an account: that account is never signed in on the strength of an address alone. The address is
// asked to confirm (ConfirmIdentityLink), and only then is the identity linked.
func (s *Service) FinishOAuth(ctx context.Context, name, code, state, cookie, userAgent string) (session string, linkSent bool, err error) {
	p, err := s.provider(name)
	if err != nil {
		return "", false, err
	}
	bad := httpx.Validation("this sign-in link is invalid or has expired", map[string]string{"state": "invalid"})
	if code == "" || state == "" || cookie == "" {
		return "", false, bad
	}
	st, err := authdb.New(s.Pool).ConsumeOAuthState(ctx, authdb.ConsumeOAuthStateParams{StateHash: hash(state), CookieHash: hash(cookie), Provider: p.Name})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, bad
	}
	if err != nil {
		return "", false, err
	}
	prof, err := s.exchange(ctx, p, code, st.Verifier, st.Nonce)
	if err != nil {
		return "", false, httpx.Validation("the provider refused the sign-in", map[string]string{"code": "rejected"})
	}
	email, err := NormalizeEmail(prof.Email)
	if prof.Subject == "" || err != nil || !prof.EmailVerified {
		return "", false, httpx.Validation("the provider did not give a verified email address", map[string]string{"email": "not verified"})
	}
	token, err := newToken()
	if err != nil {
		return "", false, err
	}
	var linkTo uuid.UUID // set when the address belongs to an account this identity is not linked to
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := authdb.New(tx)
		var uid uuid.UUID
		if known, err := q.FindUserByIdentity(ctx, authdb.FindUserByIdentityParams{Provider: p.Name, Subject: prof.Subject}); err == nil {
			if known.Issuer != "" && p.Issuer != "" && known.Issuer != p.Issuer {
				return httpx.Forbidden("this sign-in belongs to another identity provider")
			}
			uid = known.UserID
		} else if errors.Is(err, pgx.ErrNoRows) {
			if ok, err := s.mayEnter(ctx, q, email); err != nil {
				return err
			} else if !ok {
				return errNotInvited
			}
			id, err := q.InsertNewUser(ctx, authdb.InsertNewUserParams{ID: uuid.New(), Email: email})
			if errors.Is(err, pgx.ErrNoRows) { // the address already has an account
				u, err := q.GetUserByEmail(ctx, email)
				if err != nil {
					return err
				}
				linkTo = u.ID
				return nil
			}
			if err != nil {
				return err
			}
			uid = id
			if err := q.LinkIdentity(ctx, authdb.LinkIdentityParams{ID: uuid.New(), UserID: uid, Provider: p.Name, Subject: prof.Subject, Email: email, Issuer: p.Issuer}); err != nil {
				return err
			}
		} else {
			return err
		}
		u, err := q.GetUser(ctx, uid)
		if err != nil {
			return err
		}
		if u.DisabledAt.Valid {
			return httpx.Forbidden("this account is disabled")
		}
		if len(userAgent) > 255 {
			userAgent = userAgent[:255]
		}
		return q.InsertSession(ctx, authdb.InsertSessionParams{ID: uuid.New(), UserID: uid, TokenHash: hash(token), ExpiresAt: s.now().Add(s.sessionTTL()), UserAgent: userAgent, Mfa: prof.MFA})
	})
	if err != nil {
		return "", false, err
	}
	if linkTo == uuid.Nil {
		return token, false, nil
	}
	return "", true, s.requestIdentityLink(ctx, linkTo, p, prof.Subject, email)
}

// requestIdentityLink e-mails the existing account's address a one-time link. Few at a time, and the answer to the
// browser is the same whether or not the mail was sent.
func (s *Service) requestIdentityLink(ctx context.Context, user uuid.UUID, p Provider, subject, email string) error {
	q := authdb.New(s.Pool)
	n, err := q.CountRecentIdentityLinkRequests(ctx, authdb.CountRecentIdentityLinkRequestsParams{UserID: user, CreatedAt: s.now().Add(-time.Hour)})
	if err != nil {
		return err
	}
	max := s.LinksPerHour
	if max == 0 {
		max = 5
	}
	if int(n) >= max {
		return nil
	}
	token, err := newToken()
	if err != nil {
		return err
	}
	ttl := s.LinkTTL
	if ttl == 0 {
		ttl = 15 * time.Minute
	}
	if err := q.InsertIdentityLinkRequest(ctx, authdb.InsertIdentityLinkRequestParams{
		TokenHash: hash(token), UserID: user, Provider: p.Name, Subject: subject, Issuer: p.Issuer, Email: email, ExpiresAt: s.now().Add(ttl),
	}); err != nil {
		return err
	}
	return s.Mailer.SendMagicLink(ctx, email, s.BaseURL+"/auth/link/"+token)
}

// ConfirmIdentityLink completes what requestIdentityLink started: whoever holds the token controls the address, so the
// identity is linked to that account and the person is signed in.
func (s *Service) ConfirmIdentityLink(ctx context.Context, token, userAgent string) (string, error) {
	if token == "" {
		return "", ErrInvalidLink
	}
	session, err := newToken()
	if err != nil {
		return "", err
	}
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := authdb.New(tx)
		r, err := q.ConsumeIdentityLinkRequest(ctx, hash(token))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidLink
		}
		if err != nil {
			return err
		}
		u, err := q.GetUser(ctx, r.UserID)
		if err != nil {
			return err
		}
		if u.DisabledAt.Valid {
			return httpx.Forbidden("this account is disabled")
		}
		if err := q.LinkIdentity(ctx, authdb.LinkIdentityParams{ID: uuid.New(), UserID: r.UserID, Provider: r.Provider, Subject: r.Subject, Email: r.Email, Issuer: r.Issuer}); err != nil {
			return err
		}
		if len(userAgent) > 255 {
			userAgent = userAgent[:255]
		}
		return q.InsertSession(ctx, authdb.InsertSessionParams{ID: uuid.New(), UserID: r.UserID, TokenHash: hash(session), ExpiresAt: s.now().Add(s.sessionTTL()), UserAgent: userAgent})
	})
	if err != nil {
		return "", err
	}
	return session, nil
}

// usedASecondFactor reads whether the provider says more than one factor was used, from the claim the operator named.
// With no claim named it reads the authentication methods the provider reports (RFC 8176, claim amr): "mfa" says so
// outright, and two or more different methods (a password and a one-time code, say) amount to the same thing. A claim of
// another name counts when it is present and not empty.
func usedASecondFactor(claims map[string]any, claim string) bool {
	if claim != "" && claim != "amr" {
		switch v := claims[claim].(type) {
		case string:
			return v != ""
		case bool:
			return v
		case []any:
			return len(v) > 0
		}
		return false
	}
	list, _ := claims["amr"].([]any)
	seen := map[string]bool{}
	for _, m := range list {
		name, _ := m.(string)
		if name == "mfa" {
			return true
		}
		if name != "" {
			seen[name] = true
		}
	}
	return len(seen) >= 2
}
