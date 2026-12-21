package auth_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
	"github.com/labajkrystian/pet-in-vet/api/internal/dbtest"
	"github.com/labajkrystian/pet-in-vet/api/internal/httpserver"
	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

const secret = "0123456789abcdef0123456789abcdef"

type env struct {
	srv  *httptest.Server
	pool *pgxpool.Pool
	tok  *auth.Tokens
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.NewMigratedPool(t)
	tokens := auth.NewTokens(secret)
	svc, err := auth.NewService(repository.New(pool), tokens)
	require.NoError(t, err)
	h := auth.NewHandler(svc, true)
	srv := httptest.NewServer(httpserver.NewRouter(slog.New(slog.DiscardHandler), httpserver.WithRoutes(h.Routes)))
	t.Cleanup(srv.Close)
	return &env{srv: srv, pool: pool, tok: tokens}
}

type reply struct {
	status  int
	header  http.Header
	cookies []*http.Cookie
	body    map[string]any
	raw     string
}

func (e *env) do(t *testing.T, path string, body any, hdr map[string]string, cookie string) reply {
	t.Helper()
	var rd bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		rd = *bytes.NewReader(b)
	}
	req, err := http.NewRequest(http.MethodPost, e.srv.URL+path, &rd)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: "refresh_token", Value: cookie})
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	out := reply{status: resp.StatusCode, header: resp.Header, cookies: resp.Cookies(), raw: buf.String()}
	_ = json.Unmarshal(buf.Bytes(), &out.body)
	return out
}

func (r reply) refreshCookie() *http.Cookie {
	for _, c := range r.cookies {
		if c.Name == "refresh_token" {
			return c
		}
	}
	return nil
}

var mobile = map[string]string{"X-Client-Platform": "mobile"}

func creds(email string) map[string]string {
	return map[string]string{"email": email, "password": "a-long-enough-password", "displayName": "  Ann  "}
}

func TestRegister(t *testing.T) {
	e := newEnv(t)

	r := e.do(t, "/api/v1/auth/register", creds("  Ann@Example.COM "), nil, "")
	require.Equal(t, http.StatusCreated, r.status, r.raw)
	user := r.body["user"].(map[string]any)
	assert.Equal(t, "ann@example.com", user["email"])
	assert.Equal(t, "Ann", user["displayName"])
	assert.EqualValues(t, 900, r.body["expiresIn"])
	assert.NotContains(t, r.body, "refreshToken", "web gets the refresh token in a cookie only")
	assert.NotContains(t, r.raw, "password")

	// Access token is a valid JWT for the new user.
	id, err := e.tok.Parse(r.body["accessToken"].(string))
	require.NoError(t, err)
	assert.Equal(t, user["id"], id.String())

	// BR-04: HttpOnly, Secure, SameSite=Strict cookie, 30 days.
	c := r.refreshCookie()
	require.NotNil(t, c)
	assert.True(t, c.HttpOnly)
	assert.True(t, c.Secure)
	assert.Equal(t, http.SameSiteStrictMode, c.SameSite)
	assert.Equal(t, "/api/v1/auth", c.Path)
	assert.Equal(t, 30*24*3600, c.MaxAge)

	// Password and refresh token are stored only hashed.
	var hash string
	require.NoError(t, e.pool.QueryRow(context.Background(), "SELECT password_hash FROM users").Scan(&hash))
	assert.True(t, strings.HasPrefix(hash, "$argon2id$"))
	var n int
	require.NoError(t, e.pool.QueryRow(context.Background(),
		"SELECT count(*) FROM refresh_tokens WHERE token_hash = convert_to($1, 'UTF8')", c.Value).Scan(&n))
	assert.Zero(t, n)

	// Duplicate email (any case) is a conflict.
	dup := e.do(t, "/api/v1/auth/register", creds("ANN@example.com"), nil, "")
	assert.Equal(t, http.StatusConflict, dup.status)
	assert.Equal(t, "application/problem+json", dup.header.Get("Content-Type"))
}

func TestRegisterValidation(t *testing.T) {
	e := newEnv(t)
	tests := []struct {
		name  string
		body  map[string]string
		field string
	}{
		{"bad email", map[string]string{"email": "nope", "password": "a-long-enough-password"}, "email"},
		{"short password", map[string]string{"email": "a@example.com", "password": "short"}, "password"},
		{"long password", map[string]string{"email": "a@example.com", "password": strings.Repeat("x", 129)}, "password"},
		{"long name", map[string]string{"email": "a@example.com", "password": "a-long-enough-password", "displayName": strings.Repeat("n", 101)}, "displayName"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := e.do(t, "/api/v1/auth/register", tc.body, nil, "")
			assert.Equal(t, http.StatusUnprocessableEntity, r.status)
			assert.Contains(t, r.raw, `"field":"`+tc.field+`"`)
		})
	}
	r := e.do(t, "/api/v1/auth/register", nil, nil, "")
	assert.Equal(t, http.StatusBadRequest, r.status)
}

