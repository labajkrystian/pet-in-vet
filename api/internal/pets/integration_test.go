package pets_test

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

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.NewMigratedPool(t)
	tokens := auth.NewTokens(secret)
	h := pets.NewHandler(pets.NewService(pets.NewPgStore(pool)), tokens)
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

// addMember inserts a membership directly: invites belong to a later task.
func (e *env) addMember(t *testing.T, petID uuid.UUID, u user, role string, by user) {
	t.Helper()
	require.NoError(t, repository.New(e.pool).InsertPetMember(context.Background(), repository.InsertPetMemberParams{
		PetID: petID, UserID: u.id, Role: role, ActorID: by.id,
	}))
}

type reply struct {
	status int
	header http.Header
	body   map[string]any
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
	out := reply{status: resp.StatusCode, header: resp.Header}
	_ = json.NewDecoder(resp.Body).Decode(&out.body)
	return out
}

func (e *env) createPet(t *testing.T, u user, name string) uuid.UUID {
	t.Helper()
	r := e.do(t, http.MethodPost, "/api/v1/pets", u.token, map[string]any{"name": name, "species": "dog"})
	require.Equal(t, http.StatusCreated, r.status, r.body)
	return uuid.MustParse(r.body["id"].(string))
}

func TestCreatorBecomesOwner(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)

	r := e.do(t, http.MethodPost, "/api/v1/pets", alice.token, map[string]any{
		"name": " Rex ", "species": "dog", "breed": "Beagle", "birthOn": "2020-03-04", "sex": "male",
	})
	require.Equal(t, http.StatusCreated, r.status, r.body)
	assert.Equal(t, "owner", r.body["role"])
	assert.Equal(t, "Rex", r.body["name"])
	assert.Equal(t, "2020-03-04", r.body["birthOn"])
	assert.Equal(t, alice.id.String(), r.body["createdBy"])
	assert.Equal(t, alice.id.String(), r.body["updatedBy"])

	var role string
	require.NoError(t, e.pool.QueryRow(context.Background(),
		"SELECT role FROM pet_members WHERE pet_id = $1 AND user_id = $2", r.body["id"], alice.id).Scan(&role))
	assert.Equal(t, "owner", role)

	g := e.do(t, http.MethodGet, "/api/v1/pets/"+r.body["id"].(string), alice.token, nil)
	assert.Equal(t, http.StatusOK, g.status)
	assert.Equal(t, "owner", g.body["role"])
}

func TestCreateValidation(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	for name, body := range map[string]map[string]any{
		"no name":      {"species": "dog"},
		"no species":   {"name": "Rex"},
		"bad sex":      {"name": "Rex", "species": "dog", "sex": "x"},
		"bad date":     {"name": "Rex", "species": "dog", "birthOn": "yesterday"},
		"future birth": {"name": "Rex", "species": "dog", "birthOn": "2999-01-01"},
	} {
		r := e.do(t, http.MethodPost, "/api/v1/pets", alice.token, body)
		assert.Equal(t, http.StatusUnprocessableEntity, r.status, name)
	}
}

func TestRequiresAccessToken(t *testing.T) {
	e := newEnv(t)
	for _, tok := range []string{"", "garbage"} {
		r := e.do(t, http.MethodGet, "/api/v1/pets", tok, nil)
		assert.Equal(t, http.StatusUnauthorized, r.status)
	}
}

// Table-driven permission tests for every pet-scoped route and role (ADR-009).
func TestRolePermissions(t *testing.T) {
	e := newEnv(t)
	owner, editor, viewer, stranger := e.newUser(t), e.newUser(t), e.newUser(t), e.newUser(t)

	tests := []struct {
		name   string
		method string
		body   any
		who    string
		want   int
	}{
		{"GET", http.MethodGet, nil, "owner", 200}, {"GET", http.MethodGet, nil, "editor", 200},
		{"GET", http.MethodGet, nil, "viewer", 200}, {"GET", http.MethodGet, nil, "stranger", 404},
		{"PATCH", http.MethodPatch, map[string]any{"breed": "Lab"}, "owner", 200},
		{"PATCH", http.MethodPatch, map[string]any{"breed": "Lab"}, "editor", 200},
		{"PATCH", http.MethodPatch, map[string]any{"breed": "Lab"}, "viewer", 403},
		{"PATCH", http.MethodPatch, map[string]any{"breed": "Lab"}, "stranger", 404},
		{"DELETE", http.MethodDelete, nil, "viewer", 403}, {"DELETE", http.MethodDelete, nil, "editor", 403},
		{"DELETE", http.MethodDelete, nil, "stranger", 404}, {"DELETE", http.MethodDelete, nil, "owner", 204},
	}
	users := map[string]user{"owner": owner, "editor": editor, "viewer": viewer, "stranger": stranger}
	for _, tt := range tests {
		t.Run(tt.name+" as "+tt.who, func(t *testing.T) {
			petID := e.createPet(t, owner, "Rex")
			e.addMember(t, petID, editor, "editor", owner)
			e.addMember(t, petID, viewer, "viewer", owner)

			r := e.do(t, tt.method, "/api/v1/pets/"+petID.String(), users[tt.who].token, tt.body)
			assert.Equal(t, tt.want, r.status)
			if tt.want >= 400 {
				assert.Equal(t, "application/problem+json", r.header.Get("Content-Type"))
			}

			var archived bool
			require.NoError(t, e.pool.QueryRow(context.Background(),
				"SELECT archived_at IS NOT NULL FROM pets WHERE id = $1", petID).Scan(&archived))
			assert.Equal(t, tt.method == http.MethodDelete && tt.want == 204, archived)
		})
	}
}

