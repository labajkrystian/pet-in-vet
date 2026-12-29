package visits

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

// Handler serves the /api/v1/pets/{petId}/visits endpoints described in openapi/openapi.yaml.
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
		const visits = "/api/v1/pets/{petId}/visits"
		r.With(read).Get(visits, h.listVisits)
		r.With(write).Post(visits, h.createVisit)
		r.With(read).Get(visits+"/{visitId}", h.getVisit)
		r.With(write).Patch(visits+"/{visitId}", h.updateVisit)
		r.With(write).Delete(visits+"/{visitId}", h.deleteVisit)
		const treatments = visits + "/{visitId}/treatments"
		r.With(read).Get(treatments, h.listTreatments)
		r.With(write).Post(treatments, h.createTreatment)
		r.With(read).Get(treatments+"/{treatmentId}", h.getTreatment)
		r.With(write).Patch(treatments+"/{treatmentId}", h.updateTreatment)
		r.With(write).Delete(treatments+"/{treatmentId}", h.deleteTreatment)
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

type visitBody struct {
	VisitedOn    *string        `json:"visitedOn"`
	ClinicID     Opt[uuid.UUID] `json:"clinicId"`
	VetID        Opt[uuid.UUID] `json:"vetId"`
	Reason       *string        `json:"reason"`
	Type         *string        `json:"type"`
	Diagnosis    *string        `json:"diagnosis"`
	Notes        *string        `json:"notes"`
	CostMinor    Opt[int64]     `json:"costMinor"`
	CostCurrency Opt[string]    `json:"costCurrency"`
	FollowUpOn   Opt[string]    `json:"followUpOn"`
}

type treatmentBody struct {
	Medication   *string     `json:"medication"`
	Dosage       *string     `json:"dosage"`
	Frequency    *string     `json:"frequency"`
	StartOn      Opt[string] `json:"startOn"`
	EndOn        Opt[string] `json:"endOn"`
	Instructions *string     `json:"instructions"`
}

// parseDate turns a date-only string into UTC midnight. Problems are appended to errs.
func parseDate(field, s string, errs *[]FieldError) *time.Time {
	d, err := time.Parse(dateLayout, s)
	if err != nil {
		*errs = append(*errs, FieldError{field, "must be a date like 2024-05-17"})
		return nil
	}
	return &d
}

func parseOptDate(field string, o Opt[string], errs *[]FieldError) Opt[time.Time] {
	out := Opt[time.Time]{Set: o.Set}
	if o.Set && o.Val != nil {
		out.Val = parseDate(field, *o.Val, errs)
	}
	return out
}

func (b visitBody) update() (VisitUpdate, error) {
	var errs []FieldError
	u := VisitUpdate{
		ClinicID: b.ClinicID, VetID: b.VetID, Reason: b.Reason, Type: b.Type, Diagnosis: b.Diagnosis, Notes: b.Notes,
		CostMinor: b.CostMinor, CostCurrency: b.CostCurrency,
	}
	if b.VisitedOn != nil {
		u.VisitedOn = parseDate("visitedOn", *b.VisitedOn, &errs)
	}
	u.FollowUpOn = parseOptDate("followUpOn", b.FollowUpOn, &errs)
	if len(errs) > 0 {
		return u, &ValidationError{Fields: errs}
	}
	return u, nil
}

func (b treatmentBody) update() (TreatmentUpdate, error) {
	var errs []FieldError
	u := TreatmentUpdate{Medication: b.Medication, Dosage: b.Dosage, Frequency: b.Frequency, Instructions: b.Instructions}
	u.StartOn = parseOptDate("startOn", b.StartOn, &errs)
	u.EndOn = parseOptDate("endOn", b.EndOn, &errs)
	if len(errs) > 0 {
		return u, &ValidationError{Fields: errs}
	}
	return u, nil
}

func (h *Handler) createVisit(w http.ResponseWriter, r *http.Request) {
	petID := petParam(r)
	var b visitBody
	if !decode(w, r, &b) {
		return
	}
	u, err := b.update()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	userID, _ := auth.UserID(r.Context())
	v, err := h.svc.CreateVisit(r.Context(), userID, petID, u)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, visitToAPI(v))
}

func (h *Handler) getVisit(w http.ResponseWriter, r *http.Request) {
	visitID, ok := idParam(w, r, "visitId")
	if !ok {
		return
	}
	v, err := h.svc.GetVisit(r.Context(), petParam(r), visitID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, visitToAPI(v))
}

