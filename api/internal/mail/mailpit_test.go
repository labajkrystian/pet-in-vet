package mail_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/labajkrystian/pet-in-vet/api/internal/mail"
)

// TestMailpitReceivesMessage sends through the local Mailpit (make dev) and reads it back from its API.
// It runs only when MAILPIT_API (for example http://localhost:8025) and SMTP_PORT are set.
func TestMailpitReceivesMessage(t *testing.T) {
	api := os.Getenv("MAILPIT_API")
	if api == "" {
		t.Skip("MAILPIT_API not set; start the stack with make dev to run this test")
	}
	port, err := strconv.Atoi(os.Getenv("SMTP_PORT"))
	require.NoError(t, err, "SMTP_PORT")
	host := os.Getenv("SMTP_HOST")
	if host == "" {
		host = "localhost"
	}
	s, err := mail.NewSMTPSender(mail.SMTPConfig{Host: host, Port: port, From: "petInVet <no-reply@petinvet.local>"})
	require.NoError(t, err)

	subject := fmt.Sprintf("Mailpit check %d", time.Now().UnixNano())
	require.NoError(t, s.Send(context.Background(), mail.Message{To: "ann@example.com", Subject: subject, Body: "hello"}))

	resp, err := http.Get(api + "/api/v1/messages") //nolint:noctx // test helper against a local service
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	var list struct {
		Messages []struct{ Subject string } `json:"messages"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&list))
	var subjects []string
	for _, m := range list.Messages {
		subjects = append(subjects, m.Subject)
	}
	assert.Contains(t, subjects, subject)
}
