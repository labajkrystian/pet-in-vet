package visits_test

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
	"github.com/labajkrystian/pet-in-vet/api/internal/clinics"
	"github.com/labajkrystian/pet-in-vet/api/internal/dbtest"
	"github.com/labajkrystian/pet-in-vet/api/internal/httpserver"
	"github.com/labajkrystian/pet-in-vet/api/internal/pets"
	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
	"github.com/labajkrystian/pet-in-vet/api/internal/visits"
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
	vh := visits.NewHandler(visits.NewService(visits.NewPgStore(pool)), petsSvc, tokens)
	ch := clinics.NewHandler(clinics.NewService(clinics.NewPgStore(pool)), tokens)
	srv := httptest.NewServer(httpserver.NewRouter(slog.New(slog.DiscardHandler), httpserver.WithRoutes(vh.Routes), httpserver.WithRoutes(ch.Routes)))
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

// pet creates a pet owned by owner and adds the given members (user -> role).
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

func (e *env) visit(t *testing.T, u user, petID string, body map[string]any) string {
	t.Helper()
	r := e.do(t, http.MethodPost, "/api/v1/pets/"+petID+"/visits", u.token, body)
	require.Equal(t, http.StatusCreated, r.status, r.body)
	return r.body["id"].(string)
}

func TestVisitCRUD(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, nil)
	base := "/api/v1/pets/" + petID + "/visits"

	r := e.do(t, http.MethodPost, base, alice.token, map[string]any{
		"visitedOn": "2025-03-10", "type": "check-up", "reason": " Annual ", "diagnosis": "Healthy", "notes": "n",
		"costMinor": 12050, "costCurrency": "eur", "followUpOn": "2025-04-10",
	})
	require.Equal(t, http.StatusCreated, r.status, r.body)
	assert.Equal(t, "2025-03-10", r.body["visitedOn"])
	assert.Equal(t, "Annual", r.body["reason"])
	assert.EqualValues(t, 12050, r.body["costMinor"])
	assert.Equal(t, "EUR", r.body["costCurrency"])
	assert.Equal(t, "2025-04-10", r.body["followUpOn"])
	assert.Equal(t, alice.id.String(), r.body["createdBy"])
	id := r.body["id"].(string)

	r = e.do(t, http.MethodGet, base+"/"+id, alice.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	assert.Equal(t, "Healthy", r.body["diagnosis"])

	r = e.do(t, http.MethodPatch, base+"/"+id, alice.token, map[string]any{"diagnosis": "Mild", "followUpOn": nil, "costMinor": nil, "costCurrency": nil})
	require.Equal(t, http.StatusOK, r.status, r.body)
	assert.Equal(t, "Mild", r.body["diagnosis"])
	assert.Equal(t, "Annual", r.body["reason"], "omitted fields stay")
	assert.NotContains(t, r.body, "followUpOn")
	assert.NotContains(t, r.body, "costMinor")

	r = e.do(t, http.MethodGet, base, alice.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	assert.Len(t, r.body["items"], 1)

	assert.Equal(t, http.StatusNoContent, e.do(t, http.MethodDelete, base+"/"+id, alice.token, nil).status)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodGet, base+"/"+id, alice.token, nil).status)
}

