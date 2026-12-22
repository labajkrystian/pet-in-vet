package auth_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
	"github.com/labajkrystian/pet-in-vet/api/internal/dbtest"
	"github.com/labajkrystian/pet-in-vet/api/internal/httpserver"
	"github.com/labajkrystian/pet-in-vet/api/internal/mail"
	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
)

const baseURL = "http://app.test"

type mailEnv struct {
	*env
	rec   *mail.Recorder
	clock *atomic.Int64 // unix nanoseconds
}

func newMailEnv(t *testing.T) *mailEnv {
	t.Helper()
	pool := dbtest.NewMigratedPool(t)
	rec := &mail.Recorder{}
	clock := &atomic.Int64{}
	clock.Store(time.Now().UnixNano())
	tokens := auth.NewTokens(secret)
	svc, err := auth.NewService(repository.New(pool), tokens,
		auth.WithMailer(rec, baseURL),
		auth.WithLogger(slog.New(slog.DiscardHandler)),
		auth.WithClock(func() time.Time { return time.Unix(0, clock.Load()) }))
	require.NoError(t, err)
	h := auth.NewHandler(svc, true)
	srv := httptest.NewServer(httpserver.NewRouter(slog.New(slog.DiscardHandler), httpserver.WithRoutes(h.Routes)))
	t.Cleanup(srv.Close)
	return &mailEnv{env: &env{srv: srv, pool: pool, tok: tokens}, rec: rec, clock: clock}
}

func (e *mailEnv) advance(d time.Duration) { e.clock.Add(int64(d)) }

var tokenRe = regexp.MustCompile(`\?token=([A-Za-z0-9_%-]+)`)

// lastToken returns the token in the link of the latest message and checks the link page.
func (e *mailEnv) lastToken(t *testing.T, page string) string {
	t.Helper()
	msgs := e.rec.Messages()
	require.NotEmpty(t, msgs)
	body := msgs[len(msgs)-1].Body
	require.Contains(t, body, baseURL+"/"+page+"?token=")
	m := tokenRe.FindStringSubmatch(body)
	require.Len(t, m, 2)
	tok, err := url.QueryUnescape(m[1])
	require.NoError(t, err)
	return tok
}

func (e *mailEnv) register(t *testing.T, email, password string) {
	t.Helper()
	r := e.do(t, "/api/v1/auth/register", map[string]string{"email": email, "password": password}, nil, "")
	require.Equal(t, http.StatusCreated, r.status, r.raw)
}

func (e *mailEnv) verified(t *testing.T, email string) bool {
	t.Helper()
	var v bool
	require.NoError(t, e.pool.QueryRow(context.Background(), `SELECT email_verified_at IS NOT NULL FROM users WHERE email = $1`, email).Scan(&v))
	return v
}

func TestRegisterSendsVerificationEmailAndTokenIsStoredHashed(t *testing.T) {
	e := newMailEnv(t)
	e.register(t, "Ann@Example.com", "correct horse battery")

	msgs := e.rec.Messages()
	require.Len(t, msgs, 1)
	assert.Equal(t, "ann@example.com", msgs[0].To)
	token := e.lastToken(t, "verify-email")

	var n int
	require.NoError(t, e.pool.QueryRow(context.Background(), `SELECT count(*) FROM email_tokens WHERE token_hash = convert_to($1, 'UTF8')`, token).Scan(&n))
	assert.Zero(t, n, "the raw token must not be stored")
	assert.False(t, e.verified(t, "ann@example.com"))
}

func TestVerifyEmailIsSingleUse(t *testing.T) {
	e := newMailEnv(t)
	e.register(t, "ann@example.com", "correct horse battery")
	token := e.lastToken(t, "verify-email")

	r := e.do(t, "/api/v1/auth/verify-email", map[string]string{"token": token}, nil, "")
	require.Equal(t, http.StatusNoContent, r.status, r.raw)
	assert.True(t, e.verified(t, "ann@example.com"))

	r = e.do(t, "/api/v1/auth/verify-email", map[string]string{"token": token}, nil, "")
	assert.Equal(t, http.StatusBadRequest, r.status)
	assert.Contains(t, r.header.Get("Content-Type"), "application/problem+json")
}

