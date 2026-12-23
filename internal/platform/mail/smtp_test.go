package mail

import (
	"bufio"
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSMTP is a minimal SMTP server that records what it is given.
type fakeSMTP struct {
	ln   net.Listener
	mu   sync.Mutex
	rcpt []string
	from string
	data string
	auth string
}

func newFakeSMTP(t *testing.T) *fakeSMTP {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSMTP{ln: ln}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	return f
}

func (f *fakeSMTP) serve(c net.Conn) {
	defer c.Close()
	r, w := bufio.NewReader(c), bufio.NewWriter(c)
	say := func(s string) { w.WriteString(s + "\r\n"); w.Flush() }
	say("220 fake ESMTP")
	inData := false
	var data strings.Builder
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		if inData {
			if line == "." {
				inData = false
				f.mu.Lock()
				f.data = data.String()
				f.mu.Unlock()
				say("250 queued")
				continue
			}
			data.WriteString(line + "\n")
			continue
		}
		f.mu.Lock()
		switch {
		case strings.HasPrefix(line, "EHLO"), strings.HasPrefix(line, "HELO"):
			f.mu.Unlock()
			say("250-fake\r\n250 AUTH PLAIN")
			continue
		case strings.HasPrefix(line, "AUTH PLAIN"):
			f.auth = line
			f.mu.Unlock()
			say("235 ok")
			continue
		case strings.HasPrefix(line, "MAIL FROM:"):
			f.from = line
		case strings.HasPrefix(line, "RCPT TO:"):
			f.rcpt = append(f.rcpt, line)
		}
		f.mu.Unlock()
		switch {
		case line == "DATA":
			inData = true
			say("354 go")
		case line == "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (f *fakeSMTP) hostPort() (string, string) {
	h, p, _ := net.SplitHostPort(f.ln.Addr().String())
	return h, p
}

func TestSendMagicLink(t *testing.T) {
	f := newFakeSMTP(t)
	h, p := f.hostPort()
	m := SMTP{Host: h, Port: p, User: "user", Password: "pw", From: "Alur <no-reply@alur.work>", Timeout: 5 * time.Second}
	if err := m.SendMagicLink(context.Background(), "ada@example.com", "https://app.example/auth/magic-link/abc"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.Contains(f.from, "<no-reply@alur.work>") || len(f.rcpt) != 1 || !strings.Contains(f.rcpt[0], "<ada@example.com>") {
		t.Fatalf("envelope: from=%q rcpt=%v", f.from, f.rcpt)
	}
	if !strings.Contains(f.auth, "AUTH PLAIN") {
		t.Fatalf("no authentication: %q", f.auth)
	}
	for _, want := range []string{"Subject: Your Alur sign-in link", "To: ada@example.com", "https://app.example/auth/magic-link/abc", "Content-Type: text/plain; charset=utf-8"} {
		if !strings.Contains(f.data, want) {
			t.Fatalf("message lacks %q:\n%s", want, f.data)
		}
	}
}

func TestHeaderInjectionIsRefused(t *testing.T) {
	f := newFakeSMTP(t)
	h, p := f.hostPort()
	m := SMTP{Host: h, Port: p, From: "no-reply@alur.work", Timeout: 5 * time.Second}
	if err := m.SendMagicLink(context.Background(), "a@example.com\r\nBcc: evil@example.com", "https://x"); err == nil {
		t.Fatal("a line break in the recipient must be refused")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.rcpt) != 0 || f.data != "" {
		t.Fatalf("nothing may be sent: rcpt=%v", f.rcpt)
	}
	bad := SMTP{Host: h, Port: p, From: "no-reply@alur.work\r\nBcc: evil@example.com"}
	if err := bad.SendMagicLink(context.Background(), "a@example.com", "https://x"); err == nil {
		t.Fatal("a line break in the sender must be refused")
	}
}

func TestAnUnreachableServerIsAnError(t *testing.T) {
	m := SMTP{Host: "127.0.0.1", Port: "1", From: "a@example.com", Timeout: time.Second}
	if err := m.SendMagicLink(context.Background(), "a@example.com", "https://x"); err == nil {
		t.Fatal("expected an error")
	}
}
