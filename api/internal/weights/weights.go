// Package weights holds a pet's weight entries (BR-20): integer grams, recorded at a visit or on their own.
// Role checks happen before the service is called, through pets.RequirePet on every route (ADR-009): reads need
// any membership, writes need owner or editor.
package weights

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/labajkrystian/pet-in-vet/api/internal/apigen"
	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
	"github.com/labajkrystian/pet-in-vet/api/internal/pets"
	"github.com/labajkrystian/pet-in-vet/api/internal/problem"
	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
)

const (
	// MaxGrams is the largest accepted weight: 500 kg.
	MaxGrams            = 500_000
	maxRequestBodyBytes = 1 << 20
	defaultLimit        = 20
	maxLimit            = 100
	dateLayout          = "2006-01-02"
)

// ErrNotFound means the entry does not exist for this pet.
var ErrNotFound = errors.New("weights: not found")

// ValidationError lists invalid fields.
type ValidationError struct{ Fields []problem.FieldError }

func (e *ValidationError) Error() string { return "weights: invalid input" }

// Entry is one weight measurement.
type Entry struct {
	ID          uuid.UUID
	PetID       uuid.UUID
	VisitID     *uuid.UUID
	MeasuredOn  time.Time
	WeightGrams int32
	CreatedBy   uuid.UUID
	UpdatedBy   uuid.UUID
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Fields are the editable fields of an entry.
type Fields struct {
	VisitID     *uuid.UUID
	MeasuredOn  time.Time
	WeightGrams int32
}

// Opt is an optional JSON field: Set tells "sent" from "omitted"; Set with a nil Val means null.
type Opt[T any] struct {
	Set bool
	Val *T
}

// UnmarshalJSON records that the field was sent.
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

// Update is a partial change (or the input of a create).
type Update struct {
	MeasuredOn  *time.Time
	WeightGrams *int64
	VisitID     Opt[uuid.UUID]
}

// Cursor is the keyset position after the last item of a page.
type Cursor struct {
	On time.Time
	ID uuid.UUID
}

// Store is the persistence the service needs, scoped to the pet.
type Store interface {
	Create(ctx context.Context, userID, petID uuid.UUID, f Fields) (Entry, error)
	Get(ctx context.Context, petID, id uuid.UUID) (Entry, error)
	List(ctx context.Context, petID uuid.UUID, after *Cursor, limit int) ([]Entry, error)
	Update(ctx context.Context, userID, petID, id uuid.UUID, f Fields) (Entry, error)
	Delete(ctx context.Context, petID, id uuid.UUID) error
	// VisitInPet reports whether the visit belongs to the pet.
	VisitInPet(ctx context.Context, petID, visitID uuid.UUID) (bool, error)
}

// Service implements the weight use cases.
type Service struct{ store Store }

// NewService returns a service on store.
func NewService(store Store) *Service { return &Service{store: store} }

func (s *Service) validate(ctx context.Context, petID uuid.UUID, f Fields, old *Fields) error {
	var errs []problem.FieldError
	if f.WeightGrams < 1 || f.WeightGrams > MaxGrams {
		errs = append(errs, problem.FieldError{Field: "weightGrams", Message: fmt.Sprintf("must be a whole number of grams from 1 to %d", MaxGrams)})
	}
	if f.MeasuredOn.IsZero() {
		errs = append(errs, problem.FieldError{Field: "measuredOn", Message: "is required"})
	}
	// An unchanged link is not checked again: the visit may be gone only by being unlinked (SET NULL).
	changed := f.VisitID != nil && (old == nil || old.VisitID == nil || *old.VisitID != *f.VisitID)
	if changed {
		ok, err := s.store.VisitInPet(ctx, petID, *f.VisitID)
		if err != nil {
			return err
		}
		if !ok {
			errs = append(errs, problem.FieldError{Field: "visitId", Message: "must be a visit of this pet"})
		}
	}
	if len(errs) > 0 {
		return &ValidationError{Fields: errs}
	}
	return nil
}

func apply(f *Fields, u Update) error {
	var errs []problem.FieldError
	if u.MeasuredOn != nil {
		f.MeasuredOn = *u.MeasuredOn
	}
	if u.WeightGrams != nil {
		if *u.WeightGrams < 1 || *u.WeightGrams > MaxGrams {
			errs = append(errs, problem.FieldError{Field: "weightGrams", Message: fmt.Sprintf("must be a whole number of grams from 1 to %d", MaxGrams)})
		} else {
			f.WeightGrams = int32(*u.WeightGrams) //nolint:gosec // range checked above
		}
	}
	if u.VisitID.Set {
		f.VisitID = u.VisitID.Val
	}
	if len(errs) > 0 {
		return &ValidationError{Fields: errs}
	}
	return nil
}

// Create records a weight.
func (s *Service) Create(ctx context.Context, userID, petID uuid.UUID, u Update) (Entry, error) {
	var f Fields
	if err := apply(&f, u); err != nil {
		return Entry{}, err
	}
	if err := s.validate(ctx, petID, f, nil); err != nil {
		return Entry{}, err
	}
	return s.store.Create(ctx, userID, petID, f)
}

// Get returns one entry of the pet.
func (s *Service) Get(ctx context.Context, petID, id uuid.UUID) (Entry, error) {
	return s.store.Get(ctx, petID, id)
}

// List returns the pet's entries, newest first, and the next cursor (nil on the last page).
func (s *Service) List(ctx context.Context, petID uuid.UUID, after *Cursor, limit int) ([]Entry, *Cursor, error) {
	items, err := s.store.List(ctx, petID, after, limit+1)
	if err != nil {
		return nil, nil, err
	}
	var next *Cursor
	if len(items) > limit {
		items = items[:limit]
		last := items[limit-1]
		next = &Cursor{On: last.MeasuredOn, ID: last.ID}
	}
	return items, next, nil
}

// Update changes an entry.
func (s *Service) Update(ctx context.Context, userID, petID, id uuid.UUID, u Update) (Entry, error) {
	e, err := s.store.Get(ctx, petID, id)
	if err != nil {
		return Entry{}, err
	}
	old := Fields{VisitID: e.VisitID, MeasuredOn: e.MeasuredOn, WeightGrams: e.WeightGrams}
	f := old
	if err := apply(&f, u); err != nil {
		return Entry{}, err
	}
	if err := s.validate(ctx, petID, f, &old); err != nil {
		return Entry{}, err
	}
	return s.store.Update(ctx, userID, petID, id, f)
}

// Delete hard deletes an entry (BR-13).
func (s *Service) Delete(ctx context.Context, petID, id uuid.UUID) error {
	return s.store.Delete(ctx, petID, id)
}

// PgStore is the PostgreSQL Store.
type PgStore struct{ q *repository.Queries }

// NewPgStore returns a store on pool.
func NewPgStore(pool *pgxpool.Pool) *PgStore { return &PgStore{q: repository.New(pool)} }

var _ Store = (*PgStore)(nil)

func mapErr(op string, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return fmt.Errorf("weights: %s: %w", op, err)
}

func fromRow(r repository.WeightEntry) Entry {
	return Entry{
		ID: r.ID, PetID: r.PetID, VisitID: r.VisitID, MeasuredOn: r.MeasuredOn, WeightGrams: r.WeightGrams,
		CreatedBy: r.CreatedBy, UpdatedBy: r.UpdatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// Create inserts an entry.
func (s *PgStore) Create(ctx context.Context, userID, petID uuid.UUID, f Fields) (Entry, error) {
	row, err := s.q.InsertWeightEntry(ctx, repository.InsertWeightEntryParams{
		PetID: petID, VisitID: f.VisitID, MeasuredOn: f.MeasuredOn, WeightGrams: f.WeightGrams, UserID: userID,
	})
	if err != nil {
		return Entry{}, mapErr("insert", err)
	}
	return fromRow(row), nil
}

// Get returns the entry if it belongs to the pet.
func (s *PgStore) Get(ctx context.Context, petID, id uuid.UUID) (Entry, error) {
	row, err := s.q.GetWeightEntryForPet(ctx, repository.GetWeightEntryForPetParams{ID: id, PetID: petID})
	if err != nil {
		return Entry{}, mapErr("get", err)
	}
	return fromRow(row), nil
}

// List lists the pet's entries, newest first.
func (s *PgStore) List(ctx context.Context, petID uuid.UUID, after *Cursor, limit int) ([]Entry, error) {
	arg := repository.ListWeightEntriesForPetParams{PetID: petID, RowLimit: int32(limit)} //nolint:gosec // capped by the handler
	if after != nil {
		arg.AfterMeasuredOn = &after.On
		arg.AfterID = &after.ID
	}
	rows, err := s.q.ListWeightEntriesForPet(ctx, arg)
	if err != nil {
		return nil, mapErr("list", err)
	}
	out := make([]Entry, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r)
	}
	return out, nil
}

// Update writes the editable fields.
func (s *PgStore) Update(ctx context.Context, userID, petID, id uuid.UUID, f Fields) (Entry, error) {
	row, err := s.q.UpdateWeightEntry(ctx, repository.UpdateWeightEntryParams{
		ID: id, PetID: petID, VisitID: f.VisitID, MeasuredOn: f.MeasuredOn, WeightGrams: f.WeightGrams, UserID: userID,
	})
	if err != nil {
		return Entry{}, mapErr("update", err)
	}
	return fromRow(row), nil
}

// Delete removes the entry.
func (s *PgStore) Delete(ctx context.Context, petID, id uuid.UUID) error {
	n, err := s.q.DeleteWeightEntry(ctx, repository.DeleteWeightEntryParams{ID: id, PetID: petID})
	if err != nil {
		return mapErr("delete", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// VisitInPet reports whether the visit belongs to the pet.
func (s *PgStore) VisitInPet(ctx context.Context, petID, visitID uuid.UUID) (bool, error) {
	_, err := s.q.GetVisitForPet(ctx, repository.GetVisitForPetParams{ID: visitID, PetID: petID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapErr("get visit", err)
	}
	return true, nil
}

// Handler serves the /api/v1/pets/{petId}/weights endpoints.
type Handler struct {
	svc    *Service
	authz  pets.Authorizer
	tokens *auth.Tokens
}

// NewHandler returns the HTTP handler.
func NewHandler(svc *Service, authz pets.Authorizer, tokens *auth.Tokens) *Handler {
	return &Handler{svc: svc, authz: authz, tokens: tokens}
}

// Routes mounts the endpoints: any member reads, owners and editors write, non-members get 404.
func (h *Handler) Routes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(auth.Middleware(h.tokens))
		read := pets.RequirePet(h.authz, pets.PermRead)
		write := pets.RequirePet(h.authz, pets.PermWrite)
		const base = "/api/v1/pets/{petId}/weights"
		r.With(read).Get(base, h.list)
		r.With(write).Post(base, h.create)
		r.With(read).Get(base+"/{weightId}", h.get)
		r.With(write).Patch(base+"/{weightId}", h.update)
		r.With(write).Delete(base+"/{weightId}", h.delete)
	})
}

type body struct {
	MeasuredOn  *string        `json:"measuredOn"`
	WeightGrams *json.Number   `json:"weightGrams"`
	VisitID     Opt[uuid.UUID] `json:"visitId"`
}

func (b body) update() (Update, error) {
	var errs []problem.FieldError
	u := Update{VisitID: b.VisitID}
	if b.MeasuredOn != nil {
		d, err := time.Parse(dateLayout, *b.MeasuredOn)
		if err != nil {
			errs = append(errs, problem.FieldError{Field: "measuredOn", Message: "must be a date like 2024-05-17"})
		} else {
			u.MeasuredOn = &d
		}
	}
	if b.WeightGrams != nil {
		// Only whole grams: a fraction such as 4200.5 is rejected, never rounded (BR-20).
		n, err := strconv.ParseInt(b.WeightGrams.String(), 10, 64)
		if err != nil {
			errs = append(errs, problem.FieldError{Field: "weightGrams", Message: "must be a whole number of grams"})
		} else {
			u.WeightGrams = &n
		}
	}
	if len(errs) > 0 {
		return u, &ValidationError{Fields: errs}
	}
	return u, nil
}

func petParam(r *http.Request) uuid.UUID {
	id, _ := uuid.Parse(chi.URLParam(r, "petId"))
	return id
}

func idParam(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "weightId"))
	if err != nil {
		problem.NotFound(w, r)
		return uuid.Nil, false
	}
	return id, true
}

func decode(w http.ResponseWriter, r *http.Request) (Update, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	var b body
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		problem.Write(w, problem.New(http.StatusBadRequest, "The request body is not valid JSON."))
		return Update{}, false
	}
	u, err := b.update()
	if err != nil {
		fail(w, r, err)
		return Update{}, false
	}
	return u, true
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	var verr *ValidationError
	switch {
	case errors.As(err, &verr):
		problem.Write(w, problem.Validation(verr.Fields...))
	case errors.Is(err, ErrNotFound):
		problem.NotFound(w, r)
	default:
		problem.Internal(w, r, err)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func toAPI(e Entry) apigen.WeightEntry {
	return apigen.WeightEntry{
		Id: e.ID, PetId: e.PetID, VisitId: e.VisitID, MeasuredOn: openapi_types.Date{Time: e.MeasuredOn}, WeightGrams: e.WeightGrams,
		CreatedBy: e.CreatedBy, UpdatedBy: e.UpdatedBy, CreatedAt: e.CreatedAt.UTC(), UpdatedAt: e.UpdatedAt.UTC(),
	}
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	u, ok := decode(w, r)
	if !ok {
		return
	}
	userID, _ := auth.UserID(r.Context())
	e, err := h.svc.Create(r.Context(), userID, petParam(r), u)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toAPI(e))
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	e, err := h.svc.Get(r.Context(), petParam(r), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAPI(e))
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
	var after *Cursor
	if v := q.Get("cursor"); v != "" {
		c, ok := decodeCursor(v)
		if !ok {
			problem.Write(w, problem.New(http.StatusBadRequest, "The cursor is invalid."))
			return
		}
		after = &c
	}
	items, next, err := h.svc.List(r.Context(), petParam(r), after, limit)
	if err != nil {
		fail(w, r, err)
		return
	}
	out := apigen.WeightEntryList{Items: make([]apigen.WeightEntry, len(items)), Page: apigen.PageInfo{Limit: int32(limit)}} //nolint:gosec // limit <= 100
	if next != nil {
		c := encodeCursor(*next)
		out.Page.NextCursor = &c
	}
	for i, e := range items {
		out.Items[i] = toAPI(e)
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	u, ok := decode(w, r)
	if !ok {
		return
	}
	userID, _ := auth.UserID(r.Context())
	e, err := h.svc.Update(r.Context(), userID, petParam(r), id, u)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAPI(e))
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if err := h.svc.Delete(r.Context(), petParam(r), id); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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
