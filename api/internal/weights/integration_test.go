package weights_test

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
	"github.com/labajkrystian/pet-in-vet/api/internal/pets"
	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
	"github.com/labajkrystian/pet-in-vet/api/internal/weights"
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
	petsSvc := pets.NewService(pets.NewPgStore(pool))
	h := weights.NewHandler(weights.NewService(weights.NewPgStore(pool)), petsSvc, tokens)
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

// pet creates a pet owned by owner; other (if given) joins with role.
func (e *env) pet(t *testing.T, owner user, role string, other user) string {
	t.Helper()
	ctx := context.Background()
	var id string
	require.NoError(t, e.pool.QueryRow(ctx,
		`INSERT INTO pets (name, species, created_by, updated_by) VALUES ('Rex', 'dog', $1, $1) RETURNING id::text`, owner.id).Scan(&id))
	_, err := e.pool.Exec(ctx, `INSERT INTO pet_members (pet_id, user_id, role, created_by, updated_by) VALUES ($1, $2, 'owner', $2, $2)`, id, owner.id)
	require.NoError(t, err)
	if role != "" {
		_, err = e.pool.Exec(ctx, `INSERT INTO pet_members (pet_id, user_id, role, created_by, updated_by) VALUES ($1, $2, $3, $4, $4)`, id, other.id, role, owner.id)
		require.NoError(t, err)
	}
	return id
}