func TestVisitValidationReturnsProblemDetails(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, nil)
	base := "/api/v1/pets/" + petID + "/visits"
	ok := func() map[string]any { return map[string]any{"visitedOn": "2025-03-10", "type": "illness"} }
	with := func(k string, v any) map[string]any { m := ok(); m[k] = v; return m }

	for name, tc := range map[string]struct {
		body  map[string]any
		field string
	}{
		"missing date":       {map[string]any{"type": "illness"}, "visitedOn"},
		"bad date":           {with("visitedOn", "10/03/2025"), "visitedOn"},
		"missing type":       {map[string]any{"visitedOn": "2025-03-10"}, "type"},
		"unknown type":       {with("type", "spa"), "type"},
		"long reason":        {with("reason", string(bytes.Repeat([]byte("x"), 501))), "reason"},
		"cost without code":  {with("costMinor", 100), "costCurrency"},
		"code without cost":  {with("costCurrency", "EUR"), "costMinor"},
		"negative cost":      {with("costMinor", -1), "costCurrency"},
		"bad currency":       {map[string]any{"visitedOn": "2025-03-10", "type": "illness", "costMinor": 5, "costCurrency": "EURO"}, "costCurrency"},
		"follow-up in past":  {with("followUpOn", "2025-03-01"), "followUpOn"},
		"foreign clinic":     {with("clinicId", uuid.NewString()), "clinicId"},
		"foreign vet":        {with("vetId", uuid.NewString()), "vetId"},
		"bad follow-up date": {with("followUpOn", "soon"), "followUpOn"},
	} {
		t.Run(name, func(t *testing.T) {
			r := e.do(t, http.MethodPost, base, alice.token, tc.body)
			require.Equal(t, http.StatusUnprocessableEntity, r.status, r.body)
			assert.Contains(t, r.ctype, "application/problem+json")
			errs, _ := r.body["errors"].([]any)
			require.NotEmpty(t, errs)
			fields := []string{}
			for _, x := range errs {
				fields = append(fields, x.(map[string]any)["field"].(string))
			}
			assert.Contains(t, fields, tc.field)
		})
	}

	// A float cost is not an integer: the body is rejected as a problem document too.
	r := e.do(t, http.MethodPost, base, alice.token, with("costMinor", 1.5))
	assert.Equal(t, http.StatusBadRequest, r.status)
	assert.Contains(t, r.ctype, "application/problem+json")

	// Updates are validated against the stored visit.
	id := e.visit(t, alice, petID, map[string]any{"visitedOn": "2025-03-10", "type": "illness", "followUpOn": "2025-03-20"})
	r = e.do(t, http.MethodPatch, base+"/"+id, alice.token, map[string]any{"visitedOn": "2025-04-01"})
	assert.Equal(t, http.StatusUnprocessableEntity, r.status)
	r = e.do(t, http.MethodPatch, base+"/"+id, alice.token, map[string]any{"type": ""})
	assert.Equal(t, http.StatusUnprocessableEntity, r.status)
}

