package clinics_test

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
	"github.com/labajkrystian/pet-in-vet/api/internal/clinics"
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

type user struct {
	id    uuid.UUID
	token string
}

type reply struct {
	status int
	body   map[string]any
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.NewMigratedPool(t)
	tokens := auth.NewTokens(secret)
	h := clinics.NewHandler(clinics.NewService(clinics.NewPgStore(pool)), tokens)
	srv := httptest.NewServer(httpserver.NewRouter(slog.New(slog.DiscardHandler), httpserver.WithRoutes(h.Routes)))
	t.Cleanup(srv.Close)
	return &env{srv: srv, pool: pool, tok: tokens}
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

func (e *env) do(t *testing.T, method, path, token string, body any) reply {
	t.Helper()
	var rd bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&rd).Encode(body))
	}
	req, err := http.NewRequest(method, e.srv.URL+path, &rd)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	out := reply{status: resp.StatusCode}
	_ = json.NewDecoder(resp.Body).Decode(&out.body)
	return out
}

func (e *env) clinic(t *testing.T, u user, name string) string {
	t.Helper()
	r := e.do(t, http.MethodPost, "/api/v1/clinics", u.token, map[string]any{"name": name})
	require.Equal(t, http.StatusCreated, r.status, r.body)
	return r.body["id"].(string)
}

func (e *env) vet(t *testing.T, u user, clinicID, name string) string {
	t.Helper()
	r := e.do(t, http.MethodPost, "/api/v1/clinics/"+clinicID+"/vets", u.token, map[string]any{"name": name})
	require.Equal(t, http.StatusCreated, r.status, r.body)
	return r.body["id"].(string)
}

