// Package visits holds a pet's vet visits and the treatments prescribed at them (BR-15 to BR-17).
// Role checks happen before the service is called, through pets.RequirePet on every route (ADR-009): reads need
// any membership, writes need owner or editor.
package visits

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// ErrNotFound means the record does not exist for this pet.
var ErrNotFound = errors.New("visits: not found")

// FieldError describes one invalid input field.
type FieldError struct{ Field, Message string }

// ValidationError lists the invalid fields of a request.
type ValidationError struct{ Fields []FieldError }

func (e *ValidationError) Error() string { return "visits: invalid input" }

// Visit types (BR-15).
var visitTypes = map[string]bool{"check-up": true, "illness": true, "injury": true, "surgery": true, "dental": true, "emergency": true}

var currencyRE = regexp.MustCompile(`^[A-Z]{3}$`)

// Opt is an optional JSON field: Set tells "sent" apart from "omitted"; a nil Val with Set means null.
type Opt[T any] struct {
	Set bool
	Val *T
}

// Visit is a logged vet visit.
type Visit struct {
	ID           uuid.UUID
	PetID        uuid.UUID
	VisitedOn    time.Time
	ClinicID     *uuid.UUID
	VetID        *uuid.UUID
	Reason       string
	Type         string
	Diagnosis    string
	Notes        string
	CostMinor    *int64
	CostCurrency *string
	FollowUpOn   *time.Time
	CreatedBy    uuid.UUID
	UpdatedBy    uuid.UUID
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// VisitFields are the editable visit fields.
type VisitFields struct {
	VisitedOn    time.Time
	ClinicID     *uuid.UUID
	VetID        *uuid.UUID
	Reason       string
	Type         string
	Diagnosis    string
	Notes        string
	CostMinor    *int64
	CostCurrency *string
	FollowUpOn   *time.Time
}

// VisitUpdate is a partial change (or the input of a create): omitted fields stay as they are.
type VisitUpdate struct {
	VisitedOn    *time.Time
	ClinicID     Opt[uuid.UUID]
	VetID        Opt[uuid.UUID]
	Reason       *string
	Type         *string
	Diagnosis    *string
	Notes        *string
	CostMinor    Opt[int64]
	CostCurrency Opt[string]
	FollowUpOn   Opt[time.Time]
}

// Treatment is a medication prescribed at a visit.
type Treatment struct {
	ID           uuid.UUID
	VisitID      uuid.UUID
	Medication   string
	Dosage       string
	Frequency    string
	StartOn      *time.Time
	EndOn        *time.Time
	Instructions string
	CreatedBy    uuid.UUID
	UpdatedBy    uuid.UUID
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// TreatmentFields are the editable treatment fields.
type TreatmentFields struct {
	Medication   string
	Dosage       string
	Frequency    string
	StartOn      *time.Time
	EndOn        *time.Time
	Instructions string
}

// TreatmentUpdate is a partial change (or the input of a create): omitted fields stay as they are.
type TreatmentUpdate struct {
	Medication   *string
	Dosage       *string
	Frequency    *string
	StartOn      Opt[time.Time]
	EndOn        Opt[time.Time]
	Instructions *string
}

// Cursor is the keyset position of a list page: the sort time (visit date or creation time) and the ID.
type Cursor struct {
	T  time.Time
	ID uuid.UUID
}

// Store is the persistence the service needs. Visits are scoped to the pet and treatments to the visit;
// ErrNotFound means "no such record there".
type Store interface {
	CreateVisit(ctx context.Context, userID, petID uuid.UUID, f VisitFields) (Visit, error)
	GetVisit(ctx context.Context, petID, id uuid.UUID) (Visit, error)
	ListVisits(ctx context.Context, petID uuid.UUID, after *Cursor, limit int) ([]Visit, error)
	UpdateVisit(ctx context.Context, userID, petID, id uuid.UUID, f VisitFields) (Visit, error)
	DeleteVisit(ctx context.Context, petID, id uuid.UUID) error

	// OwnsClinic reports whether the clinic is one of userID's saved clinics (BR-14).
	OwnsClinic(ctx context.Context, userID, clinicID uuid.UUID) (bool, error)
	// VetClinic returns the clinic of one of userID's saved vets; ok is false for an unknown or foreign vet.
	VetClinic(ctx context.Context, userID, vetID uuid.UUID) (clinicID uuid.UUID, ok bool, err error)

	CreateTreatment(ctx context.Context, userID, visitID uuid.UUID, f TreatmentFields) (Treatment, error)
	GetTreatment(ctx context.Context, visitID, id uuid.UUID) (Treatment, error)
	ListTreatments(ctx context.Context, visitID uuid.UUID, after *Cursor, limit int) ([]Treatment, error)
	UpdateTreatment(ctx context.Context, userID, visitID, id uuid.UUID, f TreatmentFields) (Treatment, error)
	DeleteTreatment(ctx context.Context, visitID, id uuid.UUID) error
}

// Service implements the visit and treatment use cases.
type Service struct{ store Store }

// NewService returns a service on top of store.
func NewService(store Store) *Service { return &Service{store: store} }

// CreateVisit logs a visit for the pet.
func (s *Service) CreateVisit(ctx context.Context, userID, petID uuid.UUID, u VisitUpdate) (Visit, error) {
	f := VisitFields{}
	f.apply(u)
	if err := s.validateVisit(ctx, userID, f, VisitFields{}, true); err != nil {
		return Visit{}, err
	}
	return s.store.CreateVisit(ctx, userID, petID, f)
}

// GetVisit returns one visit of the pet.
func (s *Service) GetVisit(ctx context.Context, petID, id uuid.UUID) (Visit, error) {
	return s.store.GetVisit(ctx, petID, id)
}

// ListVisits returns the pet's visits, newest first, and the next cursor (nil on the last page).
func (s *Service) ListVisits(ctx context.Context, petID uuid.UUID, after *Cursor, limit int) ([]Visit, *Cursor, error) {
	items, err := s.store.ListVisits(ctx, petID, after, limit+1)
	if err != nil {
		return nil, nil, err
	}
	var next *Cursor
	if len(items) > limit {
		items = items[:limit]
		last := items[limit-1]
		next = &Cursor{T: last.VisitedOn, ID: last.ID}
	}
	return items, next, nil
}

// UpdateVisit changes a visit.
func (s *Service) UpdateVisit(ctx context.Context, userID, petID, id uuid.UUID, u VisitUpdate) (Visit, error) {
	v, err := s.store.GetVisit(ctx, petID, id)
	if err != nil {
		return Visit{}, err
	}
	old := VisitFields{
		VisitedOn: v.VisitedOn, ClinicID: v.ClinicID, VetID: v.VetID, Reason: v.Reason, Type: v.Type,
		Diagnosis: v.Diagnosis, Notes: v.Notes, CostMinor: v.CostMinor, CostCurrency: v.CostCurrency, FollowUpOn: v.FollowUpOn,
	}
	f := old
	f.apply(u)
	if err := s.validateVisit(ctx, userID, f, old, false); err != nil {
		return Visit{}, err
	}
	return s.store.UpdateVisit(ctx, userID, petID, id, f)
}

// DeleteVisit hard deletes a visit and its treatments (BR-13).
func (s *Service) DeleteVisit(ctx context.Context, petID, id uuid.UUID) error {
	return s.store.DeleteVisit(ctx, petID, id)
}

// CreateTreatment adds a treatment to a visit of the pet.
func (s *Service) CreateTreatment(ctx context.Context, userID, petID, visitID uuid.UUID, u TreatmentUpdate) (Treatment, error) {
	if _, err := s.store.GetVisit(ctx, petID, visitID); err != nil {
		return Treatment{}, err
	}
	f := TreatmentFields{}
	f.apply(u)
	if err := f.validate(); err != nil {
		return Treatment{}, err
	}
	return s.store.CreateTreatment(ctx, userID, visitID, f)
}

// GetTreatment returns one treatment of a visit of the pet.
func (s *Service) GetTreatment(ctx context.Context, petID, visitID, id uuid.UUID) (Treatment, error) {
	if _, err := s.store.GetVisit(ctx, petID, visitID); err != nil {
		return Treatment{}, err
	}
	return s.store.GetTreatment(ctx, visitID, id)
}

// ListTreatments returns a visit's treatments, oldest first, and the next cursor (nil on the last page).
func (s *Service) ListTreatments(ctx context.Context, petID, visitID uuid.UUID, after *Cursor, limit int) ([]Treatment, *Cursor, error) {
	if _, err := s.store.GetVisit(ctx, petID, visitID); err != nil {
		return nil, nil, err
	}
	items, err := s.store.ListTreatments(ctx, visitID, after, limit+1)
	if err != nil {
		return nil, nil, err
	}
	var next *Cursor
	if len(items) > limit {
		items = items[:limit]
		last := items[limit-1]
		next = &Cursor{T: last.CreatedAt, ID: last.ID}
	}
	return items, next, nil
}

// UpdateTreatment changes a treatment.
func (s *Service) UpdateTreatment(ctx context.Context, userID, petID, visitID, id uuid.UUID, u TreatmentUpdate) (Treatment, error) {
	if _, err := s.store.GetVisit(ctx, petID, visitID); err != nil {
		return Treatment{}, err
	}
	t, err := s.store.GetTreatment(ctx, visitID, id)
	if err != nil {
		return Treatment{}, err
	}
	f := TreatmentFields{
		Medication: t.Medication, Dosage: t.Dosage, Frequency: t.Frequency, StartOn: t.StartOn, EndOn: t.EndOn, Instructions: t.Instructions,
	}
	f.apply(u)
	if err := f.validate(); err != nil {
		return Treatment{}, err
	}
	return s.store.UpdateTreatment(ctx, userID, visitID, id, f)
}

// DeleteTreatment hard deletes a treatment.
func (s *Service) DeleteTreatment(ctx context.Context, petID, visitID, id uuid.UUID) error {
	if _, err := s.store.GetVisit(ctx, petID, visitID); err != nil {
		return err
	}
	return s.store.DeleteTreatment(ctx, visitID, id)
}

func setOpt[T any](dst **T, o Opt[T]) {
	if o.Set {
		*dst = o.Val
	}
}

func setText(dst *string, src *string) {
	if src != nil {
		*dst = strings.TrimSpace(*src)
	}
}

func (f *VisitFields) apply(u VisitUpdate) {
	if u.VisitedOn != nil {
		f.VisitedOn = *u.VisitedOn
	}
	setOpt(&f.ClinicID, u.ClinicID)
	setOpt(&f.VetID, u.VetID)
	setText(&f.Reason, u.Reason)
	setText(&f.Type, u.Type)
	setText(&f.Diagnosis, u.Diagnosis)
	setText(&f.Notes, u.Notes)
	setOpt(&f.CostMinor, u.CostMinor)
	setOpt(&f.CostCurrency, u.CostCurrency)
	if f.CostCurrency != nil {
		c := strings.ToUpper(strings.TrimSpace(*f.CostCurrency))
		f.CostCurrency = &c
	}
	setOpt(&f.FollowUpOn, u.FollowUpOn)
}

func (f *TreatmentFields) apply(u TreatmentUpdate) {
	setText(&f.Medication, u.Medication)
	setText(&f.Dosage, u.Dosage)
	setText(&f.Frequency, u.Frequency)
	setOpt(&f.StartOn, u.StartOn)
	setOpt(&f.EndOn, u.EndOn)
	setText(&f.Instructions, u.Instructions)
}

type checker struct{ errs []FieldError }

func (c *checker) add(field, msg string) { c.errs = append(c.errs, FieldError{field, msg}) }

func (c *checker) text(field, value string, required bool, limit int) {
	switch {
	case required && value == "":
		c.add(field, "is required")
	case utf8.RuneCountInString(value) > limit:
		c.add(field, "is too long")
	}
}

func (c *checker) result() error {
	if len(c.errs) > 0 {
		return &ValidationError{Fields: c.errs}
	}
	return nil
}

// validateVisit checks the merged fields. Clinic and vet references are checked only when they changed, so an
// editor can change other fields of a visit that points at a clinic saved by another member.
func (s *Service) validateVisit(ctx context.Context, userID uuid.UUID, f, old VisitFields, creating bool) error {
	var c checker
	if f.VisitedOn.IsZero() {
		c.add("visitedOn", "is required")
	}
	if !visitTypes[f.Type] {
		c.add("type", "must be one of check-up, illness, injury, surgery, dental, emergency")
	}
	c.text("reason", f.Reason, false, 500)
	c.text("diagnosis", f.Diagnosis, false, 2000)
	c.text("notes", f.Notes, false, 5000)
	switch {
	case f.CostMinor == nil && f.CostCurrency == nil:
	case f.CostMinor == nil:
		c.add("costMinor", "is required with costCurrency")
	case f.CostCurrency == nil:
		c.add("costCurrency", "is required with costMinor")
	default:
		if *f.CostMinor < 0 {
			c.add("costMinor", "must not be negative")
		}
		if !currencyRE.MatchString(*f.CostCurrency) {
			c.add("costCurrency", "must be a three-letter ISO 4217 code like EUR")
		}
	}
	if f.FollowUpOn != nil && !f.VisitedOn.IsZero() && f.FollowUpOn.Before(f.VisitedOn) {
		c.add("followUpOn", "cannot be before visitedOn")
	}

	clinicChanged := f.ClinicID != nil && (creating || !sameID(f.ClinicID, old.ClinicID))
	vetChanged := f.VetID != nil && (creating || !sameID(f.VetID, old.VetID))
	if clinicChanged {
		ok, err := s.store.OwnsClinic(ctx, userID, *f.ClinicID)
		if err != nil {
			return err
		}
		if !ok {
			c.add("clinicId", "is not one of your saved clinics")
		}
	}
	if f.VetID != nil && (vetChanged || (clinicChanged && f.ClinicID != nil)) {
		clinicID, ok, err := s.store.VetClinic(ctx, userID, *f.VetID)
		if err != nil {
			return err
		}
		switch {
		case !ok && vetChanged:
			c.add("vetId", "is not one of your saved vets")
		case !ok:
			c.add("vetId", "does not belong to the clinic")
		case f.ClinicID != nil && clinicID != *f.ClinicID:
			c.add("vetId", "does not belong to the clinic")
		}
	}
	return c.result()
}

func sameID(a, b *uuid.UUID) bool {
	return a != nil && b != nil && *a == *b
}

func (f TreatmentFields) validate() error {
	var c checker
	c.text("medication", f.Medication, true, 200)
	c.text("dosage", f.Dosage, false, 200)
	c.text("frequency", f.Frequency, false, 200)
	c.text("instructions", f.Instructions, false, 2000)
	if f.StartOn != nil && f.EndOn != nil && f.EndOn.Before(*f.StartOn) {
		c.add("endOn", "cannot be before startOn")
	}
	return c.result()
}