func TestLogin(t *testing.T) {
	e := newEnv(t)
	require.Equal(t, http.StatusCreated, e.do(t, "/api/v1/auth/register", creds("ann@example.com"), nil, "").status)

	ok := e.do(t, "/api/v1/auth/login", map[string]string{"email": "ANN@example.com", "password": "a-long-enough-password"}, nil, "")
	require.Equal(t, http.StatusOK, ok.status, ok.raw)
	require.NotNil(t, ok.refreshCookie())
	assert.NotEmpty(t, ok.body["accessToken"])

	m := e.do(t, "/api/v1/auth/login", map[string]string{"email": "ann@example.com", "password": "a-long-enough-password"}, mobile, "")
	require.Equal(t, http.StatusOK, m.status)
	assert.NotEmpty(t, m.body["refreshToken"], "mobile gets the refresh token in the body")
	assert.Nil(t, m.refreshCookie(), "mobile gets no cookie")

	wrong := e.do(t, "/api/v1/auth/login", map[string]string{"email": "ann@example.com", "password": "wrong-password-here"}, nil, "")
	unknown := e.do(t, "/api/v1/auth/login", map[string]string{"email": "nobody@example.com", "password": "wrong-password-here"}, nil, "")
	assert.Equal(t, http.StatusUnauthorized, wrong.status)
	assert.Equal(t, wrong.raw, unknown.raw, "wrong password and unknown email look the same")
	assert.Nil(t, wrong.refreshCookie())

	empty := e.do(t, "/api/v1/auth/login", map[string]string{"email": "", "password": ""}, nil, "")
	assert.Equal(t, http.StatusUnprocessableEntity, empty.status)
}

func TestRefreshRotationWeb(t *testing.T) {
	e := newEnv(t)
	reg := e.do(t, "/api/v1/auth/register", creds("ann@example.com"), nil, "")
	c1 := reg.refreshCookie().Value

	r2 := e.do(t, "/api/v1/auth/refresh", nil, nil, c1)
	require.Equal(t, http.StatusOK, r2.status, r2.raw)
	c2 := r2.refreshCookie()
	require.NotNil(t, c2)
	assert.NotEqual(t, c1, c2.Value, "refresh token is rotated")
	assert.NotEmpty(t, r2.body["accessToken"])
	assert.NotContains(t, r2.body, "refreshToken")

	// The new token works and rotates again.
	r3 := e.do(t, "/api/v1/auth/refresh", nil, nil, c2.Value)
	require.Equal(t, http.StatusOK, r3.status)
	assert.NotEqual(t, c2.Value, r3.refreshCookie().Value)

	// Missing or unknown tokens are 401.
	assert.Equal(t, http.StatusUnauthorized, e.do(t, "/api/v1/auth/refresh", nil, nil, "").status)
	assert.Equal(t, http.StatusUnauthorized, e.do(t, "/api/v1/auth/refresh", nil, nil, "unknown").status)
}

func TestRefreshRotationMobileHeaderAndCookiePrecedence(t *testing.T) {
	e := newEnv(t)
	reg := e.do(t, "/api/v1/auth/register", creds("ann@example.com"), mobile, "")
	t1 := reg.body["refreshToken"].(string)

	r2 := e.do(t, "/api/v1/auth/refresh", nil, map[string]string{"X-Client-Platform": "mobile", "X-Refresh-Token": t1}, "")
	require.Equal(t, http.StatusOK, r2.status, r2.raw)
	t2 := r2.body["refreshToken"].(string)
	assert.NotEqual(t, t1, t2)

	// If both are present the cookie wins: a valid cookie with a stale header succeeds.
	r3 := e.do(t, "/api/v1/auth/refresh", nil, map[string]string{"X-Refresh-Token": t1}, t2)
	assert.Equal(t, http.StatusOK, r3.status)
}

