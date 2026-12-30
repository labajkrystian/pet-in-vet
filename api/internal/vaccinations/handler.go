package vaccinations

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
	"github.com/labajkrystian/pet-in-vet/api/internal/pets"
	"github.com/labajkrystian/pet-in-vet/api/internal/problem"
)

const (
	maxRequestBodyBytes = 1 << 20
	defaultLimit        = 20
	maxLimit            = 100
	dateLayout          = "2006-01-02"
)

// Handler serves the /api/v1/pets/{petId}/vaccinations endpoints described in openapi/openapi.yaml.
type Handler struct {
	svc    *Service
	authz  pets.Authorizer
	tokens *auth.Tokens
}

// NewHandler returns the HTTP handler. authz is the pet role check (ADR-009); tokens verifies bearer tokens.
func NewHandler(svc *Service, authz pets.Authorizer, tokens *auth.Tokens) *Handler {
	return &Handler{svc: svc, authz: authz, tokens: tokens}
}

// Routes mounts the endpoints. Every route needs an access token and a role on the pet: any member reads,
// owners and editors write; non-members get 404.
func (h *Handler) Routes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(auth.Middleware(h.tokens))
		read := pets.RequirePet(h.authz, pets.PermRead)
		write := pets.RequirePet(h.authz, pets.PermWrite)
		const base = "/api/v1/pets/{petId}/vaccinations"
		r.With(read).Get(base, h.list)
		r.With(write).Post(base, h.create)
		r.With(read).Get(base+"/{vaccinationId}", h.get)
		r.With(write).Patch(base+"/{vaccinationId}", h.update)
		r.With(write).Delete(base+"/{vaccinationId}", h.delete)
	})
}

// UnmarshalJSON records that the field was sent; null leaves Val nil.
func (o *Opt[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Val = &v
	return nil
}

type body struct {
	VisitID     Opt[uuid.UUID] `json:"visitId"`
	Vaccine     *string        `json:"vaccine"`
	GivenOn     *string        `json:"givenOn"`
	BatchNumber *string        `json:"batchNumber"`
	NextDueOn   Opt[string]    `json:"nextDueOn"`
}

func parseDate(field, s string, errs *[]FieldError) *time.Time {
	d, err := time.Parse(dateLayout, s)
	if err != nil {
		*errs = append(*errs, FieldError{field, "must be a date like 2024-05-17"})
		return nil
	}
	return &d
}

func (b body) update() (Update, error) {
	var errs []FieldError
	u := Update{VisitID: b.VisitID, Vaccine: b.Vaccine, BatchNumber: b.BatchNumber}
	if b.GivenOn != nil {
		u.GivenOn = parseDate("givenOn", *b.GivenOn, &errs)
	}
	u.NextDueOn = Opt[time.Time]{Set: b.NextDueOn.Set}
	if b.NextDueOn.Set && b.NextDueOn.Val != nil {
		u.NextDueOn.Val = parseDate("nextDueOn", *b.NextDueOn.Val, &errs)
	}
	if len(errs) > 0 {
		return u, &ValidationError{Fields: errs}
	}
	return u, nil
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var b body
	if !decode(w, r, &b) {
		return
	}
	u, err := b.update()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	userID, _ := auth.UserID(r.Context())
	v, err := h.svc.Create(r.Context(), userID, petParam(r), u)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toAPI(v))
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	v, err := h.svc.Get(r.Context(), petParam(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAPI(v))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	limit, after, ok := pageParams(w, r)
	if !ok {
		return
	}
	items, next, err := h.svc.List(r.Context(), petParam(r), after, limit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := apigen.VaccinationList{Items: make([]apigen.Vaccination, len(items)), Page: apigen.PageInfo{Limit: int32(limit)}} //nolint:gosec // limit <= 100
	if next != nil {
		c := encodeCursor(*next)
		out.Page.NextCursor = &c
	}
	for i, v := range items {
		out.Items[i] = toAPI(v)
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var b body
	if !decode(w, r, &b) {
		return
	}
	u, err := b.update()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	userID, _ := auth.UserID(r.Context())
	v, err := h.svc.Update(r.Context(), userID, petParam(r), id, u)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAPI(v))
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if err := h.svc.Delete(r.Context(), petParam(r), id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// petParam returns the pet ID; RequirePet already rejected malformed IDs.
func petParam(r *http.Request) uuid.UUID {
	id, _ := uuid.Parse(chi.URLParam(r, "petId"))
	return id
}

// idParam reads the vaccination ID. A malformed ID can match nothing, so it is a 404 like any unknown ID.
func idParam(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "vaccinationId"))
	if err != nil {
		problem.NotFound(w, r)
		return uuid.Nil, false
	}
	return id, true
}

func pageParams(w http.ResponseWriter, r *http.Request) (int, *Cursor, bool) {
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
	var after *Cursor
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

func date(t time.Time) openapi_types.Date { return openapi_types.Date{Time: t} }

func toAPI(v Vaccination) apigen.Vaccination {
	out := apigen.Vaccination{
		Id: v.ID, PetId: v.PetID, VisitId: v.VisitID, Vaccine: v.Vaccine, GivenOn: date(v.GivenOn), BatchNumber: v.BatchNumber,
		CreatedBy: v.CreatedBy, UpdatedBy: v.UpdatedBy, CreatedAt: v.CreatedAt.UTC(), UpdatedAt: v.UpdatedAt.UTC(),
	}
	if v.NextDueOn != nil {
		d := date(*v.NextDueOn)
		out.NextDueOn = &d
	}
	return out
}

func encodeCursor(c Cursor) string {
	return base64.RawURLEncoding.EncodeToString([]byte(c.On.Format(dateLayout) + "|" + c.ID.String()))
}

func decodeCursor(s string) (Cursor, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Cursor{}, false
	}
	ds, id, ok := strings.Cut(string(raw), "|")
	if !ok {
		return Cursor{}, false
	}
	d, err := time.Parse(dateLayout, ds)
	if err != nil {
		return Cursor{}, false
	}
	u, err := uuid.Parse(id)
	if err != nil {
		return Cursor{}, false
	}
	return Cursor{On: d, ID: u}, true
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
