package vaccinations_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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
	"github.com/labajkrystian/pet-in-vet/api/internal/pets"
	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
	"github.com/labajkrystian/pet-in-vet/api/internal/vaccinations"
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
	ctype  string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.NewMigratedPool(t)
	tokens := auth.NewTokens(secret)
	petsSvc := pets.NewService(pets.NewPgStore(pool))
	h := vaccinations.NewHandler(vaccinations.NewService(vaccinations.NewPgStore(pool)), petsSvc, tokens)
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

func (e *env) pet(t *testing.T, owner user, members map[user]string) string {
	t.Helper()
	ctx := context.Background()
	var id string
	require.NoError(t, e.pool.QueryRow(ctx,
		`INSERT INTO pets (name, species, created_by, updated_by) VALUES ('Rex', 'dog', $1, $1) RETURNING id::text`, owner.id).Scan(&id))
	add := func(u user, role string) {
		_, err := e.pool.Exec(ctx, `INSERT INTO pet_members (pet_id, user_id, role, created_by, updated_by) VALUES ($1, $2, $3, $4, $4)`, id, u.id, role, owner.id)
		require.NoError(t, err)
	}
	add(owner, "owner")
	for u, role := range members {
		add(u, role)
	}
	return id
}

func (e *env) visit(t *testing.T, u user, petID string) string {
	t.Helper()
	var id string
	require.NoError(t, e.pool.QueryRow(context.Background(),
		`INSERT INTO visits (pet_id, visited_on, type, created_by, updated_by) VALUES ($1, '2025-03-10', 'check-up', $2, $2) RETURNING id::text`,
		petID, u.id).Scan(&id))
	return id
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
	out := reply{status: resp.StatusCode, ctype: resp.Header.Get("Content-Type")}
	_ = json.NewDecoder(resp.Body).Decode(&out.body)
	return out
}

func (e *env) vacc(t *testing.T, u user, petID string, body map[string]any) string {
	t.Helper()
	r := e.do(t, http.MethodPost, "/api/v1/pets/"+petID+"/vaccinations", u.token, body)
	require.Equal(t, http.StatusCreated, r.status, r.body)
	return r.body["id"].(string)
}

func TestVaccinationCRUD(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, nil)
	base := "/api/v1/pets/" + petID + "/vaccinations"

	r := e.do(t, http.MethodPost, base, alice.token, map[string]any{
		"vaccine": " Rabies ", "givenOn": "2025-03-10", "batchNumber": "B-42", "nextDueOn": "2026-03-10",
	})
	require.Equal(t, http.StatusCreated, r.status, r.body)
	assert.Equal(t, "Rabies", r.body["vaccine"])
	assert.Equal(t, "2025-03-10", r.body["givenOn"])
	assert.Equal(t, "B-42", r.body["batchNumber"])
	assert.Equal(t, "2026-03-10", r.body["nextDueOn"])
	assert.Equal(t, alice.id.String(), r.body["createdBy"])
	assert.NotContains(t, r.body, "visitId")
	id := r.body["id"].(string)

	r = e.do(t, http.MethodGet, base+"/"+id, alice.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	assert.Equal(t, "Rabies", r.body["vaccine"])

	r = e.do(t, http.MethodPatch, base+"/"+id, alice.token, map[string]any{"batchNumber": "", "nextDueOn": nil, "vaccine": "Rabies booster"})
	require.Equal(t, http.StatusOK, r.status, r.body)
	assert.Equal(t, "Rabies booster", r.body["vaccine"])
	assert.Equal(t, "", r.body["batchNumber"])
	assert.NotContains(t, r.body, "nextDueOn")
	assert.Equal(t, "2025-03-10", r.body["givenOn"], "omitted fields stay")

	r = e.do(t, http.MethodGet, base, alice.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	assert.Len(t, r.body["items"], 1)

	assert.Equal(t, http.StatusNoContent, e.do(t, http.MethodDelete, base+"/"+id, alice.token, nil).status)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodGet, base+"/"+id, alice.token, nil).status)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodDelete, base+"/"+id, alice.token, nil).status)
}

