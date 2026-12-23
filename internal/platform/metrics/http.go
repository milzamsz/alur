package metrics

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
)

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the real writer (flushing, deadlines).
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Flush keeps streaming responses working through the wrapper.
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

var latencyBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// HTTP returns middleware that counts requests and times them, labelled by the route PATTERN
// (/api/v2/workspaces/{ws}/projects/{ref}), never by the path, so an id or a slug cannot create
// a new series. A request that matched no route is labelled "unmatched". Install it at the top of
// the router, where chi already knows the route context.
func (r *Registry) HTTP() func(http.Handler) http.Handler {
	count := r.Counter("alur_http_requests_total", "HTTP requests by method, route pattern and status", "method", "route", "status")
	observe := r.Histogram("alur_http_request_duration_seconds", "HTTP request duration by route pattern", latencyBuckets, "route")
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w}
			next.ServeHTTP(sw, req)
			route := "unmatched"
			if rc := chi.RouteContext(req.Context()); rc != nil {
				if p := rc.RoutePattern(); p != "" {
					route = p
				}
			}
			status := sw.status
			if status == 0 {
				status = http.StatusOK
			}
			count(1, req.Method, route, strconv.Itoa(status))
			observe(time.Since(start).Seconds(), route)
		})
	}
}
