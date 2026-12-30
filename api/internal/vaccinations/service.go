// Package vaccinations holds a pet's vaccinations (BR-19, BR-80, BR-81). Role checks happen before the service is
// called, through pets.RequirePet on every route (ADR-009): reads need any membership, writes need owner or editor.
package vaccinations

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// ErrNotFound means the record does not exist for this pet.
var ErrNotFound = errors.New("vaccinations: not found")

// FieldError describes one invalid input field.
type FieldError struct{ Field, Message string }

// ValidationError lists the invalid fields of a request.
type ValidationError struct{ Fields []FieldError }

func (e *ValidationError) Error() string { return "vaccinations: invalid input" }

// Opt is an optional JSON field: Set tells "sent" apart from "omitted"; a nil Val with Set means null.
type Opt[T any] struct {
	Set bool
	Val *T
}

// Vaccination is a recorded vaccine dose.
type Vaccination struct {
	ID          uuid.UUID
	PetID       uuid.UUID
	VisitID     *uuid.UUID
	Vaccine     string
	GivenOn     time.Time
	BatchNumber string
	NextDueOn   *time.Time
	CreatedBy   uuid.UUID
	UpdatedBy   uuid.UUID
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Fields are the editable vaccination fields.
type Fields struct {
	VisitID     *uuid.UUID
	Vaccine     string
	GivenOn     time.Time
	BatchNumber string
	NextDueOn   *time.Time
}

// Update is a partial change (or the input of a create): omitted fields stay as they are.
type Update struct {
	VisitID     Opt[uuid.UUID]
	Vaccine     *string
	GivenOn     *time.Time
	BatchNumber *string
	NextDueOn   Opt[time.Time]
}

// Cursor is the keyset position of a list page.
type Cursor struct {
	On time.Time
	ID uuid.UUID
}

// Store is the persistence the service needs, scoped to the pet.
type Store interface {
	Create(ctx context.Context, userID, petID uuid.UUID, f Fields) (Vaccination, error)
	Get(ctx context.Context, petID, id uuid.UUID) (Vaccination, error)
	List(ctx context.Context, petID uuid.UUID, after *Cursor, limit int) ([]Vaccination, error)
	Update(ctx context.Context, userID, petID, id uuid.UUID, f Fields) (Vaccination, error)
	Delete(ctx context.Context, petID, id uuid.UUID) error
	// VisitInPet reports whether the visit exists and belongs to the pet.
	VisitInPet(ctx context.Context, petID, visitID uuid.UUID) (bool, error)
}

// Service implements the vaccination use cases.
type Service struct{ store Store }

// NewService returns a service on top of store.
func NewService(store Store) *Service { return &Service{store: store} }

// Create records a vaccination for the pet.
func (s *Service) Create(ctx context.Context, userID, petID uuid.UUID, u Update) (Vaccination, error) {
	f := Fields{}
	f.apply(u)
	if err := s.validate(ctx, petID, f, nil); err != nil {
		return Vaccination{}, err
	}
	return s.store.Create(ctx, userID, petID, f)
}

// Get returns one vaccination of the pet.
func (s *Service) Get(ctx context.Context, petID, id uuid.UUID) (Vaccination, error) {
	return s.store.Get(ctx, petID, id)
}

// List returns the pet's vaccinations, newest first, and the next cursor (nil on the last page).
func (s *Service) List(ctx context.Context, petID uuid.UUID, after *Cursor, limit int) ([]Vaccination, *Cursor, error) {
	items, err := s.store.List(ctx, petID, after, limit+1)
	if err != nil {
		return nil, nil, err
	}
	var next *Cursor
	if len(items) > limit {
		items = items[:limit]
		last := items[limit-1]
		next = &Cursor{On: last.GivenOn, ID: last.ID}
	}
	return items, next, nil
}

// Update changes a vaccination.
func (s *Service) Update(ctx context.Context, userID, petID, id uuid.UUID, u Update) (Vaccination, error) {
	v, err := s.store.Get(ctx, petID, id)
	if err != nil {
		return Vaccination{}, err
	}
	f := Fields{VisitID: v.VisitID, Vaccine: v.Vaccine, GivenOn: v.GivenOn, BatchNumber: v.BatchNumber, NextDueOn: v.NextDueOn}
	f.apply(u)
	if err := s.validate(ctx, petID, f, v.VisitID); err != nil {
		return Vaccination{}, err
	}
	return s.store.Update(ctx, userID, petID, id, f)
}

// Delete hard deletes a vaccination (BR-13).
func (s *Service) Delete(ctx context.Context, petID, id uuid.UUID) error {
	return s.store.Delete(ctx, petID, id)
}

func (f *Fields) apply(u Update) {
	if u.VisitID.Set {
		f.VisitID = u.VisitID.Val
	}
	if u.Vaccine != nil {
		f.Vaccine = strings.TrimSpace(*u.Vaccine)
	}
	if u.GivenOn != nil {
		f.GivenOn = *u.GivenOn
	}
	if u.BatchNumber != nil {
		f.BatchNumber = strings.TrimSpace(*u.BatchNumber)
	}
	if u.NextDueOn.Set {
		f.NextDueOn = u.NextDueOn.Val
	}
}

// validate checks the merged fields (BR-80, BR-81). The visit link is checked only when it changed.
func (s *Service) validate(ctx context.Context, petID uuid.UUID, f Fields, oldVisit *uuid.UUID) error {
	var errs []FieldError
	switch {
	case f.Vaccine == "":
		errs = append(errs, FieldError{"vaccine", "is required"})
	case utf8.RuneCountInString(f.Vaccine) > 200:
		errs = append(errs, FieldError{"vaccine", "is too long"})
	}
	if f.GivenOn.IsZero() {
		errs = append(errs, FieldError{"givenOn", "is required"})
	}
	if utf8.RuneCountInString(f.BatchNumber) > 100 {
		errs = append(errs, FieldError{"batchNumber", "is too long"})
	}
	if f.NextDueOn != nil && !f.GivenOn.IsZero() && f.NextDueOn.Before(f.GivenOn) {
		errs = append(errs, FieldError{"nextDueOn", "cannot be before givenOn"})
	}
	if f.VisitID != nil && (oldVisit == nil || *oldVisit != *f.VisitID) {
		ok, err := s.store.VisitInPet(ctx, petID, *f.VisitID)
		if err != nil {
			return err
		}
		if !ok {
			errs = append(errs, FieldError{"visitId", "is not a visit of this pet"})
		}
	}
	if len(errs) > 0 {
		return &ValidationError{Fields: errs}
	}
	return nil
}