func (e *env) visit(t *testing.T, u user, petID string) string {
	t.Helper()
	var id string
	require.NoError(t, e.pool.QueryRow(context.Background(),
		`INSERT INTO visits (pet_id, visited_on, type, created_by, updated_by) VALUES ($1, '2025-01-01', 'check-up', $2, $2) RETURNING id::text`,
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
	out := reply{status: resp.StatusCode}
	_ = json.NewDecoder(resp.Body).Decode(&out.body)
	return out
}

func TestWeightCRUDStoresIntegerGrams(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, "", user{})
	base := "/api/v1/pets/" + petID + "/weights"

	r := e.do(t, http.MethodPost, base, alice.token, map[string]any{"measuredOn": "2025-03-10", "weightGrams": 4250})
	require.Equal(t, http.StatusCreated, r.status, r.body)
	assert.Equal(t, "2025-03-10", r.body["measuredOn"])
	assert.EqualValues(t, 4250, r.body["weightGrams"])
	assert.Equal(t, alice.id.String(), r.body["createdBy"])
	id := r.body["id"].(string)

	// the column is an integer holding grams
	var typ string
	var grams int
	require.NoError(t, e.pool.QueryRow(context.Background(),
		`SELECT pg_typeof(weight_grams)::text, weight_grams FROM weight_entries WHERE id = $1`, id).Scan(&typ, &grams))
	assert.Equal(t, "integer", typ)
	assert.Equal(t, 4250, grams)

	r = e.do(t, http.MethodGet, base+"/"+id, alice.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	assert.EqualValues(t, 4250, r.body["weightGrams"])

	r = e.do(t, http.MethodPatch, base+"/"+id, alice.token, map[string]any{"weightGrams": 4300})
	require.Equal(t, http.StatusOK, r.status, r.body)
	assert.EqualValues(t, 4300, r.body["weightGrams"])
	assert.Equal(t, "2025-03-10", r.body["measuredOn"])

	r = e.do(t, http.MethodDelete, base+"/"+id, alice.token, nil)
	assert.Equal(t, http.StatusNoContent, r.status)
	r = e.do(t, http.MethodGet, base+"/"+id, alice.token, nil)
	assert.Equal(t, http.StatusNotFound, r.status)
	r = e.do(t, http.MethodDelete, base+"/"+id, alice.token, nil)
	assert.Equal(t, http.StatusNotFound, r.status)
}

func TestWeightValidation(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, "", user{})
	otherPet := e.pet(t, alice, "", user{})
	foreignVisit := e.visit(t, alice, otherPet)
	base := "/api/v1/pets/" + petID + "/weights"

	for name, body := range map[string]map[string]any{
		"zero":           {"measuredOn": "2025-03-10", "weightGrams": 0},
		"negative":       {"measuredOn": "2025-03-10", "weightGrams": -5},
		"too heavy":      {"measuredOn": "2025-03-10", "weightGrams": 500001},
		"fraction":       {"measuredOn": "2025-03-10", "weightGrams": 4200.5},
		"missing weight": {"measuredOn": "2025-03-10"},
		"missing date":   {"weightGrams": 4000},
		"bad date":       {"measuredOn": "10/03/2025", "weightGrams": 4000},
		"visit of other": {"measuredOn": "2025-03-10", "weightGrams": 4000, "visitId": foreignVisit},
		"unknown visit":  {"measuredOn": "2025-03-10", "weightGrams": 4000, "visitId": uuid.NewString()},
	} {
		r := e.do(t, http.MethodPost, base, alice.token, body)
		assert.Equal(t, http.StatusUnprocessableEntity, r.status, name)
	}

	r := e.do(t, http.MethodPost, base, alice.token, "not an object")
	assert.Equal(t, http.StatusBadRequest, r.status)
}

func TestWeightLinkedToVisit(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, "", user{})
	visitID := e.visit(t, alice, petID)
	base := "/api/v1/pets/" + petID + "/weights"

	r := e.do(t, http.MethodPost, base, alice.token, map[string]any{"measuredOn": "2025-01-01", "weightGrams": 9000, "visitId": visitID})
	require.Equal(t, http.StatusCreated, r.status, r.body)
	assert.Equal(t, visitID, r.body["visitId"])
	id := r.body["id"].(string)

	// deleting the visit keeps the measurement
	_, err := e.pool.Exec(context.Background(), `DELETE FROM visits WHERE id = $1`, visitID)
	require.NoError(t, err)
	r = e.do(t, http.MethodGet, base+"/"+id, alice.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	assert.Nil(t, r.body["visitId"])

	// null unlinks
	v2 := e.visit(t, alice, petID)
	r = e.do(t, http.MethodPatch, base+"/"+id, alice.token, map[string]any{"visitId": v2})
	require.Equal(t, http.StatusOK, r.status, r.body)
	assert.Equal(t, v2, r.body["visitId"])
	r = e.do(t, http.MethodPatch, base+"/"+id, alice.token, map[string]any{"visitId": nil})
	require.Equal(t, http.StatusOK, r.status, r.body)
	assert.Nil(t, r.body["visitId"])
}

func TestWeightListOrderAndPaging(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, "", user{})
	other := e.pet(t, alice, "", user{})
	base := "/api/v1/pets/" + petID + "/weights"
	for _, d := range []string{"2025-01-01", "2025-03-01", "2025-02-01"} {
		r := e.do(t, http.MethodPost, base, alice.token, map[string]any{"measuredOn": d, "weightGrams": 5000})
		require.Equal(t, http.StatusCreated, r.status)
	}
	e.do(t, http.MethodPost, "/api/v1/pets/"+other+"/weights", alice.token, map[string]any{"measuredOn": "2025-04-01", "weightGrams": 1})

	r := e.do(t, http.MethodGet, base+"?limit=2", alice.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	items := r.body["items"].([]any)
	require.Len(t, items, 2)
	assert.Equal(t, "2025-03-01", items[0].(map[string]any)["measuredOn"])
	assert.Equal(t, "2025-02-01", items[1].(map[string]any)["measuredOn"])
	cursor := r.body["page"].(map[string]any)["nextCursor"].(string)

	r = e.do(t, http.MethodGet, base+"?limit=2&cursor="+cursor, alice.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	items = r.body["items"].([]any)
	require.Len(t, items, 1)
	assert.Equal(t, "2025-01-01", items[0].(map[string]any)["measuredOn"])
	assert.Nil(t, r.body["page"].(map[string]any)["nextCursor"])

	assert.Equal(t, http.StatusBadRequest, e.do(t, http.MethodGet, base+"?limit=0", alice.token, nil).status)
	assert.Equal(t, http.StatusBadRequest, e.do(t, http.MethodGet, base+"?cursor=zzz", alice.token, nil).status)
}

func TestWeightPermissions(t *testing.T) {
	e := newEnv(t)
	owner := e.newUser(t)
	member := e.newUser(t)
	stranger := e.newUser(t)

	for _, tc := range []struct {
		role                string
		who                 user
		wantRead, wantWrite int
	}{
		{"owner", owner, http.StatusOK, http.StatusCreated},
		{"editor", member, http.StatusOK, http.StatusCreated},
		{"viewer", member, http.StatusOK, http.StatusForbidden},
		{"stranger", stranger, http.StatusNotFound, http.StatusNotFound},
	} {
		t.Run(tc.role, func(t *testing.T) {
			role := tc.role
			if role == "stranger" || role == "owner" {
				role = ""
			}
			petID := e.pet(t, owner, role, member)
			base := "/api/v1/pets/" + petID + "/weights"
			seed := e.do(t, http.MethodPost, base, owner.token, map[string]any{"measuredOn": "2025-01-01", "weightGrams": 3000})
			require.Equal(t, http.StatusCreated, seed.status)
			id := seed.body["id"].(string)

			assert.Equal(t, tc.wantRead, e.do(t, http.MethodGet, base, tc.who.token, nil).status)
			assert.Equal(t, tc.wantRead, e.do(t, http.MethodGet, base+"/"+id, tc.who.token, nil).status)
			assert.Equal(t, tc.wantWrite, e.do(t, http.MethodPost, base, tc.who.token, map[string]any{"measuredOn": "2025-02-01", "weightGrams": 3100}).status)
			wantMod := http.StatusOK
			wantDel := http.StatusNoContent
			if tc.wantWrite != http.StatusCreated {
				wantMod, wantDel = tc.wantWrite, tc.wantWrite
			}
			assert.Equal(t, wantMod, e.do(t, http.MethodPatch, base+"/"+id, tc.who.token, map[string]any{"weightGrams": 3200}).status)
			assert.Equal(t, wantDel, e.do(t, http.MethodDelete, base+"/"+id, tc.who.token, nil).status)
		})
	}

	petID := e.pet(t, owner, "", user{})
	assert.Equal(t, http.StatusUnauthorized, e.do(t, http.MethodGet, "/api/v1/pets/"+petID+"/weights", "", nil).status)
}

func TestWeightFromAnotherPetIs404(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petA := e.pet(t, alice, "", user{})
	petB := e.pet(t, alice, "", user{})
	r := e.do(t, http.MethodPost, "/api/v1/pets/"+petA+"/weights", alice.token, map[string]any{"measuredOn": "2025-01-01", "weightGrams": 3000})
	require.Equal(t, http.StatusCreated, r.status)
	id := r.body["id"].(string)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodGet, "/api/v1/pets/"+petB+"/weights/"+id, alice.token, nil).status)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodGet, "/api/v1/pets/"+petA+"/weights/not-a-uuid", alice.token, nil).status)
}