func TestClinicCRUD(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)

	r := e.do(t, http.MethodPost, "/api/v1/clinics", alice.token, map[string]any{
		"name": " Happy Paws ", "address": "1 Main St", "phone": "123", "email": "a@b.pl",
	})
	require.Equal(t, http.StatusCreated, r.status, r.body)
	assert.Equal(t, "Happy Paws", r.body["name"])
	assert.Equal(t, alice.id.String(), r.body["createdBy"])
	id := r.body["id"].(string)

	r = e.do(t, http.MethodGet, "/api/v1/clinics/"+id, alice.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	assert.Equal(t, "1 Main St", r.body["address"])

	r = e.do(t, http.MethodPatch, "/api/v1/clinics/"+id, alice.token, map[string]any{"name": "Sad Paws", "address": ""})
	require.Equal(t, http.StatusOK, r.status, r.body)
	assert.Equal(t, "Sad Paws", r.body["name"])
	assert.Equal(t, "", r.body["address"])
	assert.Equal(t, "123", r.body["phone"], "omitted fields stay")

	r = e.do(t, http.MethodGet, "/api/v1/clinics", alice.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	assert.Len(t, r.body["items"], 1)

	r = e.do(t, http.MethodDelete, "/api/v1/clinics/"+id, alice.token, nil)
	assert.Equal(t, http.StatusNoContent, r.status)
	r = e.do(t, http.MethodGet, "/api/v1/clinics/"+id, alice.token, nil)
	assert.Equal(t, http.StatusNotFound, r.status)
}

func TestClinicValidation(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	long := string(bytes.Repeat([]byte("x"), 201))
	for name, body := range map[string]map[string]any{
		"missing name": {"address": "x"},
		"blank name":   {"name": "   "},
		"long name":    {"name": long},
	} {
		t.Run(name, func(t *testing.T) {
			r := e.do(t, http.MethodPost, "/api/v1/clinics", alice.token, body)
			assert.Equal(t, http.StatusUnprocessableEntity, r.status)
		})
	}
	id := e.clinic(t, alice, "Ok")
	r := e.do(t, http.MethodPatch, "/api/v1/clinics/"+id, alice.token, map[string]any{"name": ""})
	assert.Equal(t, http.StatusUnprocessableEntity, r.status)
}

func TestVetCRUD(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	cid := e.clinic(t, alice, "Clinic")

	r := e.do(t, http.MethodPost, "/api/v1/clinics/"+cid+"/vets", alice.token, map[string]any{"name": "Dr Who", "phone": "9"})
	require.Equal(t, http.StatusCreated, r.status, r.body)
	assert.Equal(t, cid, r.body["clinicId"])
	vid := r.body["id"].(string)

	r = e.do(t, http.MethodGet, "/api/v1/vets/"+vid, alice.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	assert.Equal(t, "Dr Who", r.body["name"])

	r = e.do(t, http.MethodPatch, "/api/v1/vets/"+vid, alice.token, map[string]any{"email": "dr@who.pl"})
	require.Equal(t, http.StatusOK, r.status, r.body)
	assert.Equal(t, "dr@who.pl", r.body["email"])
	assert.Equal(t, "Dr Who", r.body["name"])
	assert.Equal(t, cid, r.body["clinicId"])

	r = e.do(t, http.MethodGet, "/api/v1/clinics/"+cid+"/vets", alice.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	assert.Len(t, r.body["items"], 1)
	r = e.do(t, http.MethodGet, "/api/v1/vets", alice.token, nil)
	assert.Len(t, r.body["items"], 1)

	r = e.do(t, http.MethodPost, "/api/v1/clinics/"+cid+"/vets", alice.token, map[string]any{"name": ""})
	assert.Equal(t, http.StatusUnprocessableEntity, r.status)

	r = e.do(t, http.MethodDelete, "/api/v1/vets/"+vid, alice.token, nil)
	assert.Equal(t, http.StatusNoContent, r.status)
	r = e.do(t, http.MethodGet, "/api/v1/vets/"+vid, alice.token, nil)
	assert.Equal(t, http.StatusNotFound, r.status)
}

func TestDeletingClinicDeletesItsVets(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	cid := e.clinic(t, alice, "Clinic")
	vid := e.vet(t, alice, cid, "Vet")

	require.Equal(t, http.StatusNoContent, e.do(t, http.MethodDelete, "/api/v1/clinics/"+cid, alice.token, nil).status)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodGet, "/api/v1/vets/"+vid, alice.token, nil).status)
}

// A user sees only their own clinics and vets (BR-14): everything of another user is 404 or absent.
func TestUserSeesOnlyOwnClinicsAndVets(t *testing.T) {
	e := newEnv(t)
	alice, bob := e.newUser(t), e.newUser(t)
	cid := e.clinic(t, alice, "Alice clinic")
	vid := e.vet(t, alice, cid, "Alice vet")
	bobClinic := e.clinic(t, bob, "Bob clinic")

	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/clinics/" + cid},
		{http.MethodPatch, "/api/v1/clinics/" + cid},
		{http.MethodDelete, "/api/v1/clinics/" + cid},
		{http.MethodGet, "/api/v1/clinics/" + cid + "/vets"},
		{http.MethodPost, "/api/v1/clinics/" + cid + "/vets"},
		{http.MethodGet, "/api/v1/vets/" + vid},
		{http.MethodPatch, "/api/v1/vets/" + vid},
		{http.MethodDelete, "/api/v1/vets/" + vid},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			r := e.do(t, tc.method, tc.path, bob.token, map[string]any{"name": "hijack"})
			assert.Equal(t, http.StatusNotFound, r.status)
		})
	}

	r := e.do(t, http.MethodGet, "/api/v1/clinics", bob.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	items := r.body["items"].([]any)
	require.Len(t, items, 1)
	assert.Equal(t, bobClinic, items[0].(map[string]any)["id"])
	assert.Empty(t, e.do(t, http.MethodGet, "/api/v1/vets", bob.token, nil).body["items"])

	// Alice's data is untouched.
	r = e.do(t, http.MethodGet, "/api/v1/clinics/"+cid, alice.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	assert.Equal(t, "Alice clinic", r.body["name"])
	assert.Equal(t, http.StatusOK, e.do(t, http.MethodGet, "/api/v1/vets/"+vid, alice.token, nil).status)
}

func TestRequiresAuthAndValidIDs(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	assert.Equal(t, http.StatusUnauthorized, e.do(t, http.MethodGet, "/api/v1/clinics", "", nil).status)
	assert.Equal(t, http.StatusUnauthorized, e.do(t, http.MethodGet, "/api/v1/vets", "", nil).status)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodGet, "/api/v1/clinics/not-a-uuid", alice.token, nil).status)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodGet, "/api/v1/vets/"+uuid.NewString(), alice.token, nil).status)
}

func TestPagination(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	for _, n := range []string{"a", "b", "c"} {
		e.clinic(t, alice, n)
	}
	r := e.do(t, http.MethodGet, "/api/v1/clinics?limit=2", alice.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	assert.Len(t, r.body["items"], 2)
	next, ok := r.body["page"].(map[string]any)["nextCursor"].(string)
	require.True(t, ok)

	r = e.do(t, http.MethodGet, "/api/v1/clinics?limit=2&cursor="+next, alice.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	assert.Len(t, r.body["items"], 1)
	assert.NotContains(t, r.body["page"], "nextCursor")

	assert.Equal(t, http.StatusBadRequest, e.do(t, http.MethodGet, "/api/v1/clinics?cursor=bad", alice.token, nil).status)
	assert.Equal(t, http.StatusBadRequest, e.do(t, http.MethodGet, "/api/v1/clinics?limit=0", alice.token, nil).status)
}
