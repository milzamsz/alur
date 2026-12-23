package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
)

// CSRFHeader carries the anti-forgery token on every state-changing request made with a
// session cookie.
const CSRFHeader = "X-CSRF-Token"

// csrfToken derives the token of one session. It is an HMAC keyed with the session token,
// which only the browser's HttpOnly cookie holds, so a page on another site (which cannot
// read the cookie) cannot compute it, and a token from one session fails on every other.
// Nothing is stored: the server recomputes it from the cookie it receives.
func csrfToken(sessionToken string) string {
	m := hmac.New(sha256.New, []byte(sessionToken))
	m.Write([]byte("alur-csrf-v1"))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// CSRFTokenFor returns the token for the request's session cookie, or "" when it has none.
// It is handed to the signed-in app, which sends it back in CSRFHeader.
func CSRFTokenFor(r *http.Request) string {
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" {
		return ""
	}
	return csrfToken(c.Value)
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// csrfOK reports whether an unsafe request carries the token of the session it arrived with.
func csrfOK(r *http.Request, sessionToken string) bool {
	got := r.Header.Get(CSRFHeader)
	want := csrfToken(sessionToken)
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}
