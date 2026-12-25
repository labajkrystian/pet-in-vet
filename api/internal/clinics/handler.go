package clinics

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/labajkrystian/pet-in-vet/api/internal/apigen"
	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
	"github.com/labajkrystian/pet-in-vet/api/internal/problem"
)

const (
	maxRequestBodyBytes = 1 << 20
	defaultLimit        = 20
	maxLimit            = 100
)

// Handler serves the /api/v1/clinics and /api/v1/vets endpoints described in openapi/openapi.yaml.
type Handler struct {
	svc    *Service
	tokens *auth.Tokens
}

// NewHandler returns the HTTP handler. tokens verifies the bearer access tokens.
func NewHandler(svc *Service, tokens *auth.Tokens) *Handler {
	return &Handler{svc: svc, tokens: tokens}
}

// Routes mounts the endpoints. All of them need an access token.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/api/v1/clinics", func(r chi.Router) {
		r.Use(auth.Middleware(h.tokens))
		r.Get("/", h.listClinics)
		r.Post("/", h.createClinic)
		r.Get("/{clinicId}", h.getClinic)
		r.Patch("/{clinicId}", h.updateClinic)
		r.Delete("/{clinicId}", h.deleteClinic)
		r.Get("/{clinicId}/vets", h.listClinicVets)
		r.Post("/{clinicId}/vets", h.createVet)
	})
	r.Route("/api/v1/vets", func(r chi.Router) {
		r.Use(auth.Middleware(h.tokens))
		r.Get("/", h.listVets)
		r.Get("/{vetId}", h.getVet)
		r.Patch("/{vetId}", h.updateVet)
		r.Delete("/{vetId}", h.deleteVet)
	})
}

type clinicBody struct {
	Name    *string `json:"name"`
	Address *string `json:"address"`
	Phone   *string `json:"phone"`
	Email   *string `json:"email"`
}

type vetBody struct {
	Name  *string `json:"name"`
	Phone *string `json:"phone"`
	Email *string `json:"email"`
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (h *Handler) createClinic(w http.ResponseWriter, r *http.Request) {
	var b clinicBody
	if !decode(w, r, &b) {
		return
	}
	userID, _ := auth.UserID(r.Context())
	c, err := h.svc.CreateClinic(r.Context(), userID, ClinicFields{Name: str(b.Name), Address: str(b.Address), Phone: str(b.Phone), Email: str(b.Email)})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, clinicToAPI(c))
}

func (h *Handler) getClinic(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "clinicId")
	if !ok {
		return
	}
	userID, _ := auth.UserID(r.Context())
	c, err := h.svc.GetClinic(r.Context(), userID, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, clinicToAPI(c))
}

func (h *Handler) listClinics(w http.ResponseWriter, r *http.Request) {
	limit, after, ok := pageParams(w, r)
	if !ok {
		return
	}
	userID, _ := auth.UserID(r.Context())
	items, next, err := h.svc.ListClinics(r.Context(), userID, after, limit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := apigen.ClinicList{Items: make([]apigen.Clinic, len(items)), Page: pageInfo(limit, next)}
	for i, c := range items {
		out.Items[i] = clinicToAPI(c)
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) updateClinic(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "clinicId")
	if !ok {
		return
	}
	var b clinicBody
	if !decode(w, r, &b) {
		return
	}
	userID, _ := auth.UserID(r.Context())
	c, err := h.svc.UpdateClinic(r.Context(), userID, id, ClinicUpdate{Name: b.Name, Address: b.Address, Phone: b.Phone, Email: b.Email})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, clinicToAPI(c))
}

func (h *Handler) deleteClinic(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "clinicId")
	if !ok {
		return
	}
	userID, _ := auth.UserID(r.Context())
	if err := h.svc.DeleteClinic(r.Context(), userID, id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) createVet(w http.ResponseWriter, r *http.Request) {
	clinicID, ok := idParam(w, r, "clinicId")
	if !ok {
		return
	}
	var b vetBody
	if !decode(w, r, &b) {
		return
	}
	userID, _ := auth.UserID(r.Context())
	v, err := h.svc.CreateVet(r.Context(), userID, clinicID, VetFields{Name: str(b.Name), Phone: str(b.Phone), Email: str(b.Email)})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, vetToAPI(v))
}

func (h *Handler) listClinicVets(w http.ResponseWriter, r *http.Request) {
	clinicID, ok := idParam(w, r, "clinicId")
	if !ok {
		return
	}
	h.listVetsFor(w, r, &clinicID)
}

