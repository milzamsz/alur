// Package metrics exposes what operators need to alert on in the Prometheus text format: request
// rate and latency by route pattern, the job queue, database pool, and the age of the last backup.
//
// It is a small registry of its own rather than a client library: a handful of metric kinds, no
// extra dependency. A missing or failing signal is reported as such (collector_up 0), never as zero.
package metrics

import (
	"crypto/subtle"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Sample is one line of the exposition.
type Sample struct {
	Name   string
	Help   string
	Type   string // counter, gauge or histogram parts
	Labels map[string]string
	Value  float64
}

// A Collector produces gauges at scrape time. It returns an error when it cannot read its source.
type Collector func() ([]Sample, error)

// Registry holds the metrics of one process.
type Registry struct {
	mu         sync.Mutex
	counters   map[string]*counter
	histograms map[string]*histogram
	collectors map[string]Collector
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{counters: map[string]*counter{}, histograms: map[string]*histogram{}, collectors: map[string]Collector{}}
}

type counter struct {
	help   string
	labels []string
	values map[string]float64
	keys   map[string]map[string]string
}

type histogram struct {
	help    string
	labels  []string
	buckets []float64
	series  map[string]*series
}

type series struct {
	labels map[string]string
	counts []float64 // per bucket, cumulative is computed at scrape time
	sum    float64
	n      float64
}

func key(names, values []string) (string, map[string]string) {
	m := make(map[string]string, len(names))
	var b strings.Builder
	for i, n := range names {
		v := ""
		if i < len(values) {
			v = values[i]
		}
		m[n] = v
		b.WriteString(n)
		b.WriteByte(0)
		b.WriteString(v)
		b.WriteByte(0)
	}
	return b.String(), m
}

// Counter registers a counter family and returns a function that adds to it.
func (r *Registry) Counter(name, help string, labels ...string) func(delta float64, values ...string) {
	r.mu.Lock()
	c := &counter{help: help, labels: labels, values: map[string]float64{}, keys: map[string]map[string]string{}}
	r.counters[name] = c
	r.mu.Unlock()
	return func(delta float64, values ...string) {
		k, m := key(c.labels, values)
		r.mu.Lock()
		c.values[k] += delta
		c.keys[k] = m
		r.mu.Unlock()
	}
}

// Histogram registers a histogram family with the given upper bounds and returns its observe function.
func (r *Registry) Histogram(name, help string, buckets []float64, labels ...string) func(v float64, values ...string) {
	r.mu.Lock()
	h := &histogram{help: help, labels: labels, buckets: buckets, series: map[string]*series{}}
	r.histograms[name] = h
	r.mu.Unlock()
	return func(v float64, values ...string) {
		k, m := key(h.labels, values)
		r.mu.Lock()
		s := h.series[k]
		if s == nil {
			s = &series{labels: m, counts: make([]float64, len(h.buckets))}
			h.series[k] = s
		}
		for i, ub := range h.buckets {
			if v <= ub {
				s.counts[i]++
				break
			}
		}
		s.sum += v
		s.n++
		r.mu.Unlock()
	}
}

// Collect registers a collector under a name. The scrape reports collector_up for it.
func (r *Registry) Collect(name string, c Collector) {
	r.mu.Lock()
	r.collectors[name] = c
	r.mu.Unlock()
}

func esc(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s)
}

func labelString(m map[string]string, extra ...string) string {
	if len(m) == 0 && len(extra) == 0 {
		return ""
	}
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names)+len(extra)/2)
	for _, n := range names {
		parts = append(parts, n+`="`+esc(m[n])+`"`)
	}
	for i := 0; i+1 < len(extra); i += 2 {
		parts = append(parts, extra[i]+`="`+esc(extra[i+1])+`"`)
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func num(v float64) string {
	if math.IsInf(v, 1) {
		return "+Inf"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

type block struct {
	name, help, typ string
	lines           []string
	ordered         bool // histogram buckets must stay in increasing le order, so these lines are not re-sorted
}

// Write renders every metric. Output is sorted, so two scrapes of the same state are identical.
// Counters and histograms are copied under the lock; collectors, which may query a database, run after
// it is released so that a slow scrape never holds up the requests that are being counted.
func (r *Registry) Write(w io.Writer) {
	var blocks []block
	collectors := map[string]Collector{}

	r.mu.Lock()
	for name, c := range r.counters {
		b := block{name: name, help: c.help, typ: "counter"}
		for k, v := range c.values {
			b.lines = append(b.lines, name+labelString(c.keys[k])+" "+num(v))
		}
		blocks = append(blocks, b)
	}
	for name, h := range r.histograms {
		b := block{name: name, help: h.help, typ: "histogram", ordered: true}
		keys := make([]string, 0, len(h.series))
		for k := range h.series {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			s := h.series[k]
			cum := 0.0
			for i, ub := range h.buckets {
				cum += s.counts[i]
				b.lines = append(b.lines, name+"_bucket"+labelString(s.labels, "le", num(ub))+" "+num(cum))
			}
			b.lines = append(b.lines, name+"_bucket"+labelString(s.labels, "le", "+Inf")+" "+num(s.n))
			b.lines = append(b.lines, name+"_sum"+labelString(s.labels)+" "+num(s.sum))
			b.lines = append(b.lines, name+"_count"+labelString(s.labels)+" "+num(s.n))
		}
		blocks = append(blocks, b)
	}
	for n, c := range r.collectors {
		collectors[n] = c
	}
	r.mu.Unlock()

	up := block{name: "alur_collector_up", help: "1 when the collector could read its source, 0 when it could not; a missing signal is not a healthy one", typ: "gauge"}
	gauges := map[string]*block{}
	names := make([]string, 0, len(collectors))
	for n := range collectors {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		samples, err := collectors[n]()
		v := 1.0
		if err != nil {
			v = 0
		}
		up.lines = append(up.lines, "alur_collector_up"+labelString(map[string]string{"collector": n})+" "+num(v))
		if err != nil {
			continue
		}
		for _, s := range samples {
			b := gauges[s.Name]
			if b == nil {
				typ := s.Type
				if typ == "" {
					typ = "gauge"
				}
				b = &block{name: s.Name, help: s.Help, typ: typ}
				gauges[s.Name] = b
			}
			b.lines = append(b.lines, s.Name+labelString(s.Labels)+" "+num(s.Value))
		}
	}
	blocks = append(blocks, up)
	for _, b := range gauges {
		blocks = append(blocks, *b)
	}

	sort.Slice(blocks, func(i, j int) bool { return blocks[i].name < blocks[j].name })
	for _, b := range blocks {
		if !b.ordered {
			sort.Strings(b.lines)
		}
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n", b.name, b.help, b.name, b.typ)
		for _, l := range b.lines {
			fmt.Fprintln(w, l)
		}
	}
}

// Handler serves the exposition. With a token it demands "Authorization: Bearer <token>".
func (r *Registry) Handler(token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if token != "" {
			got, hasPrefix := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
			if !hasPrefix || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
				w.Header().Set("WWW-Authenticate", `Bearer realm="metrics"`)
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		r.Write(w)
	})
}
