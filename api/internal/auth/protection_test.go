package auth_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
	"github.com/labajkrystian/pet-in-vet/api/internal/httpserver"
	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
)

// noUsers is a Store where no account exists, so every login fails with invalid credentials.
type noUsers struct{}

func (noUsers) CreateUser(context.Context, repository.CreateUserParams) (repository.User, error) {
	return repository.User{}, pgx.ErrNoRows
}

func (noUsers) GetUserByEmail(context.Context, string) (repository.User, error) {
	return repository.User{}, pgx.ErrNoRows
}

func (noUsers) GetUserByID(context.Context, uuid.UUID) (repository.User, error) {
	return repository.User{}, pgx.ErrNoRows
}

func (noUsers) CreateRefreshToken(context.Context, repository.CreateRefreshTokenParams) (repository.RefreshToken, error) {
	return repository.RefreshToken{}, pgx.ErrNoRows
}

func (noUsers) GetRefreshTokenByHash(context.Context, []byte) (repository.RefreshToken, error) {
	return repository.RefreshToken{}, pgx.ErrNoRows
}

func (noUsers) RevokeRefreshToken(context.Context, repository.RevokeRefreshTokenParams) (repository.RefreshToken, error) {
	return repository.RefreshToken{}, pgx.ErrNoRows
}

func (noUsers) RevokeRefreshTokenFamily(context.Context, uuid.UUID) (int64, error) { return 0, nil }

func (noUsers) CreateEmailToken(context.Context, repository.CreateEmailTokenParams) (repository.EmailToken, error) {
	return repository.EmailToken{}, pgx.ErrNoRows
}

func (noUsers) ConsumeEmailToken(context.Context, repository.ConsumeEmailTokenParams) (repository.EmailToken, error) {
	return repository.EmailToken{}, pgx.ErrNoRows
}

func (noUsers) InvalidateEmailTokens(context.Context, repository.InvalidateEmailTokensParams) (int64, error) {
	return 0, nil
}

func (noUsers) MarkUserEmailVerified(context.Context, repository.MarkUserEmailVerifiedParams) error {
	return nil
}

func (noUsers) UpdateUserPassword(context.Context, repository.UpdateUserPasswordParams) error {
	return nil
}

func (noUsers) RevokeUserRefreshTokens(context.Context, uuid.UUID) (int64, error) { return 0, nil }

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func protectedRouter(t *testing.T, cfg auth.ProtectionConfig) http.Handler {
	t.Helper()
	svc, err := auth.NewService(noUsers{}, auth.NewTokens(secret))
	require.NoError(t, err)
	h := auth.NewHandler(svc, true, auth.WithProtection(auth.NewProtection(cfg)))
	return httpserver.NewRouter(slog.New(slog.DiscardHandler), httpserver.WithRoutes(h.Routes))
}

func post(h http.Handler, path, body, ip string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("CF-Connecting-IP", ip)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func loginBody(email string) string {
	return `{"email":"` + email + `","password":"wrong-password"}`
}

func TestIPRateLimitReturns429ThenRecovers(t *testing.T) {
	clk := &clock{t: time.Now()}
	h := protectedRouter(t, auth.ProtectionConfig{IPLimit: 3, EmailLimit: 100, LockThreshold: 100, Window: time.Minute, Now: clk.now})

	for i := range 3 {
		// a different email each time so only the IP limit can trigger
		rec := post(h, "/api/v1/auth/login", loginBody("u"+string(rune('a'+i))+"@example.com"), "203.0.113.7")
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	}
	rec := post(h, "/api/v1/auth/login", loginBody("ud@example.com"), "203.0.113.7")
	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))
	assert.NotEmpty(t, rec.Header().Get("Retry-After"))

	// another IP is not affected
	assert.Equal(t, http.StatusUnauthorized, post(h, "/api/v1/auth/login", loginBody("ue@example.com"), "203.0.113.8").Code)

	clk.advance(time.Minute + time.Second)
	assert.Equal(t, http.StatusUnauthorized, post(h, "/api/v1/auth/login", loginBody("uf@example.com"), "203.0.113.7").Code)
}

func TestEmailRateLimitReturns429AcrossIPs(t *testing.T) {
	clk := &clock{t: time.Now()}
	h := protectedRouter(t, auth.ProtectionConfig{IPLimit: 100, EmailLimit: 2, LockThreshold: 100, Now: clk.now})

	assert.Equal(t, http.StatusUnauthorized, post(h, "/api/v1/auth/login", loginBody("victim@example.com"), "198.51.100.1").Code)
	assert.Equal(t, http.StatusUnauthorized, post(h, "/api/v1/auth/login", loginBody("Victim@Example.com"), "198.51.100.2").Code)
	assert.Equal(t, http.StatusTooManyRequests, post(h, "/api/v1/auth/login", loginBody("victim@example.com"), "198.51.100.3").Code)
	assert.Equal(t, http.StatusTooManyRequests, post(h, "/api/v1/auth/register", `{"email":"victim@example.com","password":"long-enough-pass"}`, "198.51.100.4").Code)
}

func TestLockoutAfterFailuresLiftsAfterTimeout(t *testing.T) {
	clk := &clock{t: time.Now()}
	h := protectedRouter(t, auth.ProtectionConfig{
		IPLimit: 1000, EmailLimit: 1000, LockThreshold: 3, LockoutTimeout: 15 * time.Minute, Window: time.Hour, Now: clk.now,
	})

	for range 3 {
		assert.Equal(t, http.StatusUnauthorized, post(h, "/api/v1/auth/login", loginBody("lock@example.com"), "192.0.2.1").Code)
	}
	rec := post(h, "/api/v1/auth/login", loginBody("lock@example.com"), "192.0.2.1")
	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.Equal(t, "900", rec.Header().Get("Retry-After"))

	clk.advance(14 * time.Minute)
	assert.Equal(t, http.StatusTooManyRequests, post(h, "/api/v1/auth/login", loginBody("lock@example.com"), "192.0.2.1").Code)

	clk.advance(2 * time.Minute) // past the timeout: the lock lifts
	assert.Equal(t, http.StatusUnauthorized, post(h, "/api/v1/auth/login", loginBody("lock@example.com"), "192.0.2.1").Code)
}