func (h *Handler) listVets(w http.ResponseWriter, r *http.Request) { h.listVetsFor(w, r, nil) }

func (h *Handler) listVetsFor(w http.ResponseWriter, r *http.Request, clinicID *uuid.UUID) {
	limit, after, ok := pageParams(w, r)
	if !ok {
		return
	}
	userID, _ := auth.UserID(r.Context())
	items, next, err := h.svc.ListVets(r.Context(), userID, clinicID, after, limit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := apigen.VetList{Items: make([]apigen.Vet, len(items)), Page: pageInfo(limit, next)}
	for i, v := range items {
		out.Items[i] = vetToAPI(v)
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) getVet(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "vetId")
	if !ok {
		return
	}
	userID, _ := auth.UserID(r.Context())
	v, err := h.svc.GetVet(r.Context(), userID, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, vetToAPI(v))
}

func (h *Handler) updateVet(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "vetId")
	if !ok {
		return
	}
	var b vetBody
	if !decode(w, r, &b) {
		return
	}
	userID, _ := auth.UserID(r.Context())
	v, err := h.svc.UpdateVet(r.Context(), userID, id, VetUpdate{Name: b.Name, Phone: b.Phone, Email: b.Email})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, vetToAPI(v))
}

func (h *Handler) deleteVet(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "vetId")
	if !ok {
		return
	}
	userID, _ := auth.UserID(r.Context())
	if err := h.svc.DeleteVet(r.Context(), userID, id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// idParam reads a path ID. A malformed ID can match nothing, so it is a 404 like any unknown ID.
func idParam(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		problem.NotFound(w, r)
		return uuid.Nil, false
	}
	return id, true
}

func pageParams(w http.ResponseWriter, r *http.Request) (int, *PageCursor, bool) {
	q := r.URL.Query()
	limit := defaultLimit
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLimit {
			problem.Write(w, problem.New(http.StatusBadRequest, "limit must be between 1 and 100."))
			return 0, nil, false
		}
		limit = n
	}
	var after *PageCursor
	if v := q.Get("cursor"); v != "" {
		c, ok := decodeCursor(v)
		if !ok {
			problem.Write(w, problem.New(http.StatusBadRequest, "The cursor is invalid."))
			return 0, nil, false
		}
		after = &c
	}
	return limit, after, true
}

func pageInfo(limit int, next *PageCursor) apigen.PageInfo {
	p := apigen.PageInfo{Limit: int32(limit)} //nolint:gosec // limit <= 100
	if next != nil {
		c := encodeCursor(*next)
		p.NextCursor = &c
	}
	return p
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var verr *ValidationError
	switch {
	case errors.As(err, &verr):
		fields := make([]problem.FieldError, len(verr.Fields))
		for i, f := range verr.Fields {
			fields[i] = problem.FieldError{Field: f.Field, Message: f.Message}
		}
		problem.Write(w, problem.Validation(fields...))
	case errors.Is(err, ErrNotFound):
		problem.NotFound(w, r)
	default:
		problem.Internal(w, r, err)
	}
}

func clinicToAPI(c Clinic) apigen.Clinic {
	return apigen.Clinic{
		Id: c.ID, Name: c.Name, Address: c.Address, Phone: c.Phone, Email: c.Email,
		CreatedBy: c.CreatedBy, UpdatedBy: c.UpdatedBy, CreatedAt: c.CreatedAt.UTC(), UpdatedAt: c.UpdatedAt.UTC(),
	}
}

func vetToAPI(v Vet) apigen.Vet {
	return apigen.Vet{
		Id: v.ID, ClinicId: v.ClinicID, Name: v.Name, Phone: v.Phone, Email: v.Email,
		CreatedBy: v.CreatedBy, UpdatedBy: v.UpdatedBy, CreatedAt: v.CreatedAt.UTC(), UpdatedAt: v.UpdatedAt.UTC(),
	}
}

func encodeCursor(c PageCursor) string {
	raw := c.CreatedAt.UTC().Format(time.RFC3339Nano) + "|" + c.ID.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeCursor(s string) (PageCursor, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return PageCursor{}, false
	}
	ts, id, ok := strings.Cut(string(raw), "|")
	if !ok {
		return PageCursor{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return PageCursor{}, false
	}
	u, err := uuid.Parse(id)
	if err != nil {
		return PageCursor{}, false
	}
	return PageCursor{CreatedAt: t, ID: u}, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		problem.Write(w, problem.New(http.StatusBadRequest, "The request body is not valid JSON."))
		return false
	}
	return true
}
