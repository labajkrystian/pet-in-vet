package mail_test

import (
	"bufio"
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/labajkrystian/pet-in-vet/api/internal/mail"
)

// fakeSMTP is a minimal SMTP server that records the DATA of each message (like Mailpit does).
type fakeSMTP struct {
	ln   net.Listener
	mu   sync.Mutex
	data []string
	from []string
	rcpt []string
}

func newFakeSMTP(t *testing.T) *fakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	f := &fakeSMTP{ln: ln}
	t.Cleanup(func() { _ = ln.Close() })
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

func (f *fakeSMTP) port() int { return f.ln.Addr().(*net.TCPAddr).Port }

func (f *fakeSMTP) serve(c net.Conn) {
	defer func() { _ = c.Close() }()
	r := bufio.NewReader(c)
	say := func(s string) { _, _ = c.Write([]byte(s + "\r\n")) }
	say("220 fake ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		up := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(up, "EHLO"), strings.HasPrefix(up, "HELO"):
			say("250 fake")
		case strings.HasPrefix(up, "MAIL FROM:"):
			f.mu.Lock()
			f.from = append(f.from, line)
			f.mu.Unlock()
			say("250 ok")
		case strings.HasPrefix(up, "RCPT TO:"):
			f.mu.Lock()
			f.rcpt = append(f.rcpt, line)
			f.mu.Unlock()
			say("250 ok")
		case up == "DATA":
			say("354 go")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			f.mu.Lock()
			f.data = append(f.data, b.String())
			f.mu.Unlock()
			say("250 queued")
		case up == "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func TestSMTPSenderDeliversMessage(t *testing.T) {
	srv := newFakeSMTP(t)
	s, err := mail.NewSMTPSender(mail.SMTPConfig{Host: "127.0.0.1", Port: srv.port(), From: "petInVet <no-reply@petinvet.local>"})
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, s.Send(ctx, mail.Message{To: "ann@example.com", Subject: "Verify your email", Body: "line one\nhttp://x/verify?token=abc"}))

	srv.mu.Lock()
	defer srv.mu.Unlock()
	require.Len(t, srv.data, 1)
	assert.Contains(t, srv.from[0], "<no-reply@petinvet.local>")
	assert.Contains(t, srv.rcpt[0], "<ann@example.com>")
	d := srv.data[0]
	assert.Contains(t, d, "Subject: Verify your email\r\n")
	assert.Contains(t, d, "To: <ann@example.com>")
	assert.Contains(t, d, "line one\r\nhttp://x/verify?token=abc")
}

func TestSMTPSenderRejectsBadInput(t *testing.T) {
	_, err := mail.NewSMTPSender(mail.SMTPConfig{Host: "", Port: 25, From: "a@b.c"})
	assert.Error(t, err)
	_, err = mail.NewSMTPSender(mail.SMTPConfig{Host: "h", Port: 25, From: "nonsense"})
	assert.Error(t, err)

	srv := newFakeSMTP(t)
	s, err := mail.NewSMTPSender(mail.SMTPConfig{Host: "127.0.0.1", Port: srv.port(), From: "a@b.c"})
	require.NoError(t, err)
	assert.Error(t, s.Send(context.Background(), mail.Message{To: "bad", Subject: "x"}))
	assert.Error(t, s.Send(context.Background(), mail.Message{To: "a@b.c", Subject: "x\r\nBcc: evil@x.y"}), "header injection")
}

func TestSMTPSenderReportsConnectionFailure(t *testing.T) {
	srv := newFakeSMTP(t)
	port := srv.port()
	_ = srv.ln.Close()
	s, err := mail.NewSMTPSender(mail.SMTPConfig{Host: "127.0.0.1", Port: port, From: "a@b.c"})
	require.NoError(t, err)
	assert.Error(t, s.Send(context.Background(), mail.Message{To: "a@b.c", Subject: "x"}))
}
