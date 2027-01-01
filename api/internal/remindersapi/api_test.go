package remindersapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
	"github.com/labajkrystian/pet-in-vet/api/internal/mail"
	"github.com/labajkrystian/pet-in-vet/api/internal/remindersapi"
)

type apiEnv struct {
	f      *fixture
	router chi.Router
	tokens *auth.Tokens
}

func newAPIEnv(t *testing.T) *apiEnv {
	f := newFixture(t)
	tokens := auth.NewTokens("0123456789abcdef0123456789abcdef")
	h := remindersapi.NewHandler(remindersapi.NewAPIService(remindersapi.NewPgAPIStore(f.pool)), tokens)
	r := chi.NewRouter()
	h.Routes(r)
	return &apiEnv{f: f, router: r, tokens: tokens}
}

func (e *apiEnv) do(t *testing.T, user uuid.UUID, method, path, body string) *httptest.ResponseRecorder {
	tok, err := e.tokens.Issue(user)
	require.NoError(t, err)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec
}

type listBody struct {
	Items []struct {
		ID      string `json:"id"`
		PetName string `json:"petName"`
		Kind    string `json:"kind"`
	} `json:"items"`
	Page struct {
		NextCursor *string `json:"nextCursor"`
	} `json:"page"`
}

func (e *apiEnv) list(t *testing.T, user uuid.UUID, query string) listBody {
	rec := e.do(t, user, http.MethodGet, "/api/v1/reminders"+query, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var out listBody
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	return out
}

func TestBothMembersGetTheReminderAndDismissIsPerUser(t *testing.T) {
	e := newAPIEnv(t)
	f := e.f
	owner := f.user(t, "owner@example.com")
	partner := f.user(t, "partner@example.com")
	stranger := f.user(t, "stranger@example.com")
	pet := f.pet(t, "Rex", owner)
	f.member(t, pet, partner, owner, "editor")
	f.exec(t, `INSERT INTO vaccinations (pet_id, vaccine, given_on, next_due_on, created_by, updated_by)
	           VALUES ($1, 'Rabies', $2::date - 300, $3::date, $4, $4)`, pet, ymd(0), ymd(2), owner)

	rec := &mail.Recorder{}
	res := run(t, f, rec)
	assert.Equal(t, 2, res.Sent)
	to := map[string]int{}
	for _, m := range rec.Messages() {
		to[m.To]++
	}
	assert.Equal(t, map[string]int{"owner@example.com": 1, "partner@example.com": 1}, to, "both members are emailed")

	ownerList := e.list(t, owner, "")
	partnerList := e.list(t, partner, "")
	require.Len(t, ownerList.Items, 1)
	require.Len(t, partnerList.Items, 1)
	assert.Equal(t, "Rex", ownerList.Items[0].PetName)
	assert.Equal(t, "vaccination", ownerList.Items[0].Kind)
	assert.Empty(t, e.list(t, stranger, "").Items)

	// Another user's reminder is a 404, and does not change it.
	path := "/api/v1/reminders/" + ownerList.Items[0].ID
	assert.Equal(t, http.StatusNotFound, e.do(t, stranger, http.MethodPatch, path, `{"dismissed":true}`).Code)

	// The owner dismisses; the partner still sees theirs.
	dis := e.do(t, owner, http.MethodPatch, path, `{"dismissed":true}`)
	require.Equal(t, http.StatusOK, dis.Code, dis.Body.String())
	assert.Contains(t, dis.Body.String(), `"dismissed":true`)
	assert.Empty(t, e.list(t, owner, "").Items)
	assert.Len(t, e.list(t, partner, "").Items, 1)
}

func TestSnoozeHidesUntilItEndsAndMustBeInTheFuture(t *testing.T) {
	e := newAPIEnv(t)
	f := e.f
	owner := f.user(t, "owner@example.com")
	pet := f.pet(t, "Rex", owner)
	f.exec(t, `INSERT INTO vaccinations (pet_id, vaccine, given_on, next_due_on, created_by, updated_by)
	           VALUES ($1, 'Rabies', $2::date - 300, $3::date, $4, $4)`, pet, ymd(0), ymd(2), owner)
	run(t, f, &mail.Recorder{})
	id := e.list(t, owner, "").Items[0].ID
	path := "/api/v1/reminders/" + id

	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	assert.Equal(t, http.StatusUnprocessableEntity, e.do(t, owner, http.MethodPatch, path, `{"snoozedUntil":"`+past+`"}`).Code)
	assert.Equal(t, http.StatusUnprocessableEntity, e.do(t, owner, http.MethodPatch, path, `{}`).Code)
	assert.Equal(t, http.StatusUnprocessableEntity, e.do(t, owner, http.MethodPatch, path, `{"dismissed":false}`).Code)

	future := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	rec := e.do(t, owner, http.MethodPatch, path, `{"snoozedUntil":"`+future+`"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, e.list(t, owner, "").Items)

	// An elapsed snooze shows the reminder again; null clears it.
	f.exec(t, `UPDATE reminders SET snoozed_until = now() - interval '1 minute'`)
	assert.Len(t, e.list(t, owner, "").Items, 1)
	f.exec(t, `UPDATE reminders SET snoozed_until = now() + interval '1 day'`)
	require.Equal(t, http.StatusOK, e.do(t, owner, http.MethodPatch, path, `{"snoozedUntil":null}`).Code)
	assert.Len(t, e.list(t, owner, "").Items, 1)
}

func TestListPaginatesAndHidesPetsTheCallerLeft(t *testing.T) {
	e := newAPIEnv(t)
	f := e.f
	owner := f.user(t, "owner@example.com")
	partner := f.user(t, "partner@example.com")
	pet := f.pet(t, "Rex", owner)
	f.member(t, pet, partner, owner, "viewer")
	for _, d := range []int{1, 2, 3} {
		f.exec(t, `INSERT INTO vaccinations (pet_id, vaccine, given_on, next_due_on, created_by, updated_by)
		           VALUES ($1, 'V', $2::date - 300, $3::date, $4, $4)`, pet, ymd(0), ymd(d), owner)
	}
	run(t, f, &mail.Recorder{})

	first := e.list(t, owner, "?limit=2")
	require.Len(t, first.Items, 2)
	require.NotNil(t, first.Page.NextCursor)
	second := e.list(t, owner, "?limit=2&cursor="+*first.Page.NextCursor)
	require.Len(t, second.Items, 1)
	assert.Nil(t, second.Page.NextCursor)
	assert.Equal(t, http.StatusBadRequest, e.do(t, owner, http.MethodGet, "/api/v1/reminders?cursor=bad", "").Code)

	f.exec(t, `DELETE FROM pet_members WHERE user_id = $1`, partner)
	assert.Empty(t, e.list(t, partner, "").Items, "a member who left no longer sees the pet's reminders")
	pid := first.Items[0].ID
	assert.Equal(t, http.StatusNotFound, e.do(t, partner, http.MethodPatch, "/api/v1/reminders/"+pid, `{"dismissed":true}`).Code)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/reminders", nil)
	w := httptest.NewRecorder()
	e.router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}
