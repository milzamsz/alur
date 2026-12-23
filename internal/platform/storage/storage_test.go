package storage_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"alur.work/v2/internal/platform/storage"
	"alur.work/v2/internal/platform/storage/storagetest"
)

func newStore(t *testing.T) (*storage.S3, *storagetest.Server) {
	t.Helper()
	srv := storagetest.New(t, "alur")
	s, err := storage.NewS3(storage.Config{Endpoint: srv.URL, Bucket: "alur", AccessKeyID: "k", SecretAccessKey: "s"})
	if err != nil {
		t.Fatal(err)
	}
	return s, srv
}

func do(t *testing.T, method, url string, headers map[string]string, body []byte) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func TestUploadDownloadAndDeleteThroughPresignedURLs(t *testing.T) {
	s, srv := newStore(t)
	ctx := context.Background()
	data := []byte("hello attachment")

	up, err := s.PresignPut(ctx, "ws/item/att", "text/plain", int64(len(data)), 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if up.Method != http.MethodPut || !strings.Contains(up.URL, "/alur/ws/item/att") || !strings.Contains(up.URL, "X-Amz-Signature=") {
		t.Fatalf("upload = %+v", up)
	}
	if res := do(t, up.Method, up.URL, up.Headers, data); res.StatusCode != 200 {
		t.Fatalf("PUT = %d", res.StatusCode)
	}
	if n, err := s.Size(ctx, "ws/item/att"); err != nil || n != int64(len(data)) {
		t.Fatalf("size = %d %v", n, err)
	}

	link, err := s.PresignGet(ctx, "ws/item/att", "my file (1).txt", 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	res := do(t, "GET", link, nil, nil)
	got, _ := io.ReadAll(res.Body)
	// the browser is told to save it, never to show it, and the file name survives
	if res.StatusCode != 200 || string(got) != string(data) || !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment;") || !strings.Contains(res.Header.Get("Content-Disposition"), "my%20file%20%281%29.txt") {
		t.Fatalf("GET = %d %q %q", res.StatusCode, got, res.Header.Get("Content-Disposition"))
	}

	if err := s.Delete(ctx, "ws/item/att"); err != nil || srv.Has("ws/item/att") {
		t.Fatalf("delete = %v, still there: %v", err, srv.Has("ws/item/att"))
	}
	if _, err := s.Size(ctx, "ws/item/att"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("size after delete = %v", err)
	}
	if err := s.Delete(ctx, "ws/item/att"); err != nil {
		t.Fatalf("deleting what is gone is not an error: %v", err)
	}
}

func TestAPresignedURLStopsWorkingWhenItExpires(t *testing.T) {
	s, srv := newStore(t)
	srv.Put("k", []byte("x"), "text/plain")
	link, err := s.PresignGet(context.Background(), "k", "x.txt", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if res := do(t, "GET", link, nil, nil); res.StatusCode != 200 {
		t.Fatalf("fresh link = %d", res.StatusCode)
	}
	srv.Now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	if res := do(t, "GET", link, nil, nil); res.StatusCode != 403 {
		t.Fatalf("expired link = %d", res.StatusCode)
	}
	// and a request without a signature is refused
	if res := do(t, "GET", strings.SplitN(link, "?", 2)[0], nil, nil); res.StatusCode != 403 {
		t.Fatalf("unsigned = %d", res.StatusCode)
	}
}

func TestConfigIsChecked(t *testing.T) {
	for name, c := range map[string]storage.Config{
		"nothing":    {},
		"no keys":    {Endpoint: "https://x.example", Bucket: "b"},
		"bad scheme": {Endpoint: "ftp://x.example", Bucket: "b", AccessKeyID: "k", SecretAccessKey: "s"},
		"no host":    {Endpoint: "https://", Bucket: "b", AccessKeyID: "k", SecretAccessKey: "s"},
		"not a url":  {Endpoint: "::::", Bucket: "b", AccessKeyID: "k", SecretAccessKey: "s"},
	} {
		if _, err := storage.NewS3(c); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if (storage.Config{Endpoint: "https://x.example", Bucket: "b", AccessKeyID: "k", SecretAccessKey: "s"}).Configured() != true {
		t.Error("a full config is configured")
	}
}
