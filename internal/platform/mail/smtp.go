// Package mail sends the e-mails Alur needs. It speaks plain SMTP, so any
// provider that offers an SMTP relay (SES, Resend, Postmark, a company server) works.
package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// SMTP sends mail through a relay. Port 465 uses implicit TLS; any other port
// starts in clear text and upgrades with STARTTLS when the server offers it.
type SMTP struct {
	Host, Port, User, Password string
	From                       string // an address such as "Alur <no-reply@alur.work>"
	Timeout                    time.Duration
	// TLSConfig is for tests; nil means the system roots and the host name.
	TLSConfig *tls.Config
}

func clean(s string) (string, error) {
	if strings.ContainsAny(s, "\r\n") {
		return "", errors.New("line break in a mail header value")
	}
	return s, nil
}

// SendMagicLink e-mails the sign-in link.
func (m SMTP) SendMagicLink(ctx context.Context, to, link string) error {
	body := "Sign in to Alur with this link. It works once and expires in 15 minutes.\r\n\r\n" + link +
		"\r\n\r\nMasuk ke Alur dengan tautan ini. Tautan hanya berlaku sekali dan kedaluwarsa dalam 15 menit.\r\n\r\n" +
		"If you did not ask for this, ignore this e-mail. / Abaikan e-mail ini bila Anda tidak memintanya.\r\n"
	return m.send(ctx, to, "Your Alur sign-in link", body)
}

// SendInvitation e-mails an invitation to a workspace.
func (m SMTP) SendInvitation(ctx context.Context, to, workspace, inviter, link string) error {
	for _, v := range []string{workspace, inviter} {
		if _, err := clean(v); err != nil {
			return err
		}
	}
	body := inviter + " invited you to " + workspace + " on Alur.\r\n\r\nAccept the invitation: " + link +
		"\r\n\r\nSign in with this e-mail address. The link works once and expires in 7 days.\r\n\r\n" +
		inviter + " mengundang Anda ke " + workspace + " di Alur. Masuk dengan alamat email ini. Tautan berlaku sekali dan kedaluwarsa dalam 7 hari.\r\n"
	return m.send(ctx, to, "You are invited to "+workspace+" on Alur", body)
}

func (m SMTP) send(ctx context.Context, to, subject, body string) error {
	to, err := clean(to)
	if err != nil {
		return err
	}
	from, err := clean(m.From)
	if err != nil {
		return err
	}
	envelope := from
	if i := strings.LastIndex(from, "<"); i >= 0 {
		envelope = strings.TrimSuffix(from[i+1:], ">")
	}
	msg := "From: " + from + "\r\nTo: " + to + "\r\nSubject: " + subject +
		"\r\nDate: " + time.Now().UTC().Format(time.RFC1123Z) +
		"\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + body

	timeout := m.Timeout
	if timeout == 0 {
		timeout = 15 * time.Second
	}
	addr := net.JoinHostPort(m.Host, m.Port)
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	cfg := m.TLSConfig
	if cfg == nil {
		cfg = &tls.Config{ServerName: m.Host, MinVersion: tls.VersionTLS12}
	}
	if m.Port == "465" {
		conn = tls.Client(conn, cfg)
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	c, err := smtp.NewClient(conn, m.Host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok && m.Port != "465" {
		if err := c.StartTLS(cfg); err != nil {
			return err
		}
	}
	if m.User != "" {
		if ok, _ := c.Extension("AUTH"); !ok {
			return errors.New("the SMTP server does not offer authentication")
		}
		if err := c.Auth(smtp.PlainAuth("", m.User, m.Password, m.Host)); err != nil {
			return err
		}
	}
	if err := c.Mail(envelope); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := fmt.Fprint(w, msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
