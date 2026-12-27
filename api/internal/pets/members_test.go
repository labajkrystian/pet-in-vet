package pets_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
	"github.com/labajkrystian/pet-in-vet/api/internal/dbtest"
	"github.com/labajkrystian/pet-in-vet/api/internal/httpserver"
	"github.com/labajkrystian/pet-in-vet/api/internal/mail"
	"github.com/labajkrystian/pet-in-vet/api/internal/pets"
)

type shareEnv struct {
	*env
	mail *mail.Recorder
}

func newShareEnv(t *testing.T) *shareEnv {
	t.Helper()
	pool := dbtest.NewMigratedPool(t)
	e := &env{pool: pool, tok: auth.NewTokens(secret)}
	store := pets.NewPgStore(pool)
	svc := pets.NewService(store)
	rec := &mail.Recorder{}
	h := pets.NewHandler(svc, e.tok)
	mh := pets.NewMemberHandler(pets.NewMemberService(svc, store,
		pets.WithMailer(rec, "https://app.example.com"), pets.WithLogger(slog.New(slog.DiscardHandler))), e.tok)
	e.srv = httptest.NewServer(httpserver.NewRouter(slog.New(slog.DiscardHandler),
		httpserver.WithRoutes(h.Routes), httpserver.WithRoutes(mh.Routes)))
	t.Cleanup(e.srv.Close)
	return &shareEnv{env: e, mail: rec}
}

func (e *shareEnv) email(t *testing.T, u user) string {
	t.Helper()
	var email string
	require.NoError(t, e.pool.QueryRow(context.Background(), "SELECT email FROM users WHERE id = $1", u.id).Scan(&email))
	return email
}

var tokenRe = regexp.MustCompile(`accept-invite\?token=([A-Za-z0-9_%-]+)`)

// invite invites email as role and returns the token from the mail that was sent.
func (e *shareEnv) invite(t *testing.T, owner user, petID uuid.UUID, email, role string) (inviteID, token string) {
	t.Helper()
	before := len(e.mail.Messages())
	r := e.do(t, http.MethodPost, "/api/v1/pets/"+petID.String()+"/members", owner.token, map[string]any{"email": email, "role": role})
	require.Equal(t, http.StatusCreated, r.status, r.body)
	msgs := e.mail.Messages()
	require.Len(t, msgs, before+1)
	m := tokenRe.FindStringSubmatch(msgs[len(msgs)-1].Body)
	require.NotNil(t, m, "mail has the accept link")
	tok, err := url.QueryUnescape(m[1])
	require.NoError(t, err)
	assert.Equal(t, email, msgs[len(msgs)-1].To)
	return r.body["id"].(string), tok
}

func (e *shareEnv) accept(t *testing.T, u user, token string) reply {
	t.Helper()
	return e.do(t, http.MethodPost, "/api/v1/invites/"+url.PathEscape(token)+"/accept", u.token, nil)
}

func TestPartnerAcceptsInviteAndSeesThePet(t *testing.T) {
	e := newShareEnv(t)
	owner, partner := e.newUser(t), e.newUser(t)
	petID := e.createPet(t, owner, "Rex")
	partnerEmail := e.email(t, partner)

	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodGet, "/api/v1/pets/"+petID.String(), partner.token, nil).status)

	id, token := e.invite(t, owner, petID, partnerEmail, "editor")
	assert.NotEmpty(t, id)

	var stored []byte
	require.NoError(t, e.pool.QueryRow(context.Background(), "SELECT token_hash FROM pet_invites WHERE id = $1", id).Scan(&stored))
	assert.NotContains(t, string(stored), token, "only a hash is stored")

	r := e.accept(t, partner, token)
	require.Equal(t, http.StatusOK, r.status, r.body)
	assert.Equal(t, petID.String(), r.body["id"])
	assert.Equal(t, "editor", r.body["role"])

	g := e.do(t, http.MethodGet, "/api/v1/pets/"+petID.String(), partner.token, nil)
	assert.Equal(t, http.StatusOK, g.status)
	list := e.do(t, http.MethodGet, "/api/v1/pets", partner.token, nil)
	assert.Len(t, list.body["items"], 1)

	m := e.do(t, http.MethodGet, "/api/v1/pets/"+petID.String()+"/members", partner.token, nil)
	require.Equal(t, http.StatusOK, m.status)
	assert.Len(t, m.body["items"], 2)

	// The link works once.
	assert.Equal(t, http.StatusGone, e.accept(t, partner, token).status)
	pending := e.do(t, http.MethodGet, "/api/v1/pets/"+petID.String()+"/invites", owner.token, nil)
	assert.Empty(t, pending.body["items"])
}

