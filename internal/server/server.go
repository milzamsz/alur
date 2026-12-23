// Package server wires the router: the middleware chain and every module's routes.
package server

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/ai"
	"alur.work/v2/internal/analytics"
	"alur.work/v2/internal/approvals"
	"alur.work/v2/internal/auditapi"
	"alur.work/v2/internal/auth"
	"alur.work/v2/internal/billing"
	"alur.work/v2/internal/collab"
	"alur.work/v2/internal/customers"
	"alur.work/v2/internal/dashboards"
	"alur.work/v2/internal/drafts"
	"alur.work/v2/internal/github"
	"alur.work/v2/internal/governance"
	"alur.work/v2/internal/home"
	"alur.work/v2/internal/imports"
	"alur.work/v2/internal/initiatives"
	"alur.work/v2/internal/intake"
	"alur.work/v2/internal/knowledge"
	"alur.work/v2/internal/mcp"
	"alur.work/v2/internal/membership"
	"alur.work/v2/internal/notify"
	"alur.work/v2/internal/oauthmcp"
	"alur.work/v2/internal/onboarding"
	"alur.work/v2/internal/planning"
	"alur.work/v2/internal/platform/buildinfo"
	"alur.work/v2/internal/platform/config"
	platdb "alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/platform/metrics"
	"alur.work/v2/internal/platform/ratelimit"
	"alur.work/v2/internal/platform/storage"
	"alur.work/v2/internal/preferences"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/proposals"
	"alur.work/v2/internal/publication"
	"alur.work/v2/internal/realtime"
	"alur.work/v2/internal/releases"
	"alur.work/v2/internal/search"
	"alur.work/v2/internal/stickies"
	"alur.work/v2/internal/teamspaces"
	"alur.work/v2/internal/templates"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/views"
	"alur.work/v2/internal/webhooks"
	"alur.work/v2/internal/workitems"
)

// Option adjusts how New builds the server.
type Option func(*options)

type options struct {
	ai   ai.Provider
	ctx  context.Context
	tune func(*realtime.Hub, *realtime.Streams)
}

// WithContext sets how long the background work of the server (reading the outbox for live updates) runs. It
// stops, and every open event stream ends, when ctx is cancelled. Without it that work never stops, which only
// a short-lived test wants to avoid.
func WithContext(ctx context.Context) Option { return func(o *options) { o.ctx = ctx } }

// WithAI sets the language model of the assistant; a test passes a fake. Without it the assistant is off unless the
// configuration has a key.
func WithAI(p ai.Provider) Option { return func(o *options) { o.ai = p } }

// WithStreamTuning lets a test shorten the timings and limits of the live update stream.
func WithStreamTuning(f func(*realtime.Hub, *realtime.Streams)) Option {
	return func(o *options) { o.tune = f }
}