func TestVerifyEmailTokenExpires(t *testing.T) {
	e := newMailEnv(t)
	e.register(t, "ann@example.com", "correct horse battery")
	token := e.lastToken(t, "verify-email")

	e.advance(auth.VerifyEmailTTL + time.Second)
	r := e.do(t, "/api/v1/auth/verify-email", map[string]string{"token": token}, nil, "")
	assert.Equal(t, http.StatusBadRequest, r.status)
	assert.False(t, e.verified(t, "ann@example.com"))
}

func TestVerifyEmailTokenValidJustBeforeExpiry(t *testing.T) {
	e := newMailEnv(t)
	e.register(t, "ann@example.com", "correct horse battery")
	token := e.lastToken(t, "verify-email")

	e.advance(auth.VerifyEmailTTL - time.Minute)
	r := e.do(t, "/api/v1/auth/verify-email", map[string]string{"token": token}, nil, "")
	assert.Equal(t, http.StatusNoContent, r.status)
}

func TestVerifyEmailRejectsGarbageAndWrongPurpose(t *testing.T) {
	e := newMailEnv(t)
	e.register(t, "ann@example.com", "correct horse battery")
	for _, tok := range []string{"", "nope", strings.Repeat("a", 300)} {
		r := e.do(t, "/api/v1/auth/verify-email", map[string]string{"token": tok}, nil, "")
		assert.Equal(t, http.StatusBadRequest, r.status, tok)
	}

	// A verification token cannot reset a password.
	token := e.lastToken(t, "verify-email")
	r := e.do(t, "/api/v1/auth/reset-password", map[string]string{"token": token, "password": "a brand new password"}, nil, "")
	assert.Equal(t, http.StatusBadRequest, r.status)
	assert.False(t, e.verified(t, "ann@example.com"))
}

func TestResendVerificationReplacesOldLinkAndDoesNotRevealAccounts(t *testing.T) {
	e := newMailEnv(t)
	e.register(t, "ann@example.com", "correct horse battery")
	first := e.lastToken(t, "verify-email")

	r := e.do(t, "/api/v1/auth/resend-verification", map[string]string{"email": "ann@example.com"}, nil, "")
	require.Equal(t, http.StatusAccepted, r.status)
	require.Len(t, e.rec.Messages(), 2)
	second := e.lastToken(t, "verify-email")
	require.NotEqual(t, first, second)

	assert.Equal(t, http.StatusBadRequest, e.do(t, "/api/v1/auth/verify-email", map[string]string{"token": first}, nil, "").status)
	assert.Equal(t, http.StatusNoContent, e.do(t, "/api/v1/auth/verify-email", map[string]string{"token": second}, nil, "").status)

	// Verified and unknown addresses: same 202, no mail.
	before := len(e.rec.Messages())
	for _, addr := range []string{"ann@example.com", "ghost@example.com"} {
		r := e.do(t, "/api/v1/auth/resend-verification", map[string]string{"email": addr}, nil, "")
		assert.Equal(t, http.StatusAccepted, r.status, addr)
	}
	assert.Len(t, e.rec.Messages(), before)

	r = e.do(t, "/api/v1/auth/resend-verification", map[string]string{"email": "not-an-email"}, nil, "")
	assert.Equal(t, http.StatusUnprocessableEntity, r.status)
}

