package timeline_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	"github.com/labajkrystian/pet-in-vet/api/internal/timeline"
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
	petsSvc := pets.NewService(pets.NewPgStore(pool))
	h := timeline.NewHandler(timeline.NewService(timeline.NewPgStore(pool)), petsSvc, tokens)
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

func (e *env) pet(t *testing.T, owner user, role string, member user) string {
	t.Helper()
	ctx := context.Background()
	var id string
	require.NoError(t, e.pool.QueryRow(ctx,
		`INSERT INTO pets (name, species, created_by, updated_by) VALUES ('Rex', 'dog', $1, $1) RETURNING id::text`, owner.id).Scan(&id))
	_, err := e.pool.Exec(ctx, `INSERT INTO pet_members (pet_id, user_id, role, created_by, updated_by) VALUES ($1, $2, 'owner', $2, $2)`, id, owner.id)
	require.NoError(t, err)
	if role != "" {
		_, err = e.pool.Exec(ctx, `INSERT INTO pet_members (pet_id, user_id, role, created_by, updated_by) VALUES ($1, $2, $3, $4, $4)`, id, member.id, role, owner.id)
		require.NoError(t, err)
	}
	return id
}

func (e *env) visit(t *testing.T, u user, petID, on, typ, reason, diagnosis string) string {
	t.Helper()
	var id string
	require.NoError(t, e.pool.QueryRow(context.Background(),
		`INSERT INTO visits (pet_id, visited_on, type, reason, diagnosis, created_by, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $6) RETURNING id::text`,
		petID, on, typ, reason, diagnosis, u.id).Scan(&id))
	return id
}

func (e *env) get(t *testing.T, token, petID string, q url.Values) (int, map[string]any, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, e.srv.URL+"/api/v1/pets/"+petID+"/timeline?"+q.Encode(), nil)
	require.NoError(t, err)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, body, resp.Header.Get("Content-Type")
}

func ids(body map[string]any) []string {
	var out []string
	for _, it := range body["items"].([]any) {
		out = append(out, it.(map[string]any)["id"].(string))
	}
	return out
}