func TestVaccinationValidation(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, nil)
	other := e.pet(t, alice, nil)
	base := "/api/v1/pets/" + petID + "/vaccinations"
	ok := func() map[string]any { return map[string]any{"vaccine": "Rabies", "givenOn": "2025-03-10"} }
	with := func(k string, v any) map[string]any { m := ok(); m[k] = v; return m }

	for name, tc := range map[string]struct {
		body  map[string]any
		field string
	}{
		"missing vaccine":    {map[string]any{"givenOn": "2025-03-10"}, "vaccine"},
		"blank vaccine":      {with("vaccine", "  "), "vaccine"},
		"long vaccine":       {with("vaccine", string(bytes.Repeat([]byte("x"), 201))), "vaccine"},
		"missing date":       {map[string]any{"vaccine": "Rabies"}, "givenOn"},
		"bad date":           {with("givenOn", "10/03/2025"), "givenOn"},
		"long batch":         {with("batchNumber", string(bytes.Repeat([]byte("x"), 101))), "batchNumber"},
		"due before given":   {with("nextDueOn", "2025-03-09"), "nextDueOn"},
		"bad due date":       {with("nextDueOn", "soon"), "nextDueOn"},
		"unknown visit":      {with("visitId", uuid.NewString()), "visitId"},
		"visit of other pet": {with("visitId", e.visit(t, alice, other)), "visitId"},
	} {
		t.Run(name, func(t *testing.T) {
			r := e.do(t, http.MethodPost, base, alice.token, tc.body)
			require.Equal(t, http.StatusUnprocessableEntity, r.status, r.body)
			assert.Contains(t, r.ctype, "application/problem+json")
			var fields []string
			for _, x := range r.body["errors"].([]any) {
				fields = append(fields, x.(map[string]any)["field"].(string))
			}
			assert.Contains(t, fields, tc.field)
		})
	}

	// Updates are validated against the stored vaccination.
	id := e.vacc(t, alice, petID, with("nextDueOn", "2025-04-10"))
	assert.Equal(t, http.StatusUnprocessableEntity, e.do(t, http.MethodPatch, base+"/"+id, alice.token, map[string]any{"givenOn": "2025-05-01"}).status)
	assert.Equal(t, http.StatusUnprocessableEntity, e.do(t, http.MethodPatch, base+"/"+id, alice.token, map[string]any{"vaccine": ""}).status)
}

func TestVaccinationVisitLink(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, nil)
	base := "/api/v1/pets/" + petID + "/vaccinations"
	visitID := e.visit(t, alice, petID)

	// Optional: works without a visit and with one.
	e.vacc(t, alice, petID, map[string]any{"vaccine": "Alone", "givenOn": "2025-03-01"})
	id := e.vacc(t, alice, petID, map[string]any{"vaccine": "Linked", "givenOn": "2025-03-10", "visitId": visitID})
	r := e.do(t, http.MethodGet, base+"/"+id, alice.token, nil)
	assert.Equal(t, visitID, r.body["visitId"])

	// The link can be cleared and set again.
	r = e.do(t, http.MethodPatch, base+"/"+id, alice.token, map[string]any{"visitId": nil})
	require.Equal(t, http.StatusOK, r.status, r.body)
	assert.NotContains(t, r.body, "visitId")
	r = e.do(t, http.MethodPatch, base+"/"+id, alice.token, map[string]any{"visitId": visitID})
	require.Equal(t, http.StatusOK, r.status, r.body)
	assert.Equal(t, visitID, r.body["visitId"])

	// Deleting the visit keeps the vaccination and clears the link (BR-81).
	_, err := e.pool.Exec(context.Background(), `DELETE FROM visits WHERE id = $1`, visitID)
	require.NoError(t, err)
	r = e.do(t, http.MethodGet, base+"/"+id, alice.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	assert.NotContains(t, r.body, "visitId")
}

