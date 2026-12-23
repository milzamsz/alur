package collab

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// Mount registers the browser's route behind tenant.ActorMiddleware: a token for one page.
func (s *Service) Mount(r chi.Router) {
	r.Post("/pages/{id}/collab-token", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return httpx.NotFound()
		}
		t, err := s.Issue(r.Context(), tenant.ActorFrom(r.Context()), id)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, t)
		return nil
	}))
}

// internalOnly lets through only the collaboration server, which shows the shared secret. When collaboration is off
// these routes do not exist, and a wrong secret is told nothing.
func (s *Service) internalOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.Enabled() {
			httpx.WriteError(w, httpx.NotFound())
			return
		}
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.InternalSecret)) != 1 {
			httpx.WriteError(w, httpx.NotFound())
			return
		}
		next.ServeHTTP(w, r)
	})
}

// decode reads a JSON body of at most limit bytes and rejects unknown fields. The snapshot of a long page is bigger
// than the 1 MiB that httpx.Decode allows, so these routes say how much they take.
func decode(w http.ResponseWriter, r *http.Request, dst any, limit int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return httpx.Validation("invalid request body", map[string]string{"body": err.Error()})
	}
	return nil
}

func b64(b []byte) *string {
	if b == nil {
		return nil
	}
	s := base64.StdEncoding.EncodeToString(b)
	return &s
}

func unb64(s string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, httpx.Validation("invalid body", map[string]string{"data": "not base64"})
	}
	return b, nil
}

// InternalRoutes is the API of the collaboration server. It is mounted at /internal/collab and is never exposed to
// browsers.
func (s *Service) InternalRoutes() http.Handler {
	r := chi.NewRouter()
	r.Use(s.internalOnly)
	ids := func(r *http.Request) (ws, page uuid.UUID, err error) {
		if ws, err = uuid.Parse(chi.URLParam(r, "ws")); err != nil {
			return ws, page, httpx.NotFound()
		}
		if page, err = uuid.Parse(chi.URLParam(r, "id")); err != nil {
			return ws, page, httpx.NotFound()
		}
		return ws, page, nil
	}
	r.Post("/authenticate", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Token    string `json:"token"`
			Document string `json:"document"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		page, err := uuid.Parse(strings.TrimPrefix(in.Document, "page:"))
		if err != nil || !strings.HasPrefix(in.Document, "page:") {
			return httpx.Forbidden("not a document of this server")
		}
		id, err := s.Authenticate(r.Context(), in.Token, page)
		if errors.Is(err, ErrToken) {
			return httpx.Forbidden("not allowed")
		}
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, id)
		return nil
	}))
	r.Post("/recheck", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			UserID      uuid.UUID `json:"user_id"`
			WorkspaceID uuid.UUID `json:"workspace_id"`
			PageID      uuid.UUID `json:"page_id"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		view, edit, err := s.Recheck(r.Context(), in.UserID, in.WorkspaceID, in.PageID)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]bool{"can_view": view, "can_edit": edit})
		return nil
	}))
	r.Get("/workspaces/{ws}/pages/{id}/state", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		ws, page, err := ids(r)
		if err != nil {
			return err
		}
		st, err := s.Load(r.Context(), ws, page)
		if err != nil {
			return err
		}
		ups := make([]map[string]any, 0, len(st.Updates))
		for _, u := range st.Updates {
			ups = append(ups, map[string]any{"seq": u.Seq, "update": *b64(u.Data)})
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"snapshot": b64(st.Snapshot), "upto_seq": st.UptoSeq, "updates": ups, "seed": st.Seed})
		return nil
	}))
	r.Post("/workspaces/{ws}/pages/{id}/updates", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		ws, page, err := ids(r)
		if err != nil {
			return err
		}
		var in struct {
			Update string `json:"update"`
		}
		if err := decode(w, r, &in, 2<<20); err != nil {
			return err
		}
		raw, err := unb64(in.Update)
		if err != nil {
			return err
		}
		seq, waiting, err := s.Append(r.Context(), ws, page, raw)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"seq": seq, "waiting": waiting})
		return nil
	}))
	r.Post("/workspaces/{ws}/pages/{id}/text", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		ws, page, err := ids(r)
		if err != nil {
			return err
		}
		var in struct {
			Text      string    `json:"text"`
			UserID    uuid.UUID `json:"user_id"`
			Converted bool      `json:"converted"`
		}
		if err := decode(w, r, &in, 3<<20); err != nil {
			return err
		}
		if err := s.SetText(r.Context(), ws, page, in.UserID, in.Text, in.Converted); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Post("/workspaces/{ws}/pages/{id}/snapshot", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		ws, page, err := ids(r)
		if err != nil {
			return err
		}
		var in struct {
			State   string `json:"state"`
			UptoSeq int64  `json:"upto_seq"`
		}
		if err := decode(w, r, &in, 24<<20); err != nil {
			return err
		}
		raw, err := unb64(in.State)
		if err != nil {
			return err
		}
		if err := s.Compact(r.Context(), ws, page, raw, in.UptoSeq); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	return r
}

// Proxy lets the browser reach the collaboration server on the address it already uses, so a deployment needs no
// extra route at its edge. It forwards WebSocket upgrades to the server's root and nothing else: not its health
// check, not its internal API.
func (s *Service) Proxy() http.Handler {
	target, err := url.Parse(s.ServerURL)
	if err != nil || s.ServerURL == "" {
		return http.NotFoundHandler()
	}
	rp := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(target)
		r.Out.URL.Path, r.Out.URL.RawPath = "/", ""
		r.Out.Header.Del("Cookie") // the sidecar never sees the session: it is let in by the token it is handed
	}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			http.NotFound(w, r)
			return
		}
		rp.ServeHTTP(w, r)
	})
}