func TestTimelineOrderFiltersAndPaging(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, "", user{})
	old := e.visit(t, alice, petID, "2024-01-10", "check-up", "Annual", "Healthy")
	mid := e.visit(t, alice, petID, "2024-06-01", "illness", "Vomiting", "Gastritis 100% sure")
	newA := e.visit(t, alice, petID, "2025-02-01", "dental", "", "")
	newB := e.visit(t, alice, petID, "2025-02-01", "injury", "Cut paw", "")
	other := e.pet(t, alice, "", user{})
	e.visit(t, alice, other, "2025-03-01", "check-up", "Other pet", "")

	// newest first; ties on the same date are ordered by id descending
	st, body, _ := e.get(t, alice.token, petID, nil)
	require.Equal(t, http.StatusOK, st)
	sameDay := []string{newA, newB}
	if newA < newB {
		sameDay = []string{newB, newA}
	}
	assert.Equal(t, append(sameDay, mid, old), ids(body))
	first := body["items"].([]any)[len(sameDay)+1].(map[string]any)
	assert.Equal(t, "visit", first["type"])
	assert.Equal(t, "2024-01-10", first["occurredOn"])
	assert.Equal(t, "Annual", first["title"])
	assert.Equal(t, "Healthy", first["summary"])
	assert.Equal(t, alice.id.String(), first["createdBy"])
	assert.Nil(t, body["page"].(map[string]any)["nextCursor"])

	// title falls back to the visit type
	assert.Equal(t, "dental", func() any {
		for _, it := range body["items"].([]any) {
			if m := it.(map[string]any); m["id"] == newA {
				return m["title"]
			}
		}
		return nil
	}())

	// date range is inclusive
	_, body, _ = e.get(t, alice.token, petID, url.Values{"from": {"2024-01-10"}, "to": {"2024-06-01"}})
	assert.Equal(t, []string{mid, old}, ids(body))
	_, body, _ = e.get(t, alice.token, petID, url.Values{"from": {"2024-06-02"}})
	assert.ElementsMatch(t, sameDay, ids(body))

	// text search is case-insensitive, matches the type, and treats % literally
	_, body, _ = e.get(t, alice.token, petID, url.Values{"q": {"gastr"}})
	assert.Equal(t, []string{mid}, ids(body))
	_, body, _ = e.get(t, alice.token, petID, url.Values{"q": {"DENTAL"}})
	assert.Equal(t, []string{newA}, ids(body))
	_, body, _ = e.get(t, alice.token, petID, url.Values{"q": {"100%"}})
	assert.Equal(t, []string{mid}, ids(body))
	_, body, _ = e.get(t, alice.token, petID, url.Values{"q": {"%"}})
	assert.Equal(t, []string{mid}, ids(body))
	_, body, _ = e.get(t, alice.token, petID, url.Values{"q": {"nothing here"}})
	assert.Empty(t, ids(body))

	// type filter
	_, body, _ = e.get(t, alice.token, petID, url.Values{"type": {"visit"}})
	assert.Len(t, ids(body), 4)

	// cursor pagination walks every item once, in order
	var got []string
	cursor := ""
	for range 5 {
		q := url.Values{"limit": {"2"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		st, body, ct := e.get(t, alice.token, petID, q)
		require.Equal(t, http.StatusOK, st)
		assert.Contains(t, ct, "application/json")
		got = append(got, ids(body)...)
		next, ok := body["page"].(map[string]any)["nextCursor"].(string)
		if !ok {
			break
		}
		cursor = next
	}
	assert.Equal(t, append(sameDay, mid, old), got)
}

func TestTimelineValidationAndAccess(t *testing.T) {
	e := newEnv(t)
	alice, viewer, stranger := e.newUser(t), e.newUser(t), e.newUser(t)
	petID := e.pet(t, alice, "viewer", viewer)
	e.visit(t, alice, petID, "2025-01-01", "check-up", "", "")

	for name, q := range map[string]url.Values{
		"bad limit":  {"limit": {"0"}},
		"bad cursor": {"cursor": {"nope"}},
		"bad type":   {"type": {"document"}},
		"bad from":   {"from": {"yesterday"}},
		"bad range":  {"from": {"2025-02-01"}, "to": {"2025-01-01"}},
	} {
		st, _, ct := e.get(t, alice.token, petID, q)
		assert.Equal(t, http.StatusBadRequest, st, name)
		assert.Contains(t, ct, "application/problem+json", name)
	}

	st, body, _ := e.get(t, viewer.token, petID, nil)
	assert.Equal(t, http.StatusOK, st, "viewers can read")
	assert.Len(t, ids(body), 1)

	st, _, _ = e.get(t, stranger.token, petID, nil)
	assert.Equal(t, http.StatusNotFound, st)
	st, _, _ = e.get(t, "", petID, nil)
	assert.Equal(t, http.StatusUnauthorized, st)
}

func (e *env) weight(t *testing.T, u user, petID, on string, grams int) string {
	t.Helper()
	var id string
	require.NoError(t, e.pool.QueryRow(context.Background(),
		`INSERT INTO weight_entries (pet_id, measured_on, weight_grams, created_by, updated_by) VALUES ($1, $2, $3, $4, $4) RETURNING id::text`,
		petID, on, grams, u.id).Scan(&id))
	return id
}

func TestTimelineIncludesWeights(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, "", user{})
	v1 := e.visit(t, alice, petID, "2025-01-10", "check-up", "Annual", "")
	w1 := e.weight(t, alice, petID, "2025-02-10", 4250)
	v2 := e.visit(t, alice, petID, "2025-03-10", "illness", "Cough", "")
	w2 := e.weight(t, alice, petID, "2025-01-05", 4100)
	other := e.pet(t, alice, "", user{})
	e.weight(t, alice, other, "2025-06-01", 9999)

	// visits and weights are merged, newest first
	st, body, _ := e.get(t, alice.token, petID, nil)
	require.Equal(t, http.StatusOK, st)
	assert.Equal(t, []string{v2, w1, v1, w2}, ids(body))
	item := body["items"].([]any)[1].(map[string]any)
	assert.Equal(t, "weight", item["type"])
	assert.Equal(t, "2025-02-10", item["occurredOn"])
	assert.EqualValues(t, 4250, item["weightGrams"])
	assert.Equal(t, alice.id.String(), item["createdBy"])

	// type filter
	_, body, _ = e.get(t, alice.token, petID, url.Values{"type": {"weight"}})
	assert.Equal(t, []string{w1, w2}, ids(body))
	_, body, _ = e.get(t, alice.token, petID, url.Values{"type": {"visit"}})
	assert.Equal(t, []string{v2, v1}, ids(body))

	// date range
	_, body, _ = e.get(t, alice.token, petID, url.Values{"from": {"2025-01-20"}, "to": {"2025-02-28"}})
	assert.Equal(t, []string{w1}, ids(body))

	// text search matches the gram value
	_, body, _ = e.get(t, alice.token, petID, url.Values{"q": {"4250"}})
	assert.Equal(t, []string{w1}, ids(body))

	// paging across both sources
	_, body, _ = e.get(t, alice.token, petID, url.Values{"limit": {"3"}})
	assert.Equal(t, []string{v2, w1, v1}, ids(body))
	next := body["page"].(map[string]any)["nextCursor"].(string)
	_, body, _ = e.get(t, alice.token, petID, url.Values{"limit": {"3"}, "cursor": {next}})
	assert.Equal(t, []string{w2}, ids(body))
}