func (h *Handler) listVisits(w http.ResponseWriter, r *http.Request) {
	limit, after, ok := pageParams(w, r)
	if !ok {
		return
	}
	items, next, err := h.svc.ListVisits(r.Context(), petParam(r), after, limit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := apigen.VisitList{Items: make([]apigen.Visit, len(items)), Page: pageInfo(limit, next)}
	for i, v := range items {
		out.Items[i] = visitToAPI(v)
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) updateVisit(w http.ResponseWriter, r *http.Request) {
	visitID, ok := idParam(w, r, "visitId")
	if !ok {
		return
	}
	var b visitBody
	if !decode(w, r, &b) {
		return
	}
	u, err := b.update()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	userID, _ := auth.UserID(r.Context())
	v, err := h.svc.UpdateVisit(r.Context(), userID, petParam(r), visitID, u)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, visitToAPI(v))
}

func (h *Handler) deleteVisit(w http.ResponseWriter, r *http.Request) {
	visitID, ok := idParam(w, r, "visitId")
	if !ok {
		return
	}
	if err := h.svc.DeleteVisit(r.Context(), petParam(r), visitID); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) createTreatment(w http.ResponseWriter, r *http.Request) {
	visitID, ok := idParam(w, r, "visitId")
	if !ok {
		return
	}
	var b treatmentBody
	if !decode(w, r, &b) {
		return
	}
	u, err := b.update()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	userID, _ := auth.UserID(r.Context())
	t, err := h.svc.CreateTreatment(r.Context(), userID, petParam(r), visitID, u)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, treatmentToAPI(t))
}

func (h *Handler) getTreatment(w http.ResponseWriter, r *http.Request) {
	visitID, ok := idParam(w, r, "visitId")
	if !ok {
		return
	}
	id, ok := idParam(w, r, "treatmentId")
	if !ok {
		return
	}
	t, err := h.svc.GetTreatment(r.Context(), petParam(r), visitID, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, treatmentToAPI(t))
}

func (h *Handler) listTreatments(w http.ResponseWriter, r *http.Request) {
	visitID, ok := idParam(w, r, "visitId")
	if !ok {
		return
	}
	limit, after, ok := pageParams(w, r)
	if !ok {
		return
	}
	items, next, err := h.svc.ListTreatments(r.Context(), petParam(r), visitID, after, limit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := apigen.TreatmentList{Items: make([]apigen.Treatment, len(items)), Page: pageInfo(limit, next)}
	for i, t := range items {
		out.Items[i] = treatmentToAPI(t)
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) updateTreatment(w http.ResponseWriter, r *http.Request) {
	visitID, ok := idParam(w, r, "visitId")
	if !ok {
		return
	}
	id, ok := idParam(w, r, "treatmentId")
	if !ok {
		return
	}
	var b treatmentBody
	if !decode(w, r, &b) {
		return
	}
	u, err := b.update()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	userID, _ := auth.UserID(r.Context())
	t, err := h.svc.UpdateTreatment(r.Context(), userID, petParam(r), visitID, id, u)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, treatmentToAPI(t))
}

func (h *Handler) deleteTreatment(w http.ResponseWriter, r *http.Request) {
	visitID, ok := idParam(w, r, "visitId")
	if !ok {
		return
	}
	id, ok := idParam(w, r, "treatmentId")
	if !ok {
		return
	}
	if err := h.svc.DeleteTreatment(r.Context(), petParam(r), visitID, id); err != nil {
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

// idParam reads a path ID. A malformed ID can match nothing, so it is a 404 like any unknown ID.
func idParam(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, name))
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

func pageInfo(limit int, next *Cursor) apigen.PageInfo {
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

func date(t time.Time) openapi_types.Date { return openapi_types.Date{Time: t} }

func optDate(t *time.Time) *openapi_types.Date {
	if t == nil {
		return nil
	}
	d := date(*t)
	return &d
}

func visitToAPI(v Visit) apigen.Visit {
	return apigen.Visit{
		Id: v.ID, PetId: v.PetID, VisitedOn: date(v.VisitedOn), ClinicId: v.ClinicID, VetId: v.VetID, Reason: v.Reason,
		Type: apigen.VisitType(v.Type), Diagnosis: v.Diagnosis, Notes: v.Notes, CostMinor: v.CostMinor, CostCurrency: v.CostCurrency,
		FollowUpOn: optDate(v.FollowUpOn), CreatedBy: v.CreatedBy, UpdatedBy: v.UpdatedBy,
		CreatedAt: v.CreatedAt.UTC(), UpdatedAt: v.UpdatedAt.UTC(),
	}
}

func treatmentToAPI(t Treatment) apigen.Treatment {
	return apigen.Treatment{
		Id: t.ID, VisitId: t.VisitID, Medication: t.Medication, Dosage: t.Dosage, Frequency: t.Frequency,
		StartOn: optDate(t.StartOn), EndOn: optDate(t.EndOn), Instructions: t.Instructions,
		CreatedBy: t.CreatedBy, UpdatedBy: t.UpdatedBy, CreatedAt: t.CreatedAt.UTC(), UpdatedAt: t.UpdatedAt.UTC(),
	}
}

func encodeCursor(c Cursor) string {
	raw := c.T.UTC().Format(time.RFC3339Nano) + "|" + c.ID.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeCursor(s string) (Cursor, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Cursor{}, false
	}
	ts, id, ok := strings.Cut(string(raw), "|")
	if !ok {
		return Cursor{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return Cursor{}, false
	}
	u, err := uuid.Parse(id)
	if err != nil {
		return Cursor{}, false
	}
	return Cursor{T: t, ID: u}, true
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