func TestClinicAndVetMustBeCallersOwn(t *testing.T) {
	e := newEnv(t)
	alice, bob := e.newUser(t), e.newUser(t)
	petID := e.pet(t, alice, map[user]string{bob: "editor"})
	base := "/api/v1/pets/" + petID + "/visits"

	mk := func(u user, path string, body map[string]any) string {
		r := e.do(t, http.MethodPost, path, u.token, body)
		require.Equal(t, http.StatusCreated, r.status, r.body)
		return r.body["id"].(string)
	}
	aClinic := mk(alice, "/api/v1/clinics", map[string]any{"name": "A"})
	aVet := mk(alice, "/api/v1/clinics/"+aClinic+"/vets", map[string]any{"name": "Dr A"})
	otherClinic := mk(alice, "/api/v1/clinics", map[string]any{"name": "A2"})
	bClinic := mk(bob, "/api/v1/clinics", map[string]any{"name": "B"})

	id := e.visit(t, alice, petID, map[string]any{"visitedOn": "2025-03-10", "type": "dental", "clinicId": aClinic, "vetId": aVet})

	// Bob may not reference Alice's clinic or vet (BR-14) ...
	r := e.do(t, http.MethodPost, base, bob.token, map[string]any{"visitedOn": "2025-03-10", "type": "dental", "clinicId": aClinic})
	assert.Equal(t, http.StatusUnprocessableEntity, r.status)
	// ... a vet must belong to the chosen clinic ...
	r = e.do(t, http.MethodPost, base, alice.token, map[string]any{"visitedOn": "2025-03-10", "type": "dental", "clinicId": otherClinic, "vetId": aVet})
	assert.Equal(t, http.StatusUnprocessableEntity, r.status)
	// ... a PATCH of clinicId alone must not leave the existing vet at another clinic ...
	r = e.do(t, http.MethodPatch, base+"/"+id, alice.token, map[string]any{"clinicId": otherClinic})
	assert.Equal(t, http.StatusUnprocessableEntity, r.status)
	assert.Contains(t, fmt.Sprint(r.body), "vetId")
	// ... but he can edit other fields of Alice's visit, and use his own clinic.
	r = e.do(t, http.MethodPatch, base+"/"+id, bob.token, map[string]any{"notes": "bob was here"})
	require.Equal(t, http.StatusOK, r.status, r.body)
	assert.Equal(t, bob.id.String(), r.body["updatedBy"])
	assert.Equal(t, aClinic, r.body["clinicId"])
	r = e.do(t, http.MethodPatch, base+"/"+id, bob.token, map[string]any{"clinicId": bClinic, "vetId": nil})
	require.Equal(t, http.StatusOK, r.status, r.body)
	assert.Equal(t, bClinic, r.body["clinicId"])

	// Deleting the clinic keeps the visit.
	require.Equal(t, http.StatusNoContent, e.do(t, http.MethodDelete, "/api/v1/clinics/"+bClinic, bob.token, nil).status)
	r = e.do(t, http.MethodGet, base+"/"+id, alice.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	assert.NotContains(t, r.body, "clinicId")
}

// Members list per role; strangers get 404 on every route (BR-09, ADR-009).
func TestPermissionsPerRole(t *testing.T) {
	e := newEnv(t)
	owner, editor, viewer, stranger := e.newUser(t), e.newUser(t), e.newUser(t), e.newUser(t)
	petID := e.pet(t, owner, map[user]string{editor: "editor", viewer: "viewer"})
	base := "/api/v1/pets/" + petID + "/visits"
	vid := e.visit(t, owner, petID, map[string]any{"visitedOn": "2025-03-10", "type": "injury"})
	tr := e.do(t, http.MethodPost, base+"/"+vid+"/treatments", owner.token, map[string]any{"medication": "Meloxicam"})
	require.Equal(t, http.StatusCreated, tr.status, tr.body)
	tid := tr.body["id"].(string)
	vbody := map[string]any{"visitedOn": "2025-03-11", "type": "check-up"}
	tbody := map[string]any{"medication": "X"}

	type call struct {
		method, path string
		body         any
	}
	reads := []call{
		{http.MethodGet, base, nil},
		{http.MethodGet, base + "/" + vid, nil},
		{http.MethodGet, base + "/" + vid + "/treatments", nil},
		{http.MethodGet, base + "/" + vid + "/treatments/" + tid, nil},
	}
	writes := []call{
		{http.MethodPost, base, vbody},
		{http.MethodPatch, base + "/" + vid, map[string]any{"notes": "x"}},
		{http.MethodPost, base + "/" + vid + "/treatments", tbody},
		{http.MethodPatch, base + "/" + vid + "/treatments/" + tid, map[string]any{"dosage": "1"}},
	}
	deletes := []call{
		{http.MethodDelete, base + "/" + vid + "/treatments/" + tid, nil},
		{http.MethodDelete, base + "/" + vid, nil},
	}

	for _, who := range []struct {
		name         string
		u            user
		read, write  int
		writeSuccess int
	}{
		{"owner", owner, 200, 0, 0},
		{"editor", editor, 200, 0, 0},
		{"viewer", viewer, 200, http.StatusForbidden, 0},
		{"stranger", stranger, http.StatusNotFound, http.StatusNotFound, 0},
	} {
		t.Run(who.name+" reads", func(t *testing.T) {
			for _, c := range reads {
				r := e.do(t, c.method, c.path, who.u.token, c.body)
				assert.Equal(t, who.read, r.status, "%s %s", c.method, c.path)
			}
		})
		if who.write != 0 {
			t.Run(who.name+" cannot write", func(t *testing.T) {
				for _, c := range append(append([]call{}, writes...), deletes...) {
					r := e.do(t, c.method, c.path, who.u.token, c.body)
					assert.Equal(t, who.write, r.status, "%s %s", c.method, c.path)
				}
			})
		}
	}

	t.Run("stranger lists nothing of the pet", func(t *testing.T) {
		r := e.do(t, http.MethodGet, base, stranger.token, nil)
		assert.NotContains(t, r.body, "items")
	})

	t.Run("editor writes and deletes", func(t *testing.T) {
		for _, c := range append(append([]call{}, writes...), deletes...) {
			r := e.do(t, c.method, c.path, editor.token, c.body)
			assert.Less(t, r.status, 300, "%s %s: %v", c.method, c.path, r.body)
		}
	})
	t.Run("unauthenticated", func(t *testing.T) {
		assert.Equal(t, http.StatusUnauthorized, e.do(t, http.MethodGet, base, "", nil).status)
	})
	t.Run("a visit of another pet is 404", func(t *testing.T) {
		other := e.pet(t, owner, nil)
		other2 := e.visit(t, owner, other, map[string]any{"visitedOn": "2025-03-10", "type": "injury"})
		r := e.do(t, http.MethodGet, base+"/"+other2, owner.token, nil)
		assert.Equal(t, http.StatusNotFound, r.status)
		assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodGet, base+"/not-a-uuid", owner.token, nil).status)
	})
}