// New builds the HTTP handler for the whole API.
func New(cfg config.Config, pool *pgxpool.Pool, authSvc *auth.Service, mailer membership.Mailer, events projects.EventSink, web fs.FS, log *slog.Logger, reg *metrics.Registry, opts ...Option) http.Handler {
	o := options{ctx: context.Background()}
	for _, f := range opts {
		f(&o)
	}
	r := chi.NewRouter()
	if reg != nil { // first, so every request is counted, including the ones a later middleware refuses
		r.Use(reg.HTTP())
	}
	r.Use(httpx.WithRequestID, httpx.Recover(log), httpx.Logger(log), httpx.SecurityHeadersWith(cfg.IsProduction()), httpx.StrictQuery, httpx.CSRF(cfg.BaseURL))
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})
	mountDocs(r)
	// version says which build answers; it holds nothing secret.
	r.Get("/version", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, buildinfo.Get())
	})
	// readyz is what a load balancer or Docker healthcheck asks: can this instance
	// serve right now. It never says why, only whether.
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := platdb.RequireVersion(ctx, pool); err != nil {
			log.Warn("not ready", "error", err)
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})

	projectsSvc := &projects.Service{Pool: pool, Events: events}
	var aiProvider ai.Provider = o.ai
	if aiProvider == nil && cfg.AnthropicAPIKey != "" {
		aiProvider = ai.ServerProvider(cfg.AnthropicAPIKey, cfg.AIModel, cfg.AIBaseURL)
	}
	analyticsSvc := &analytics.Service{Pool: pool, Projects: projectsSvc}
	planningSvc := &planning.Service{Pool: pool, Projects: projectsSvc, Events: events}
	knowledgeSvc := &knowledge.Service{Pool: pool, Projects: projectsSvc, Events: events}
	searchSvc := &search.Service{Pool: pool}
	oauthSvc := &oauthmcp.Service{Pool: pool, Auth: authSvc, BaseURL: cfg.BaseURL}
	membershipSvc := &membership.Service{Pool: pool, Projects: projectsSvc, Mailer: mailer, BaseURL: cfg.BaseURL}
	workItemsSvc := &workitems.Service{Pool: pool, Projects: projectsSvc, Events: events, Pages: knowledgeSvc, MaxAttachmentBytes: cfg.AttachmentMaxBytes}
	publicationSvc := &publication.Service{Pool: pool, Projects: projectsSvc}
	intakeSvc := &intake.Service{Pool: pool, Projects: projectsSvc, Items: workItemsSvc}
	githubSvc := &github.Service{Pool: pool, Items: workItemsSvc}
	var aiStore storage.Store
	if cfg.Storage.Configured() {
		store, err := storage.NewS3(cfg.Storage)
		if err != nil {
			panic(err) // the config was checked at load; failing here is a wiring bug
		}
		workItemsSvc.Store = store
		knowledgeSvc.Store = store
		aiStore = store
	}
	approvalsSvc := &approvals.Service{Pool: pool, BaseURL: cfg.BaseURL}
	proposalsSvc := &proposals.Service{Pool: pool, Projects: projectsSvc, Items: workItemsSvc, Pages: knowledgeSvc, BaseURL: cfg.BaseURL}
	collabSvc := &collab.Service{Pool: pool, Pages: knowledgeSvc, TokenSecret: []byte(cfg.CollabTokenSecret), InternalSecret: cfg.CollabInternalSecret, ServerURL: cfg.CollabURL}
	// A page's text changed by the API, an agent or a restore is the truth: the live document is thrown away.
	knowledgeSvc.OnContentChanged = func(ctx context.Context, ws, page uuid.UUID) { _ = collabSvc.Reset(ctx, ws, page) }
	hub := &realtime.Hub{Pool: pool}
	if reg != nil {
		dropped := reg.Counter("alur_sse_streams_dropped_total", "Event streams cut off for being too slow to keep up.")
		hub.Dropped = func(d float64) { dropped(d) }
		reg.Collect("sse", func() ([]metrics.Sample, error) {
			return []metrics.Sample{{Name: "alur_sse_streams", Help: "Open event streams.", Type: "gauge", Value: float64(hub.Open())}}, nil
		})
	}
	streams := &realtime.Streams{Hub: hub, Pool: pool}
	if o.tune != nil {
		o.tune(hub, streams)
	}
	go func() {
		if err := hub.Run(o.ctx); err != nil {
			log.Error("live updates stopped", "error", err)
		}
	}()
	onboardingSvc := &onboarding.Service{Pool: pool}
	customersSvc := &customers.Service{Pool: pool, Projects: projectsSvc, Items: workItemsSvc}
	billingSvc := &billing.Service{Pool: pool, Events: events, Enforce: cfg.BillingEnforce, OperatorExtra: onboardingSvc.AdoptionRoute}
	var payssion *billing.Payssion
	if cfg.PayssionAPIKey != "" {
		base := billing.LivePayssionURL
		if cfg.PayssionSandbox {
			base = billing.SandboxPayssionURL
		}
		if cfg.PayssionBaseURL != "" {
			base = cfg.PayssionBaseURL
		}
		payssion = &billing.Payssion{APIKey: cfg.PayssionAPIKey, SecretKey: cfg.PayssionSecretKey, PaymentMethod: cfg.PayssionMethod, BaseURL: base, ReturnURL: cfg.BaseURL + "/app"}
		billingSvc.Provider = payssion
	}
	// Rate limits: sign-in and token calls per client address, the API per person or token, MCP per token.
	noLimit := func(next http.Handler) http.Handler { return next }
	authLimit, apiLimit, mcpLimit, publicLimit := noLimit, noLimit, noLimit, noLimit
	if lim := cfg.RateLimits.WithDefaults(); !lim.Off {
		ip := ratelimit.ClientIP(cfg.ClientIPHeader)
		authLimit = ratelimit.New(lim.AuthPerMinute, config.Burst(lim.AuthPerMinute)).Middleware(ip, true)
		// Forms and webhooks anyone may post to have a budget of their own, so they never use up the sign-in one.
		publicLimit = ratelimit.New(lim.AuthPerMinute*3, config.Burst(lim.AuthPerMinute*3)).Middleware(ip, true)
		apiLimit = ratelimit.New(lim.APIPerMinute, config.Burst(lim.APIPerMinute)).Middleware(ratelimit.Principal(ip), false)
		mcpLimit = ratelimit.New(lim.MCPPerMinute, config.Burst(lim.MCPPerMinute)).Middleware(ratelimit.Bearer(ip), false)
	}
	r.Route("/api/v2", func(r chi.Router) {
		r.Use(authSvc.Middleware)
		r.Use(apiLimit)
		r.With(authLimit).Mount("/auth", authSvc.Routes(cfg.IsProduction()))
		r.Mount("/tokens", authSvc.TokenRoutes())
		r.Mount("/account", authSvc.AccountRoutes())
		r.Mount("/approvals", approvalsSvc.Routes())
		r.Mount("/operator", billingSvc.OperatorRoutes(billing.OperatorPolicy{Emails: cfg.OperatorEmails, RequireMFA: cfg.OperatorRequireMFA, BreakGlassUntil: cfg.OperatorBreakGlassUntil}))
		intakeSvc.MountPublic(r.With(publicLimit))
		publicationSvc.MountPublic(r.With(publicLimit))
		githubSvc.MountPublic(r.With(publicLimit))
		r.Get("/public/funding", billingSvc.PublicFunding(cfg.PublicSiteOrigins, false))
		r.Mount("/invitations", membershipSvc.AcceptRoutes())
		r.Mount("/oauth", oauthSvc.ConsentRoutes())
		r.With(auth.Require).Get("/me", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			u, _ := auth.FromContext(r.Context())
			me := map[string]any{"id": u.ID, "email": u.Email, "name": u.Name}
			if _, viaToken := auth.TokenFrom(r.Context()); !viaToken {
				me["csrf_token"] = auth.CSRFTokenFor(r) // for the signed-in app; an API token has no use for it
			}
			httpx.WriteJSON(w, http.StatusOK, me)
			return nil
		}))
		r.Mount("/workspaces", tenant.Routes(pool, func(r chi.Router) {
			// A workspace that has not contributed is read-only: every change is refused with 402, except what is
			// mounted outside this group, the billing routes, which a read-only workspace needs in order to pay.
			r.Group(func(r chi.Router) {
				r.Use(billingSvc.WriteGuard)
				projectsSvc.Mount(r)
				workItemsSvc.Mount(r)
				workItemsSvc.MountExtras(r)
				workItemsSvc.MountPages(r)
				workItemsSvc.MountCriteria(r)
				proposalsSvc.Mount(r)
				(&drafts.Service{Pool: pool, Projects: projectsSvc}).Mount(r)
				(&stickies.Service{Pool: pool}).Mount(r)
				(&home.Service{Pool: pool, Projects: projectsSvc}).Mount(r)
				planningSvc.Mount(r)
				auditapi.Mount(r, pool)
				knowledgeSvc.Mount(r)
				membershipSvc.Mount(r)
				searchSvc.Mount(r)
				(&views.Service{Pool: pool, Projects: projectsSvc}).Mount(r)
				(&initiatives.Service{Pool: pool, Projects: projectsSvc}).Mount(r)
				(&releases.Service{Pool: pool, Projects: projectsSvc}).Mount(r)
				(&teamspaces.Service{Pool: pool, Projects: projectsSvc}).Mount(r)
				analyticsSvc.Mount(r)
				intakeSvc.Mount(r)
				publicationSvc.Mount(r)
				(&ai.Service{Pool: pool, Store: aiStore, Provider: aiProvider, Search: searchSvc, Items: workItemsSvc, Mine: workItemsSvc, Pages: knowledgeSvc, Intake: intakeSvc, AllowPrivate: !cfg.IsProduction()}).Mount(r)
				githubSvc.Mount(r)
				(&governance.Service{Pool: pool}).Mount(r)
				(&imports.Service{Pool: pool, Projects: projectsSvc, Items: workItemsSvc}).Mount(r)
				webhooks.New(pool, webhooks.Options{AllowPrivate: !cfg.IsProduction()}).Mount(r)
				(&dashboards.Service{Pool: pool, Insights: analyticsSvc}).Mount(r)
				customersSvc.Mount(r)
				(&templates.Service{Pool: pool}).Mount(r)
				(&notify.Service{Pool: pool}).Mount(r)
				streams.Mount(r)
				onboardingSvc.Mount(r)
				collabSvc.Mount(r)
			})
			billingSvc.Mount(r)
			(&preferences.Service{Pool: pool}).Mount(r)
		}))
	})
	// The collaboration server's own API: never for browsers, and a proxy should not route /internal/ to the internet.
	r.Mount("/internal/collab", collabSvc.InternalRoutes())
	if cfg.CollabURL != "" && cfg.CollabTokenSecret != "" {
		r.Handle("/collab", collabSvc.Proxy()) // the browser's live-editing connection, let in by its token
	}
	// The public site still reads the v1 address and shape of the funding totals.
	r.With(apiLimit).Get("/api/v1/public/funding", billingSvc.PublicFunding(cfg.PublicSiteOrigins, true))
	r.With(authLimit).Post("/webhooks/payssion", billingSvc.PayssionWebhook(payssion, log.Warn))
	mcpSrv, err := mcp.New(authSvc)
	if err != nil {
		panic(err) // the embedded catalog is part of the binary; failing here is a build bug
	}
	mcpSrv.MetadataURL = cfg.BaseURL + "/.well-known/oauth-protected-resource"
	mcpSrv.Approver = approvalsSvc
	mcpSrv.WriteGuard = billingSvc.Guard
	r.Group(func(r chi.Router) {
		r.Use(authLimit)
		oauthSvc.Mount(r)
	})
	mcpDeps := mcp.Deps{Pool: pool, Projects: projectsSvc, WorkItems: workItemsSvc, Planning: planningSvc, Knowledge: knowledgeSvc, Membership: membershipSvc, Search: searchSvc, Billing: billingSvc, Customers: customersSvc, Analytics: analyticsSvc, Proposals: proposalsSvc}
	mcp.Register(mcpSrv, mcpDeps)
	mcp.RegisterSetup(mcpSrv, mcpDeps)
	mcp.RegisterPages(mcpSrv, mcpDeps)
	mcp.RegisterCriteria(mcpSrv, mcpDeps)
	mcp.RegisterProposals(mcpSrv, mcpDeps)
	mcp.RegisterAttention(mcpSrv, mcpDeps)
	mcp.RegisterMembers(mcpSrv, mcpDeps)
	mcp.RegisterBatch(mcpSrv, mcpDeps)
	mcp.RegisterStates(mcpSrv, mcpDeps)
	mcp.RegisterMore(mcpSrv, mcpDeps)
	r.With(mcpLimit).Handle("/mcp", mcpSrv)

	web = withConnectOrigin(web, cfg.Storage.Endpoint)
	policy := pagePolicy(web)
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		if web != nil && r.URL.Path != "/api" && !strings.HasPrefix(r.URL.Path, "/api/") {
			spa(web, policy, w, r)
			return
		}
		httpx.WriteError(w, httpx.NotFound())
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, &httpx.Error{Status: 405, Code: "method_not_allowed", Message: "method not allowed"})
	})
	return r
}

