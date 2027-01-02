package push_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
	"github.com/labajkrystian/pet-in-vet/api/internal/dbtest"
	"github.com/labajkrystian/pet-in-vet/api/internal/httpserver"
	"github.com/labajkrystian/pet-in-vet/api/internal/push"
	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

const secret = "0123456789abcdef0123456789abcdef"

type user struct {
	id    uuid.UUID
	token string
}

type recorder struct {
	invalid map[string]bool
	sent    []string
}

func (r *recorder) Send(_ context.Context, d push.Device, _ push.Message) error {
	if r.invalid[d.Token] {
		return push.ErrInvalidToken
	}
	r.sent = append(r.sent, d.Token)
	return nil
}

type env struct {
	srv  *httptest.Server
	pool *pgxpool.Pool
	tok  *auth.Tokens
	svc  *push.Service
	rec  *recorder
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.NewMigratedPool(t)
	tokens := auth.NewTokens(secret)
	rec := &recorder{invalid: map[string]bool{}}
	svc := push.NewService(push.NewPgStore(pool), rec, slog.New(slog.DiscardHandler))
	h := push.NewHandler(svc, tokens)
	srv := httptest.NewServer(httpserver.NewRouter(slog.New(slog.DiscardHandler), httpserver.WithRoutes(h.Routes)))
	t.Cleanup(srv.Close)
	return &env{srv: srv, pool: pool, tok: tokens, svc: svc, rec: rec}
}

func (e *env) newUser(t *testing.T) user {
	t.Helper()
	u, err := repository.New(e.pool).CreateUser(context.Background(), repository.CreateUserParams{
		Email: uuid.NewString() + "@example.com", PasswordHash: "x", DisplayName: "T",
	})
	require.NoError(t, err)
	token, err := e.tok.Issue(u.ID)
	require.NoError(t, err)
	return user{id: u.ID, token: token}
}

func (e *env) do(t *testing.T, u *user, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, e.srv.URL+path, rd)
	require.NoError(t, err)
	if u != nil {
		req.Header.Set("Authorization", "Bearer "+u.token)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestRegisterAndUnregister(t *testing.T) {
	e := newEnv(t)
	alice, bob := e.newUser(t), e.newUser(t)

	status, _ := e.do(t, nil, http.MethodPost, "/api/v1/push-devices", map[string]string{"platform": "ios", "token": "t1"})
	assert.Equal(t, http.StatusUnauthorized, status)

	status, body := e.do(t, &alice, http.MethodPost, "/api/v1/push-devices", map[string]string{"platform": "ios", "token": "t1"})
	require.Equal(t, http.StatusOK, status)
	id := body["id"].(string)
	assert.Equal(t, "ios", body["platform"])
	assert.NotContains(t, body, "token", "the token is never echoed")

	// Registering again is idempotent.
	status, body = e.do(t, &alice, http.MethodPost, "/api/v1/push-devices", map[string]string{"platform": "ios", "token": "t1"})
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, id, body["id"])

	status, body = e.do(t, &alice, http.MethodPost, "/api/v1/push-devices", map[string]string{"platform": "web", "token": ""})
	assert.Equal(t, http.StatusUnprocessableEntity, status)
	assert.Len(t, body["errors"], 2)

	// Another user cannot remove the device and learns nothing about it.
	status, _ = e.do(t, &bob, http.MethodDelete, "/api/v1/push-devices/"+id, nil)
	assert.Equal(t, http.StatusNotFound, status)
	status, _ = e.do(t, &alice, http.MethodDelete, "/api/v1/push-devices/not-a-uuid", nil)
	assert.Equal(t, http.StatusNotFound, status)

	status, _ = e.do(t, &alice, http.MethodDelete, "/api/v1/push-devices/"+id, nil)
	assert.Equal(t, http.StatusNoContent, status)
	status, _ = e.do(t, &alice, http.MethodDelete, "/api/v1/push-devices/"+id, nil)
	assert.Equal(t, http.StatusNotFound, status)
}

func TestTokenMovesToTheLatestUser(t *testing.T) {
	e := newEnv(t)
	alice, bob := e.newUser(t), e.newUser(t)
	for _, u := range []*user{&alice, &bob} {
		status, _ := e.do(t, u, http.MethodPost, "/api/v1/push-devices", map[string]string{"platform": "android", "token": "shared"})
		require.Equal(t, http.StatusOK, status)
	}
	require.NoError(t, e.svc.Notify(context.Background(), alice.id, push.Message{Title: "x"}))
	assert.Empty(t, e.rec.sent, "alice no longer owns the token")
	require.NoError(t, e.svc.Notify(context.Background(), bob.id, push.Message{Title: "x"}))
	assert.Equal(t, []string{"shared"}, e.rec.sent)
}

func TestInvalidTokensAreRemovedAfterSending(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	for _, tok := range []string{"good", "dead"} {
		status, _ := e.do(t, &alice, http.MethodPost, "/api/v1/push-devices", map[string]string{"platform": "android", "token": tok})
		require.Equal(t, http.StatusOK, status)
	}
	e.rec.invalid["dead"] = true

	require.NoError(t, e.svc.Notify(context.Background(), alice.id, push.Message{Title: "Rex: vaccination", Body: "is due today"}))
	assert.Equal(t, []string{"good"}, e.rec.sent)

	devices, err := push.NewPgStore(e.pool).ListByUser(context.Background(), alice.id)
	require.NoError(t, err)
	require.Len(t, devices, 1)
	assert.Equal(t, "good", devices[0].Token)
}

func TestDevicesAreDeletedWithTheUser(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	status, _ := e.do(t, &alice, http.MethodPost, "/api/v1/push-devices", map[string]string{"platform": "ios", "token": "t"})
	require.Equal(t, http.StatusOK, status)
	_, err := e.pool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", alice.id)
	require.NoError(t, err)
	var n int
	require.NoError(t, e.pool.QueryRow(context.Background(), "SELECT count(*) FROM push_devices").Scan(&n))
	assert.Zero(t, n)
}