func TestForgotAndResetPassword(t *testing.T) {
	e := newMailEnv(t)
	e.register(t, "ann@example.com", "correct horse battery")
	loginBefore := e.do(t, "/api/v1/auth/login", map[string]string{"email": "ann@example.com", "password": "correct horse battery"}, map[string]string{"X-Client-Platform": "mobile"}, "")
	require.Equal(t, http.StatusOK, loginBefore.status)
	oldRefresh, _ := loginBefore.body["refreshToken"].(string)
	require.NotEmpty(t, oldRefresh)

	r := e.do(t, "/api/v1/auth/forgot-password", map[string]string{"email": "Ann@Example.com"}, nil, "")
	require.Equal(t, http.StatusAccepted, r.status)
	token := e.lastToken(t, "reset-password")

	r = e.do(t, "/api/v1/auth/reset-password", map[string]string{"token": token, "password": "short"}, nil, "")
	assert.Equal(t, http.StatusUnprocessableEntity, r.status)

	r = e.do(t, "/api/v1/auth/reset-password", map[string]string{"token": token, "password": "a brand new password"}, nil, "")
	require.Equal(t, http.StatusNoContent, r.status, r.raw)

	assert.Equal(t, http.StatusUnauthorized, e.do(t, "/api/v1/auth/login", map[string]string{"email": "ann@example.com", "password": "correct horse battery"}, nil, "").status)
	assert.Equal(t, http.StatusOK, e.do(t, "/api/v1/auth/login", map[string]string{"email": "ann@example.com", "password": "a brand new password"}, nil, "").status)
	assert.Equal(t, http.StatusUnauthorized, e.do(t, "/api/v1/auth/refresh", nil, map[string]string{"X-Refresh-Token": oldRefresh}, "").status, "old sessions are signed out")
	assert.True(t, e.verified(t, "ann@example.com"))

	// Single use.
	r = e.do(t, "/api/v1/auth/reset-password", map[string]string{"token": token, "password": "yet another password"}, nil, "")
	assert.Equal(t, http.StatusBadRequest, r.status)
}

func TestResetTokenExpiresAfterOneHour(t *testing.T) {
	e := newMailEnv(t)
	e.register(t, "ann@example.com", "correct horse battery")
	e.do(t, "/api/v1/auth/forgot-password", map[string]string{"email": "ann@example.com"}, nil, "")
	token := e.lastToken(t, "reset-password")

	e.advance(auth.ResetPasswordTTL + time.Second)
	r := e.do(t, "/api/v1/auth/reset-password", map[string]string{"token": token, "password": "a brand new password"}, nil, "")
	assert.Equal(t, http.StatusBadRequest, r.status)
	assert.Equal(t, http.StatusOK, e.do(t, "/api/v1/auth/login", map[string]string{"email": "ann@example.com", "password": "correct horse battery"}, nil, "").status, "password unchanged")
}

func TestNewResetLinkInvalidatesOlderOne(t *testing.T) {
	e := newMailEnv(t)
	e.register(t, "ann@example.com", "correct horse battery")
	e.do(t, "/api/v1/auth/forgot-password", map[string]string{"email": "ann@example.com"}, nil, "")
	first := e.lastToken(t, "reset-password")
	e.do(t, "/api/v1/auth/forgot-password", map[string]string{"email": "ann@example.com"}, nil, "")
	second := e.lastToken(t, "reset-password")

	assert.Equal(t, http.StatusBadRequest, e.do(t, "/api/v1/auth/reset-password", map[string]string{"token": first, "password": "a brand new password"}, nil, "").status)
	assert.Equal(t, http.StatusNoContent, e.do(t, "/api/v1/auth/reset-password", map[string]string{"token": second, "password": "a brand new password"}, nil, "").status)
}

func TestForgotPasswordUnknownEmailLooksTheSame(t *testing.T) {
	e := newMailEnv(t)
	r := e.do(t, "/api/v1/auth/forgot-password", map[string]string{"email": "ghost@example.com"}, nil, "")
	assert.Equal(t, http.StatusAccepted, r.status)
	assert.Empty(t, e.rec.Messages())
}

func TestMailFailureDoesNotBreakRegistrationOrLeakToClient(t *testing.T) {
	e := newMailEnv(t)
	e.rec.Err = assert.AnError
	e.register(t, "ann@example.com", "correct horse battery")
	r := e.do(t, "/api/v1/auth/forgot-password", map[string]string{"email": "ann@example.com"}, nil, "")
	assert.Equal(t, http.StatusAccepted, r.status)
}