// spa serves the built web app: a real file when there is one, otherwise
// index.html so that the browser router can render the page path.
func spa(web fs.FS, policy string, w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	if strings.HasPrefix(path.Base(name), ".") { // .gitkeep and friends are not pages
		httpx.WriteError(w, httpx.NotFound())
		return
	}
	if info, err := fs.Stat(web, name); err != nil || info.IsDir() {
		// A missing asset is a 404, not index.html pretending to be a script or an image.
		if strings.HasPrefix(name, "_app/") || path.Ext(name) != "" {
			httpx.WriteError(w, httpx.NotFound())
			return
		}
		name = "index.html"
	} else if strings.HasPrefix(name, "_app/immutable/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	if name == "service-worker.js" || name == "manifest.json" {
		w.Header().Set("Cache-Control", "no-cache") // a new build must reach the installed app at its next start
	}
	if name == "index.html" {
		w.Header().Set("Cache-Control", "no-cache")
		if policy != "" {
			w.Header().Set("Content-Security-Policy", policy)
		}
	}
	http.ServeFileFS(w, r, web, name) // #nosec G703 -- name is path.Clean-ed, rooted in the embedded web FS and checked with fs.Stat
}

var cspMeta = regexp.MustCompile(`<meta http-equiv="content-security-policy" content="([^"]*)"`)

// pagePolicy is the content security policy of the web app as a header. The build writes the policy into index.html as
// a meta tag (with the hash of its one inline script), which a browser honours but cannot use for frame-ancestors. The
// same policy is sent as a header with frame-ancestors added, so the pages cannot be framed by anyone.
func pagePolicy(web fs.FS) string {
	if web == nil {
		return ""
	}
	index, err := fs.ReadFile(web, "index.html")
	if err != nil {
		return ""
	}
	m := cspMeta.FindSubmatch(index)
	if m == nil {
		return ""
	}
	return string(m[1]) + "; frame-ancestors 'none'"
}