func TestNonMemberCannotTellFromMissing(t *testing.T) {
	e := newEnv(t)
	alice, bob := e.newUser(t), e.newUser(t)
	petID := e.createPet(t, alice, "Rex")

	existing := e.do(t, http.MethodGet, "/api/v1/pets/"+petID.String(), bob.token, nil)
	missing := e.do(t, http.MethodGet, "/api/v1/pets/"+uuid.NewString(), bob.token, nil)
	malformed := e.do(t, http.MethodGet, "/api/v1/pets/nope", bob.token, nil)
	for _, r := range []reply{existing, missing, malformed} {
		assert.Equal(t, http.StatusNotFound, r.status)
	}
	assert.Equal(t, existing.body, missing.body)
}

func TestViewerWriteDoesNotChangeData(t *testing.T) {
	e := newEnv(t)
	owner, viewer := e.newUser(t), e.newUser(t)
	petID := e.createPet(t, owner, "Rex")
	e.addMember(t, petID, viewer, "viewer", owner)

	r := e.do(t, http.MethodPatch, "/api/v1/pets/"+petID.String(), viewer.token, map[string]any{"name": "Hacked"})
	require.Equal(t, http.StatusForbidden, r.status)
	g := e.do(t, http.MethodGet, "/api/v1/pets/"+petID.String(), viewer.token, nil)
	assert.Equal(t, "Rex", g.body["name"])
	assert.Equal(t, "viewer", g.body["role"])
}

func TestUpdateKeepsOmittedFieldsAndTracksEditor(t *testing.T) {
	e := newEnv(t)
	owner, editor := e.newUser(t), e.newUser(t)
	r := e.do(t, http.MethodPost, "/api/v1/pets", owner.token, map[string]any{
		"name": "Rex", "species": "dog", "breed": "Beagle", "birthOn": "2020-03-04",
	})
	petID := uuid.MustParse(r.body["id"].(string))
	e.addMember(t, petID, editor, "editor", owner)

	u := e.do(t, http.MethodPatch, "/api/v1/pets/"+petID.String(), editor.token, map[string]any{"name": "Max", "breed": ""})
	require.Equal(t, http.StatusOK, u.status, u.body)
	assert.Equal(t, "Max", u.body["name"])
	assert.Equal(t, "", u.body["breed"])
	assert.Equal(t, "dog", u.body["species"])
	assert.Equal(t, "2020-03-04", u.body["birthOn"], "omitted birthOn stays")
	assert.Equal(t, editor.id.String(), u.body["updatedBy"])
	assert.Equal(t, owner.id.String(), u.body["createdBy"])

	c := e.do(t, http.MethodPatch, "/api/v1/pets/"+petID.String(), editor.token, map[string]any{"birthOn": nil})
	require.Equal(t, http.StatusOK, c.status)
	assert.NotContains(t, c.body, "birthOn")

	bad := e.do(t, http.MethodPatch, "/api/v1/pets/"+petID.String(), editor.token, map[string]any{"name": ""})
	assert.Equal(t, http.StatusUnprocessableEntity, bad.status)
}

func TestArchiveKeepsPetAndHidesItFromList(t *testing.T) {
	e := newEnv(t)
	owner := e.newUser(t)
	petID := e.createPet(t, owner, "Rex")

	require.Equal(t, http.StatusNoContent, e.do(t, http.MethodDelete, "/api/v1/pets/"+petID.String(), owner.token, nil).status)
	assert.Equal(t, http.StatusNoContent, e.do(t, http.MethodDelete, "/api/v1/pets/"+petID.String(), owner.token, nil).status, "archiving twice is fine")

	g := e.do(t, http.MethodGet, "/api/v1/pets/"+petID.String(), owner.token, nil)
	require.Equal(t, http.StatusOK, g.status)
	assert.NotEmpty(t, g.body["archivedAt"])

	assert.Empty(t, e.do(t, http.MethodGet, "/api/v1/pets", owner.token, nil).body["items"])
	all := e.do(t, http.MethodGet, "/api/v1/pets?includeArchived=true", owner.token, nil)
	assert.Len(t, all.body["items"], 1)
}

func TestListShowsOnlyMemberPetsWithPagination(t *testing.T) {
	e := newEnv(t)
	alice, bob := e.newUser(t), e.newUser(t)
	var mine []string
	for _, n := range []string{"A", "B", "C"} {
		mine = append(mine, e.createPet(t, alice, n).String())
	}
	e.createPet(t, bob, "Secret")
	shared := e.createPet(t, bob, "Shared")
	e.addMember(t, shared, alice, "viewer", bob)

	var seen []string
	path := "/api/v1/pets?limit=2"
	for pages := 0; pages < 5; pages++ {
		r := e.do(t, http.MethodGet, path, alice.token, nil)
		require.Equal(t, http.StatusOK, r.status, r.body)
		for _, it := range r.body["items"].([]any) {
			seen = append(seen, it.(map[string]any)["id"].(string))
		}
		page := r.body["page"].(map[string]any)
		next, ok := page["nextCursor"].(string)
		if !ok {
			break
		}
		path = "/api/v1/pets?limit=2&cursor=" + next
	}
	assert.Len(t, seen, 4)
	assert.ElementsMatch(t, append(mine, shared.String()), seen)

	assert.Equal(t, http.StatusBadRequest, e.do(t, http.MethodGet, "/api/v1/pets?limit=0", alice.token, nil).status)
	assert.Equal(t, http.StatusBadRequest, e.do(t, http.MethodGet, "/api/v1/pets?cursor=junk", alice.token, nil).status)
}