func (e *env) vaccination(t *testing.T, u user, petID, on, vaccine, batch, nextDue string) string {
	t.Helper()
	var due any
	if nextDue != "" {
		due = nextDue
	}
	var id string
	require.NoError(t, e.pool.QueryRow(context.Background(),
		`INSERT INTO vaccinations (pet_id, given_on, vaccine, batch_number, next_due_on, created_by, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $6) RETURNING id::text`,
		petID, on, vaccine, batch, due, u.id).Scan(&id))
	return id
}

// Vaccinations merge with visits in one newest-first list (BR-21, BR-82).
func TestTimelineIncludesVaccinations(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, "", user{})
	v1 := e.visit(t, alice, petID, "2024-01-10", "check-up", "Annual", "")
	r1 := e.vaccination(t, alice, petID, "2024-03-05", "Rabies", "LOT-77", "2025-03-05")
	v2 := e.visit(t, alice, petID, "2024-06-01", "illness", "Vomiting", "")
	r2 := e.vaccination(t, alice, petID, "2024-09-01", "Distemper", "", "")
	other := e.pet(t, alice, "", user{})
	e.vaccination(t, alice, other, "2024-12-01", "Other pet", "", "")

	st, body, _ := e.get(t, alice.token, petID, nil)
	require.Equal(t, http.StatusOK, st)
	assert.Equal(t, []string{r2, v2, r1, v1}, ids(body))
	items := body["items"].([]any)
	rabies := items[2].(map[string]any)
	assert.Equal(t, "vaccination", rabies["type"])
	assert.Equal(t, "2024-03-05", rabies["occurredOn"])
	assert.Equal(t, "Rabies", rabies["title"])
	assert.Equal(t, "Next due 2025-03-05", rabies["summary"])
	assert.Equal(t, alice.id.String(), rabies["createdBy"])
	assert.NotContains(t, items[0], "summary")
	assert.NotContains(t, rabies, "visitType")

	// type filter, date range and text search (vaccine and batch number)
	_, body, _ = e.get(t, alice.token, petID, url.Values{"type": {"vaccination"}})
	assert.Equal(t, []string{r2, r1}, ids(body))
	_, body, _ = e.get(t, alice.token, petID, url.Values{"type": {"visit"}})
	assert.Equal(t, []string{v2, v1}, ids(body))
	_, body, _ = e.get(t, alice.token, petID, url.Values{"type": {"visit,vaccination"}, "from": {"2024-03-05"}, "to": {"2024-06-01"}})
	assert.Equal(t, []string{v2, r1}, ids(body))
	_, body, _ = e.get(t, alice.token, petID, url.Values{"q": {"lot-77"}})
	assert.Equal(t, []string{r1}, ids(body))
	_, body, _ = e.get(t, alice.token, petID, url.Values{"q": {"distem"}})
	assert.Equal(t, []string{r2}, ids(body))

	// cursor pagination walks both sources once, in order
	var got []string
	cursor := ""
	for range 5 {
		q := url.Values{"limit": {"3"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		_, body, _ := e.get(t, alice.token, petID, q)
		got = append(got, ids(body)...)
		next, ok := body["page"].(map[string]any)["nextCursor"].(string)
		if !ok {
			break
		}
		cursor = next
	}
	assert.Equal(t, []string{r2, v2, r1, v1}, got)

	// a vaccination and a visit on the same date are ordered by id descending (BR-79)
	a := e.visit(t, alice, petID, "2025-05-05", "dental", "", "")
	b := e.vaccination(t, alice, petID, "2025-05-05", "Same day", "", "")
	_, body, _ = e.get(t, alice.token, petID, url.Values{"from": {"2025-05-05"}})
	want := []string{a, b}
	if a < b {
		want = []string{b, a}
	}
	assert.Equal(t, want, ids(body))
}

func TestVisitsIndexExists(t *testing.T) {
	e := newEnv(t)
	var def string
	require.NoError(t, e.pool.QueryRow(context.Background(),
		`SELECT indexdef FROM pg_indexes WHERE tablename = 'visits' AND indexname = 'visits_pet_idx'`).Scan(&def))
	assert.Contains(t, def, "(pet_id, visited_on DESC, id DESC)")
}