// Members read per role; strangers get 404 on every route (BR-09, ADR-009).
func TestVaccinationPermissionsPerRole(t *testing.T) {
	e := newEnv(t)
	owner, editor, viewer, stranger := e.newUser(t), e.newUser(t), e.newUser(t), e.newUser(t)
	petID := e.pet(t, owner, map[user]string{editor: "editor", viewer: "viewer"})
	base := "/api/v1/pets/" + petID + "/vaccinations"
	vid := e.vacc(t, owner, petID, map[string]any{"vaccine": "Rabies", "givenOn": "2025-03-10"})

	type call struct {
		method, path string
		body         any
	}
	reads := []call{{http.MethodGet, base, nil}, {http.MethodGet, base + "/" + vid, nil}}
	writes := []call{
		{http.MethodPost, base, map[string]any{"vaccine": "X", "givenOn": "2025-03-11"}},
		{http.MethodPatch, base + "/" + vid, map[string]any{"batchNumber": "x"}},
		{http.MethodDelete, base + "/" + vid, nil},
	}

	for _, who := range []struct {
		name  string
		u     user
		read  int
		write int
	}{
		{"owner", owner, 200, 0},
		{"editor", editor, 200, 0},
		{"viewer", viewer, 200, http.StatusForbidden},
		{"stranger", stranger, http.StatusNotFound, http.StatusNotFound},
	} {
		t.Run(who.name+" reads", func(t *testing.T) {
			for _, c := range reads {
				assert.Equal(t, who.read, e.do(t, c.method, c.path, who.u.token, c.body).status, "%s %s", c.method, c.path)
			}
		})
		if who.write != 0 {
			t.Run(who.name+" cannot write", func(t *testing.T) {
				for _, c := range writes {
					assert.Equal(t, who.write, e.do(t, c.method, c.path, who.u.token, c.body).status, "%s %s", c.method, c.path)
				}
			})
		}
	}
	t.Run("editor writes", func(t *testing.T) {
		for _, c := range writes {
			r := e.do(t, c.method, c.path, editor.token, c.body)
			assert.Less(t, r.status, 300, "%s %s: %v", c.method, c.path, r.body)
		}
	})
	t.Run("unauthenticated", func(t *testing.T) {
		assert.Equal(t, http.StatusUnauthorized, e.do(t, http.MethodGet, base, "", nil).status)
	})
	t.Run("a vaccination of another pet is 404", func(t *testing.T) {
		other := e.pet(t, owner, nil)
		oid := e.vacc(t, owner, other, map[string]any{"vaccine": "Rabies", "givenOn": "2025-03-10"})
		assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodGet, base+"/"+oid, owner.token, nil).status)
		assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodGet, base+"/not-a-uuid", owner.token, nil).status)
	})
}

func TestVaccinationPagination(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, nil)
	base := "/api/v1/pets/" + petID + "/vaccinations"
	for i := 1; i <= 5; i++ {
		e.vacc(t, alice, petID, map[string]any{"vaccine": fmt.Sprintf("v%d", i), "givenOn": fmt.Sprintf("2025-03-%02d", i)})
	}
	e.vacc(t, alice, petID, map[string]any{"vaccine": "dup", "givenOn": "2025-03-03"})

	var dates []string
	path := base + "?limit=2"
	for pages := 0; pages < 10; pages++ {
		r := e.do(t, http.MethodGet, path, alice.token, nil)
		require.Equal(t, http.StatusOK, r.status, r.body)
		for _, it := range r.body["items"].([]any) {
			dates = append(dates, it.(map[string]any)["givenOn"].(string))
		}
		next, ok := r.body["page"].(map[string]any)["nextCursor"].(string)
		if !ok {
			break
		}
		path = base + "?limit=2&cursor=" + next
	}
	assert.Equal(t, []string{"2025-03-05", "2025-03-04", "2025-03-03", "2025-03-03", "2025-03-02", "2025-03-01"}, dates)

	assert.Equal(t, http.StatusBadRequest, e.do(t, http.MethodGet, base+"?limit=0", alice.token, nil).status)
	assert.Equal(t, http.StatusBadRequest, e.do(t, http.MethodGet, base+"?cursor=zzz", alice.token, nil).status)
}
