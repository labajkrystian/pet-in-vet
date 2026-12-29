package pets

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
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/labajkrystian/pet-in-vet/api/internal/apigen"
	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
	"github.com/labajkrystian/pet-in-vet/api/internal/problem"
)

const (
	maxRequestBodyBytes = 1 << 20
	defaultLimit        = 20
	maxLimit            = 100
	dateLayout          = "2006-01-02"
)

// Handler serves the /api/v1/pets endpoints described in openapi/openapi.yaml.
type Handler struct {
	svc    *Service
	tokens *auth.Tokens
}

// NewHandler returns the HTTP handler. tokens verifies the bearer access tokens.
func NewHandler(svc *Service, tokens *auth.Tokens) *Handler {
	return &Handler{svc: svc, tokens: tokens}
}

// Routes mounts the pet endpoints under /api/v1/pets. All of them need an access token.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/api/v1/pets", func(r chi.Router) {
		r.Use(auth.Middleware(h.tokens))
		r.Get("/", h.list)
		r.Post("/", h.create)
		r.With(RequirePet(h.svc, PermRead)).Get("/{petId}", h.get)
		r.With(RequirePet(h.svc, PermWrite)).Patch("/{petId}", h.update)
		r.With(RequirePet(h.svc, PermManage)).Delete("/{petId}", h.archive)
	})
}

type createBody struct {
	Name              string  `json:"name"`
	Species           string  `json:"species"`
	Breed             string  `json:"breed"`
	Sex               string  `json:"sex"`
	BirthOn           *string `json:"birthOn"`
	Microchip         string  `json:"microchip"`
	Allergies         string  `json:"allergies"`
	ChronicConditions string  `json:"chronicConditions"`
}

type updateBody struct {
	Name              *string         `json:"name"`
	Species           *string         `json:"species"`
	Breed             *string         `json:"breed"`
	Sex               *string         `json:"sex"`
	BirthOn           json.RawMessage `json:"birthOn"`
	Microchip         *string         `json:"microchip"`
	Allergies         *string         `json:"allergies"`
	ChronicConditions *string         `json:"chronicConditions"`
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var body createBody
	if !decode(w, r, &body) {
		return
	}
	f := Fields{
		Name: body.Name, Species: body.Species, Breed: body.Breed, Sex: body.Sex, Microchip: body.Microchip,
		Allergies: body.Allergies, ChronicConditions: body.ChronicConditions,
	}
	if body.BirthOn != nil {
		d, err := time.Parse(dateLayout, *body.BirthOn)
		if err != nil {
			h.fail(w, r, &ValidationError{Fields: []FieldError{{"birthOn", "must be a date like 2024-05-17"}}})
			return
		}
		f.BirthOn = &d
	}
	userID, _ := auth.UserID(r.Context())
	p, err := h.svc.Create(r.Context(), userID, f)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toAPI(p))
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	petID, ok := petIDParam(w, r)
	if !ok {
		return
	}
	userID, _ := auth.UserID(r.Context())
	p, err := h.svc.Get(r.Context(), userID, petID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAPI(p))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := defaultLimit
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLimit {
			problem.Write(w, problem.New(http.StatusBadRequest, "limit must be between 1 and 100."))
			return
		}
		limit = n
	}
	includeArchived := false
	if v := q.Get("includeArchived"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			problem.Write(w, problem.New(http.StatusBadRequest, "includeArchived must be true or false."))
			return
		}
		includeArchived = b
	}
	var after *PageCursor
	if v := q.Get("cursor"); v != "" {
		c, ok := decodeCursor(v)
		if !ok {
			problem.Write(w, problem.New(http.StatusBadRequest, "The cursor is invalid."))
			return
		}
		after = &c
	}
	userID, _ := auth.UserID(r.Context())
	items, next, err := h.svc.List(r.Context(), userID, includeArchived, after, limit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := apigen.PetList{Items: make([]apigen.Pet, len(items)), Page: apigen.PageInfo{Limit: int32(limit)}} //nolint:gosec // limit <= 100
	for i, p := range items {
		out.Items[i] = toAPI(p)
	}
	if next != nil {
		c := encodeCursor(*next)
		out.Page.NextCursor = &c
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	petID, ok := petIDParam(w, r)
	if !ok {
		return
	}
	var body updateBody
	if !decode(w, r, &body) {
		return
	}
	u := Update{
		Name: body.Name, Species: body.Species, Breed: body.Breed, Sex: body.Sex, Microchip: body.Microchip,
		Allergies: body.Allergies, ChronicConditions: body.ChronicConditions,
	}
	if body.BirthOn != nil { // sent; null clears it
		u.BirthOnSet = true
		if string(body.BirthOn) != "null" {
			var s string
			d, err := time.Time{}, json.Unmarshal(body.BirthOn, &s)
			if err == nil {
				d, err = time.Parse(dateLayout, s)
			}
			if err != nil {
				h.fail(w, r, &ValidationError{Fields: []FieldError{{"birthOn", "must be a date like 2024-05-17 or null"}}})
				return
			}
			u.BirthOn = &d
		}
	}
	userID, _ := auth.UserID(r.Context())
	p, err := h.svc.Update(r.Context(), userID, petID, u)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAPI(p))
}

func (h *Handler) archive(w http.ResponseWriter, r *http.Request) {
	petID, ok := petIDParam(w, r)
	if !ok {
		return
	}
	userID, _ := auth.UserID(r.Context())
	if err := h.svc.Archive(r.Context(), userID, petID); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// petIDParam reads the path ID. A malformed ID can match no pet, so it is a 404 like any unknown pet.
func petIDParam(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "petId"))
	if err != nil {
		problem.NotFound(w, r)
		return uuid.Nil, false
	}
	return id, true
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
	case errors.Is(err, ErrForbidden):
		problem.Write(w, problem.New(http.StatusForbidden, "Your role on this pet does not allow this action."))
	default:
		problem.Internal(w, r, err)
	}
}

func toAPI(p Pet) apigen.Pet {
	out := apigen.Pet{
		Id: p.ID, Name: p.Name, Species: p.Species, Breed: p.Breed, Sex: apigen.PetSex(p.Sex),
		Microchip: p.Microchip, Allergies: p.Allergies, ChronicConditions: p.ChronicConditions,
		ArchivedAt: p.ArchivedAt, Role: apigen.PetRole(p.Role), CreatedBy: p.CreatedBy, UpdatedBy: p.UpdatedBy,
		CreatedAt: p.CreatedAt.UTC(), UpdatedAt: p.UpdatedAt.UTC(),
	}
	if p.BirthOn != nil {
		out.BirthOn = &openapi_types.Date{Time: *p.BirthOn}
	}
	return out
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