func TestReuseDetectionRevokesFamilyOnly(t *testing.T) {
	e := newEnv(t)
	body := map[string]string{"email": "ann@example.com", "password": "a-long-enough-password", "displayName": "Ann"}
	first := e.do(t, "/api/v1/auth/register", body, mobile, "")
	t1 := first.body["refreshToken"].(string)
	// A second login = a separate session (another family).
	other := e.do(t, "/api/v1/auth/login", body, mobile, "")
	o1 := other.body["refreshToken"].(string)

	hdr := func(tok string) map[string]string {
		return map[string]string{"X-Client-Platform": "mobile", "X-Refresh-Token": tok}
	}
	rot := e.do(t, "/api/v1/auth/refresh", nil, hdr(t1), "")
	require.Equal(t, http.StatusOK, rot.status)
	t2 := rot.body["refreshToken"].(string)

	// Replaying the already used token is rejected...
	replay := e.do(t, "/api/v1/auth/refresh", nil, hdr(t1), "")
	assert.Equal(t, http.StatusUnauthorized, replay.status)
	assert.Equal(t, "application/problem+json", replay.header.Get("Content-Type"))

	// ...and the legitimate successor of that session is revoked too.
	assert.Equal(t, http.StatusUnauthorized, e.do(t, "/api/v1/auth/refresh", nil, hdr(t2), "").status)

	// The other session is untouched.
	assert.Equal(t, http.StatusOK, e.do(t, "/api/v1/auth/refresh", nil, hdr(o1), "").status)

	var active int
	require.NoError(t, e.pool.QueryRow(context.Background(),
		"SELECT count(*) FROM refresh_tokens WHERE revoked_at IS NULL").Scan(&active))
	assert.Equal(t, 1, active, "only the other session's newest token is still active")
}

func TestExpiredRefreshTokenIsRejected(t *testing.T) {
	e := newEnv(t)
	reg := e.do(t, "/api/v1/auth/register", creds("ann@example.com"), mobile, "")
	tok := reg.body["refreshToken"].(string)

	_, err := e.pool.Exec(context.Background(),
		"UPDATE refresh_tokens SET created_at = now() - interval '31 days', expires_at = now() - interval '1 day'")
	require.NoError(t, err)

	r := e.do(t, "/api/v1/auth/refresh", nil, map[string]string{"X-Refresh-Token": tok}, "")
	assert.Equal(t, http.StatusUnauthorized, r.status)
}

func TestLogout(t *testing.T) {
	e := newEnv(t)
	reg := e.do(t, "/api/v1/auth/register", creds("ann@example.com"), nil, "")
	c1 := reg.refreshCookie().Value
	rot := e.do(t, "/api/v1/auth/refresh", nil, nil, c1)
	c2 := rot.refreshCookie().Value

	out := e.do(t, "/api/v1/auth/logout", nil, nil, c2)
	assert.Equal(t, http.StatusNoContent, out.status)
	cleared := out.refreshCookie()
	require.NotNil(t, cleared)
	assert.Negative(t, cleared.MaxAge, "cookie is cleared")

	// The session is gone.
	assert.Equal(t, http.StatusUnauthorized, e.do(t, "/api/v1/auth/refresh", nil, nil, c2).status)

	// Logout always succeeds, with a mobile header, an unknown token or no token at all.
	assert.Equal(t, http.StatusNoContent, e.do(t, "/api/v1/auth/logout", nil, map[string]string{"X-Refresh-Token": "unknown"}, "").status)
	assert.Equal(t, http.StatusNoContent, e.do(t, "/api/v1/auth/logout", nil, nil, "").status)
	assert.Equal(t, http.StatusNoContent, e.do(t, "/api/v1/auth/logout", nil, nil, c2).status, "idempotent")

	m := e.do(t, "/api/v1/auth/register", creds("bob@example.com"), mobile, "")
	mt := m.body["refreshToken"].(string)
	assert.Equal(t, http.StatusNoContent, e.do(t, "/api/v1/auth/logout", nil, map[string]string{"X-Refresh-Token": mt}, "").status)
	assert.Equal(t, http.StatusUnauthorized, e.do(t, "/api/v1/auth/refresh", nil, map[string]string{"X-Refresh-Token": mt}, "").status)
}

func TestConcurrentRefreshOfOneTokenAllowsOnlyOneWinner(t *testing.T) {
	e := newEnv(t)
	reg := e.do(t, "/api/v1/auth/register", creds("ann@example.com"), mobile, "")
	tok := reg.body["refreshToken"].(string)

	const n = 6
	results := make(chan int, n)
	start := make(chan struct{})
	for range n {
		go func() {
			<-start
			results <- e.do(t, "/api/v1/auth/refresh", nil, map[string]string{"X-Refresh-Token": tok}, "").status
		}()
	}
	close(start)
	wins := 0
	timeout := time.After(30 * time.Second)
	for range n {
		select {
		case s := <-results:
			if s == http.StatusOK {
				wins++
			}
		case <-timeout:
			t.Fatal("timeout")
		}
	}
	assert.LessOrEqual(t, wins, 1)
}
