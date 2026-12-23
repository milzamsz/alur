// Package storagetest is a small S3-compatible server for tests: path-style objects, presigned URLs that must carry a
// signature and must not be expired, and the same errors a real bucket gives. It does not check the signature itself,
// so a test proves the shape of what the application hands out, not R2.
package storagetest

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Server is the fake bucket.
type Server struct {
	*httptest.Server
	Bucket string

	mu      sync.Mutex
	objects map[string]object
	// Now is the clock used to judge whether a presigned URL has expired.
	Now func() time.Time
}

type object struct {
	data        []byte
	contentType string
}

// New starts the fake. It is stopped when the test ends.
func New(t testing.TB, bucket string) *Server {
	t.Helper()
	s := &Server{Bucket: bucket, objects: map[string]object{}, Now: time.Now}
	s.Server = httptest.NewServer(http.HandlerFunc(s.handle))
	t.Cleanup(s.Close)
	return s
}

// Put stores an object directly, as if it had been uploaded.
func (s *Server) Put(key string, data []byte, contentType string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[key] = object{append([]byte(nil), data...), contentType}
}

// Has says whether an object is stored.
func (s *Server) Has(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.objects[key]
	return ok
}

// Keys lists the stored object keys.
func (s *Server) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.objects))
	for k := range s.objects {
		out = append(out, k)
	}
	return out
}

func (s *Server) fail(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>%s</Code><Message>%s</Message></Error>`, code, code)
}

// presignedOK checks what a presigned request must have: a signature, a date, a lifetime, and not to be over.
func (s *Server) presignedOK(r *http.Request) (int, string) {
	q := r.URL.Query()
	if q.Get("X-Amz-Signature") == "" {
		return http.StatusForbidden, "AccessDenied"
	}
	at, err := time.Parse("20060102T150405Z", q.Get("X-Amz-Date"))
	secs, err2 := strconv.Atoi(q.Get("X-Amz-Expires"))
	if err != nil || err2 != nil {
		return http.StatusForbidden, "AccessDenied"
	}
	if s.Now().After(at.Add(time.Duration(secs) * time.Second)) {
		return http.StatusForbidden, "ExpiredToken"
	}
	return 0, ""
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	prefix := "/" + s.Bucket + "/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		s.fail(w, http.StatusNotFound, "NoSuchBucket")
		return
	}
	key := strings.TrimPrefix(r.URL.Path, prefix)
	// Heads and deletes come from the application with its own signature in a header; puts and gets from clients with
	// a presigned query string.
	if r.Header.Get("Authorization") == "" {
		if st, code := s.presignedOK(r); st != 0 {
			s.fail(w, st, code)
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch r.Method {
	case http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		if want := r.Header.Get("Content-Length"); want != "" && want != strconv.Itoa(len(body)) {
			s.fail(w, http.StatusBadRequest, "IncompleteBody")
			return
		}
		s.objects[key] = object{body, r.Header.Get("Content-Type")}
		w.WriteHeader(http.StatusOK)
	case http.MethodGet, http.MethodHead:
		o, ok := s.objects[key]
		if !ok {
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			s.fail(w, http.StatusNotFound, "NoSuchKey")
			return
		}
		if cd := r.URL.Query().Get("response-content-disposition"); cd != "" {
			w.Header().Set("Content-Disposition", cd)
		}
		w.Header().Set("Content-Type", o.contentType)
		w.Header().Set("Content-Length", strconv.Itoa(len(o.data)))
		if r.Method == http.MethodGet {
			_, _ = w.Write(o.data)
		}
	case http.MethodDelete:
		delete(s.objects, key)
		w.WriteHeader(http.StatusNoContent)
	default:
		s.fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed")
	}
}
