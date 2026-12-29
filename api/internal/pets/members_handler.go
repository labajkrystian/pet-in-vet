package pets

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/labajkrystian/pet-in-vet/api/internal/apigen"
	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
	"github.com/labajkrystian/pet-in-vet/api/internal/problem"
)

// MemberHandler serves the sharing endpoints: members, invites and accepting an invite.
type MemberHandler struct {
	svc    *MemberService
	tokens *auth.Tokens
}

// NewMemberHandler returns the HTTP handler. tokens verifies the bearer access tokens.
func NewMemberHandler(svc *MemberService, tokens *auth.Tokens) *MemberHandler {
	return &MemberHandler{svc: svc, tokens: tokens}
}

// Routes mounts the sharing endpoints. All of them need an access token.
func (h *MemberHandler) Routes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(auth.Middleware(h.tokens))
		r.With(RequirePet(h.svc.pets, PermRead)).Get("/api/v1/pets/{petId}/members", h.listMembers)
		r.With(RequirePet(h.svc.pets, PermManage)).Post("/api/v1/pets/{petId}/members", h.invite)
		r.With(RequirePet(h.svc.pets, PermManage)).Patch("/api/v1/pets/{petId}/members/{userId}", h.changeRole)
		// Any member may remove themselves, so the route only needs read access; the service asks for
		// ownership when the target is someone else.
		r.With(RequirePet(h.svc.pets, PermRead)).Delete("/api/v1/pets/{petId}/members/{userId}", h.removeMember)
		r.With(RequirePet(h.svc.pets, PermManage)).Get("/api/v1/pets/{petId}/invites", h.listInvites)
		r.With(RequirePet(h.svc.pets, PermManage)).Delete("/api/v1/pets/{petId}/invites/{inviteId}", h.revokeInvite)
		r.Post("/api/v1/invites/{token}/accept", h.accept)
	})
}

func (h *MemberHandler) listMembers(w http.ResponseWriter, r *http.Request) {
	petID, _ := uuid.Parse(chi.URLParam(r, "petId"))
	userID, _ := auth.UserID(r.Context())
	ms, err := h.svc.Members(r.Context(), userID, petID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := apigen.MemberList{Items: make([]apigen.Member, len(ms)), Page: apigen.PageInfo{Limit: int32(len(ms))}} //nolint:gosec // a pet has few members
	for i, m := range ms {
		out.Items[i] = memberToAPI(m)
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *MemberHandler) invite(w http.ResponseWriter, r *http.Request) {
	petID, _ := uuid.Parse(chi.URLParam(r, "petId"))
	var body struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if !decode(w, r, &body) {
		return
	}
	userID, _ := auth.UserID(r.Context())
	inv, err := h.svc.Invite(r.Context(), userID, petID, body.Email, Role(body.Role))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, inviteToAPI(inv))
}

func (h *MemberHandler) changeRole(w http.ResponseWriter, r *http.Request) {
	petID, _ := uuid.Parse(chi.URLParam(r, "petId"))
	target, err := uuid.Parse(chi.URLParam(r, "userId"))
	if err != nil {
		problem.NotFound(w, r)
		return
	}
	var body struct {
		Role string `json:"role"`
	}
	if !decode(w, r, &body) {
		return
	}
	userID, _ := auth.UserID(r.Context())
	m, err := h.svc.ChangeRole(r.Context(), userID, petID, target, Role(body.Role))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, memberToAPI(m))
}

func (h *MemberHandler) removeMember(w http.ResponseWriter, r *http.Request) {
	petID, _ := uuid.Parse(chi.URLParam(r, "petId"))
	target, err := uuid.Parse(chi.URLParam(r, "userId"))
	if err != nil {
		problem.NotFound(w, r)
		return
	}
	userID, _ := auth.UserID(r.Context())
	if err := h.svc.Remove(r.Context(), userID, petID, target); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *MemberHandler) listInvites(w http.ResponseWriter, r *http.Request) {
	petID, _ := uuid.Parse(chi.URLParam(r, "petId"))
	userID, _ := auth.UserID(r.Context())
	invs, err := h.svc.Invites(r.Context(), userID, petID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := apigen.InviteList{Items: make([]apigen.Invite, len(invs)), Page: apigen.PageInfo{Limit: int32(len(invs))}} //nolint:gosec // few pending invites
	for i, inv := range invs {
		out.Items[i] = inviteToAPI(inv)
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *MemberHandler) revokeInvite(w http.ResponseWriter, r *http.Request) {
	petID, _ := uuid.Parse(chi.URLParam(r, "petId"))
	inviteID, err := uuid.Parse(chi.URLParam(r, "inviteId"))
	if err != nil {
		problem.NotFound(w, r)
		return
	}
	userID, _ := auth.UserID(r.Context())
	if err := h.svc.RevokeInvite(r.Context(), userID, petID, inviteID); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *MemberHandler) accept(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserID(r.Context())
	p, err := h.svc.Accept(r.Context(), userID, chi.URLParam(r, "token"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAPI(p))
}

func (h *MemberHandler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var verr *ValidationError
	switch {
	case errors.As(err, &verr):
		fields := make([]problem.FieldError, len(verr.Fields))
		for i, f := range verr.Fields {
			fields[i] = problem.FieldError{Field: f.Field, Message: f.Message}
		}
		problem.Write(w, problem.Validation(fields...))
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrInviteNotFound):
		problem.NotFound(w, r)
	case errors.Is(err, ErrForbidden):
		problem.Write(w, problem.New(http.StatusForbidden, "Your role on this pet does not allow this action."))
	case errors.Is(err, ErrLastOwner):
		problem.Write(w, problem.New(http.StatusConflict, "A pet needs at least one owner. Make another member an owner first."))
	case errors.Is(err, ErrAlreadyMember):
		problem.Write(w, problem.New(http.StatusConflict, "This person is already a member of the pet."))
	case errors.Is(err, ErrInviteGone):
		problem.Write(w, problem.New(http.StatusGone, "This invite has expired, was revoked or was already used."))
	default:
		problem.Internal(w, r, err)
	}
}

func memberToAPI(m Member) apigen.Member {
	return apigen.Member{
		UserId: m.UserID, Email: openapi_types.Email(m.Email), DisplayName: m.DisplayName,
		Role: apigen.PetRole(m.Role), CreatedAt: m.CreatedAt.UTC(),
	}
}

func inviteToAPI(i Invite) apigen.Invite {
	return apigen.Invite{
		Id: i.ID, Email: openapi_types.Email(i.Email), Role: apigen.PetRole(i.Role),
		ExpiresAt: i.ExpiresAt.UTC(), CreatedAt: i.CreatedAt.UTC(),
	}
}