func TestExpiredInviteFails(t *testing.T) {
	e := newShareEnv(t)
	owner, partner := e.newUser(t), e.newUser(t)
	petID := e.createPet(t, owner, "Rex")
	id, token := e.invite(t, owner, petID, e.email(t, partner), "viewer")

	var days float64
	require.NoError(t, e.pool.QueryRow(context.Background(),
		"SELECT extract(epoch FROM expires_at - created_at) / 86400 FROM pet_invites WHERE id = $1", id).Scan(&days))
	assert.InDelta(t, 7, days, 0.01, "an invite lasts 7 days")

	_, err := e.pool.Exec(context.Background(), "UPDATE pet_invites SET expires_at = now() - interval '1 second' WHERE id = $1", id)
	require.NoError(t, err)

	assert.Equal(t, http.StatusGone, e.accept(t, partner, token).status)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodGet, "/api/v1/pets/"+petID.String(), partner.token, nil).status)
}

func TestRevokedInviteFails(t *testing.T) {
	e := newShareEnv(t)
	owner, partner := e.newUser(t), e.newUser(t)
	petID := e.createPet(t, owner, "Rex")
	id, token := e.invite(t, owner, petID, e.email(t, partner), "viewer")

	pending := e.do(t, http.MethodGet, "/api/v1/pets/"+petID.String()+"/invites", owner.token, nil)
	assert.Len(t, pending.body["items"], 1)

	assert.Equal(t, http.StatusNoContent, e.do(t, http.MethodDelete, "/api/v1/pets/"+petID.String()+"/invites/"+id, owner.token, nil).status)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodDelete, "/api/v1/pets/"+petID.String()+"/invites/"+id, owner.token, nil).status, "already revoked")

	assert.Equal(t, http.StatusGone, e.accept(t, partner, token).status)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodGet, "/api/v1/pets/"+petID.String(), partner.token, nil).status)
}

func TestNewInviteReplacesEarlierOne(t *testing.T) {
	e := newShareEnv(t)
	owner, partner := e.newUser(t), e.newUser(t)
	petID := e.createPet(t, owner, "Rex")
	_, first := e.invite(t, owner, petID, e.email(t, partner), "viewer")
	_, second := e.invite(t, owner, petID, e.email(t, partner), "editor")

	assert.Equal(t, http.StatusGone, e.accept(t, partner, first).status)
	r := e.accept(t, partner, second)
	require.Equal(t, http.StatusOK, r.status)
	assert.Equal(t, "editor", r.body["role"])
}

func TestAcceptNeedsTheInvitedAccount(t *testing.T) {
	e := newShareEnv(t)
	owner, partner, other := e.newUser(t), e.newUser(t), e.newUser(t)
	petID := e.createPet(t, owner, "Rex")
	_, token := e.invite(t, owner, petID, e.email(t, partner), "viewer")

	assert.Equal(t, http.StatusUnauthorized, e.do(t, http.MethodPost, "/api/v1/invites/"+token+"/accept", "", nil).status)
	assert.Equal(t, http.StatusNotFound, e.accept(t, other, token).status, "another account cannot use the link")
	assert.Equal(t, http.StatusNotFound, e.accept(t, partner, "no-such-token").status)
	assert.Equal(t, http.StatusOK, e.accept(t, partner, token).status)
}

func TestInviteRules(t *testing.T) {
	e := newShareEnv(t)
	owner, editor, viewer, stranger := e.newUser(t), e.newUser(t), e.newUser(t), e.newUser(t)
	petID := e.createPet(t, owner, "Rex")
	e.addMember(t, petID, editor, "editor", owner)
	e.addMember(t, petID, viewer, "viewer", owner)
	path := "/api/v1/pets/" + petID.String() + "/members"
	body := map[string]any{"email": "New@Example.com", "role": "viewer"}

	for who, want := range map[string]int{"editor": 403, "viewer": 403, "stranger": 404} {
		u := map[string]user{"editor": editor, "viewer": viewer, "stranger": stranger}[who]
		assert.Equal(t, want, e.do(t, http.MethodPost, path, u.token, body).status, who)
		assert.Equal(t, want, e.do(t, http.MethodGet, "/api/v1/pets/"+petID.String()+"/invites", u.token, nil).status, who)
	}
	assert.Empty(t, e.mail.Messages())

	assert.Equal(t, http.StatusUnprocessableEntity, e.do(t, http.MethodPost, path, owner.token, map[string]any{"email": "nope", "role": "viewer"}).status)
	assert.Equal(t, http.StatusUnprocessableEntity, e.do(t, http.MethodPost, path, owner.token, map[string]any{"email": "a@b.co", "role": "boss"}).status)
	assert.Equal(t, http.StatusConflict, e.do(t, http.MethodPost, path, owner.token, map[string]any{"email": e.email(t, editor), "role": "viewer"}).status, "already a member")

	r := e.do(t, http.MethodPost, path, owner.token, body)
	require.Equal(t, http.StatusCreated, r.status, r.body)
	assert.Equal(t, "new@example.com", r.body["email"])
	assert.Len(t, e.mail.Messages(), 1)
}