func TestTreatments(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, nil)
	vid := e.visit(t, alice, petID, map[string]any{"visitedOn": "2025-03-10", "type": "illness"})
	base := "/api/v1/pets/" + petID + "/visits/" + vid + "/treatments"

	r := e.do(t, http.MethodPost, base, alice.token, map[string]any{
		"medication": "Amoxicillin", "dosage": "250 mg", "frequency": "2x daily", "startOn": "2025-03-10", "endOn": "2025-03-17", "instructions": "with food",
	})
	require.Equal(t, http.StatusCreated, r.status, r.body)
	assert.Equal(t, vid, r.body["visitId"])
	assert.Equal(t, "2025-03-17", r.body["endOn"])
	id := r.body["id"].(string)

	r = e.do(t, http.MethodPatch, base+"/"+id, alice.token, map[string]any{"endOn": nil, "dosage": "500 mg"})
	require.Equal(t, http.StatusOK, r.status, r.body)
	assert.NotContains(t, r.body, "endOn")
	assert.Equal(t, "500 mg", r.body["dosage"])
	assert.Equal(t, "Amoxicillin", r.body["medication"])

	for name, body := range map[string]map[string]any{
		"missing medication": {"dosage": "1"},
		"blank medication":   {"medication": "  "},
		"end before start":   {"medication": "X", "startOn": "2025-03-10", "endOn": "2025-03-01"},
		"bad date":           {"medication": "X", "startOn": "tomorrow"},
	} {
		t.Run(name, func(t *testing.T) {
			r := e.do(t, http.MethodPost, base, alice.token, body)
			assert.Equal(t, http.StatusUnprocessableEntity, r.status, r.body)
			assert.Contains(t, r.ctype, "application/problem+json")
		})
	}
	assert.Equal(t, http.StatusUnprocessableEntity, e.do(t, http.MethodPatch, base+"/"+id, alice.token, map[string]any{"endOn": "2025-01-01", "startOn": "2025-03-10"}).status)

	// Deleting the visit deletes its treatments.
	require.Equal(t, http.StatusNoContent, e.do(t, http.MethodDelete, "/api/v1/pets/"+petID+"/visits/"+vid, alice.token, nil).status)
	var n int
	require.NoError(t, e.pool.QueryRow(context.Background(), `SELECT count(*) FROM treatments`).Scan(&n))
	assert.Zero(t, n)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodGet, base, alice.token, nil).status)
}

func TestPagination(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, nil)
	base := "/api/v1/pets/" + petID + "/visits"
	for i := 1; i <= 5; i++ {
		e.visit(t, alice, petID, map[string]any{"visitedOn": fmt.Sprintf("2025-03-%02d", i), "type": "check-up"})
	}
	e.visit(t, alice, petID, map[string]any{"visitedOn": "2025-03-03", "type": "dental"}) // same date as another

	var dates []string
	path := base + "?limit=2"
	for pages := 0; pages < 10; pages++ {
		r := e.do(t, http.MethodGet, path, alice.token, nil)
		require.Equal(t, http.StatusOK, r.status, r.body)
		for _, it := range r.body["items"].([]any) {
			dates = append(dates, it.(map[string]any)["visitedOn"].(string))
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

	vid := e.visit(t, alice, petID, map[string]any{"visitedOn": "2025-03-06", "type": "check-up"})
	tbase := base + "/" + vid + "/treatments"
	for i := 0; i < 3; i++ {
		r := e.do(t, http.MethodPost, tbase, alice.token, map[string]any{"medication": fmt.Sprintf("m%d", i)})
		require.Equal(t, http.StatusCreated, r.status)
	}
	var meds []string
	path = tbase + "?limit=2"
	for pages := 0; pages < 10; pages++ {
		r := e.do(t, http.MethodGet, path, alice.token, nil)
		require.Equal(t, http.StatusOK, r.status, r.body)
		for _, it := range r.body["items"].([]any) {
			meds = append(meds, it.(map[string]any)["medication"].(string))
		}
		next, ok := r.body["page"].(map[string]any)["nextCursor"].(string)
		if !ok {
			break
		}
		path = tbase + "?limit=2&cursor=" + next
	}
	assert.Equal(t, []string{"m0", "m1", "m2"}, meds)
}