func TestMembersListVisibleToMembersOnly(t *testing.T) {
	e := newShareEnv(t)
	owner, viewer, stranger := e.newUser(t), e.newUser(t), e.newUser(t)
	petID := e.createPet(t, owner, "Rex")
	e.addMember(t, petID, viewer, "viewer", owner)
	path := "/api/v1/pets/" + petID.String() + "/members"

	r := e.do(t, http.MethodGet, path, viewer.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	assert.Len(t, r.body["items"], 2)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodGet, path, stranger.token, nil).status)
	assert.Equal(t, http.StatusForbidden, e.do(t, http.MethodGet, "/api/v1/pets/"+petID.String()+"/invites", viewer.token, nil).status)
}

func TestLastOwnerCannotLeave(t *testing.T) {
	e := newShareEnv(t)
	owner, partner := e.newUser(t), e.newUser(t)
	petID := e.createPet(t, owner, "Rex")
	e.addMember(t, petID, partner, "editor", owner)
	mine := "/api/v1/pets/" + petID.String() + "/members/" + owner.id.String()
	theirs := "/api/v1/pets/" + petID.String() + "/members/" + partner.id.String()

	// The only owner can neither leave nor be demoted.
	assert.Equal(t, http.StatusConflict, e.do(t, http.MethodDelete, mine, owner.token, nil).status)
	assert.Equal(t, http.StatusConflict, e.do(t, http.MethodPatch, mine, owner.token, map[string]any{"role": "editor"}).status)
	assert.Equal(t, http.StatusOK, e.do(t, http.MethodGet, "/api/v1/pets/"+petID.String(), owner.token, nil).status)

	// After handing over ownership, the first owner may leave.
	r := e.do(t, http.MethodPatch, theirs, owner.token, map[string]any{"role": "owner"})
	require.Equal(t, http.StatusOK, r.status, r.body)
	assert.Equal(t, "owner", r.body["role"])
	assert.Equal(t, http.StatusNoContent, e.do(t, http.MethodDelete, mine, owner.token, nil).status)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodGet, "/api/v1/pets/"+petID.String(), owner.token, nil).status)

	// Now the partner is the last owner.
	assert.Equal(t, http.StatusConflict, e.do(t, http.MethodDelete, theirs, partner.token, nil).status)
	var owners int
	require.NoError(t, e.pool.QueryRow(context.Background(), "SELECT count(*) FROM pet_members WHERE pet_id = $1 AND role = 'owner'", petID).Scan(&owners))
	assert.Equal(t, 1, owners)
}

func TestMemberManagementPermissions(t *testing.T) {
	e := newShareEnv(t)
	owner, editor, viewer, stranger := e.newUser(t), e.newUser(t), e.newUser(t), e.newUser(t)
	petID := e.createPet(t, owner, "Rex")
	e.addMember(t, petID, editor, "editor", owner)
	e.addMember(t, petID, viewer, "viewer", owner)
	base := "/api/v1/pets/" + petID.String() + "/members/"

	// Non-owners cannot change roles or remove others.
	assert.Equal(t, http.StatusForbidden, e.do(t, http.MethodPatch, base+viewer.id.String(), editor.token, map[string]any{"role": "editor"}).status)
	assert.Equal(t, http.StatusForbidden, e.do(t, http.MethodDelete, base+viewer.id.String(), editor.token, nil).status)
	assert.Equal(t, http.StatusForbidden, e.do(t, http.MethodPatch, base+viewer.id.String(), viewer.token, map[string]any{"role": "owner"}).status)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodPatch, base+viewer.id.String(), stranger.token, map[string]any{"role": "owner"}).status)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodDelete, base+viewer.id.String(), stranger.token, nil).status)

	// Owners can; unknown targets are 404; bad roles are 422.
	assert.Equal(t, http.StatusUnprocessableEntity, e.do(t, http.MethodPatch, base+viewer.id.String(), owner.token, map[string]any{"role": "boss"}).status)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodPatch, base+stranger.id.String(), owner.token, map[string]any{"role": "viewer"}).status)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodDelete, base+stranger.id.String(), owner.token, nil).status)
	assert.Equal(t, http.StatusOK, e.do(t, http.MethodPatch, base+viewer.id.String(), owner.token, map[string]any{"role": "editor"}).status)
	assert.Equal(t, http.StatusNoContent, e.do(t, http.MethodDelete, base+editor.id.String(), owner.token, nil).status)
	assert.Equal(t, http.StatusNotFound, e.do(t, http.MethodGet, "/api/v1/pets/"+petID.String(), editor.token, nil).status)

	// Anyone can leave.
	assert.Equal(t, http.StatusNoContent, e.do(t, http.MethodDelete, base+viewer.id.String(), viewer.token, nil).status)
}
