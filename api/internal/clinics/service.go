// Package clinics holds the user's saved clinics and vets (BR-14). Both are owned by the user who created
// them; other users get 404 for them, like any unknown ID.
package clinics

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// ErrNotFound means the record does not exist or belongs to another user.
var ErrNotFound = errors.New("clinics: not found")

// FieldError describes one invalid input field.
type FieldError struct{ Field, Message string }

// ValidationError lists the invalid fields of a request.
type ValidationError struct{ Fields []FieldError }

func (e *ValidationError) Error() string { return "clinics: invalid input" }

// Clinic is a saved clinic.
type Clinic struct {
	ID        uuid.UUID
	Name      string
	Address   string
	Phone     string
	Email     string
	CreatedBy uuid.UUID
	UpdatedBy uuid.UUID
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Vet is a saved vet. It belongs to one clinic.
type Vet struct {
	ID        uuid.UUID
	ClinicID  uuid.UUID
	Name      string
	Phone     string
	Email     string
	CreatedBy uuid.UUID
	UpdatedBy uuid.UUID
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ClinicFields are the editable clinic fields.
type ClinicFields struct{ Name, Address, Phone, Email string }

// ClinicUpdate is a partial change: nil fields stay as they are.
type ClinicUpdate struct{ Name, Address, Phone, Email *string }

// VetFields are the editable vet fields.
type VetFields struct{ Name, Phone, Email string }

// VetUpdate is a partial change: nil fields stay as they are.
type VetUpdate struct{ Name, Phone, Email *string }

// PageCursor is the keyset position of a list page.
type PageCursor struct {
	CreatedAt time.Time
	ID        uuid.UUID
}

// Store is the persistence the service needs. Every method is scoped to the owner; ErrNotFound means
// "no such record for this user".
type Store interface {
	CreateClinic(ctx context.Context, userID uuid.UUID, f ClinicFields) (Clinic, error)
	GetClinic(ctx context.Context, userID, id uuid.UUID) (Clinic, error)
	ListClinics(ctx context.Context, userID uuid.UUID, after *PageCursor, limit int) ([]Clinic, error)
	UpdateClinic(ctx context.Context, userID, id uuid.UUID, f ClinicFields) (Clinic, error)
	DeleteClinic(ctx context.Context, userID, id uuid.UUID) error

	CreateVet(ctx context.Context, userID, clinicID uuid.UUID, f VetFields) (Vet, error)
	GetVet(ctx context.Context, userID, id uuid.UUID) (Vet, error)
	// ListVets lists the user's vets, optionally only those of clinicID.
	ListVets(ctx context.Context, userID uuid.UUID, clinicID *uuid.UUID, after *PageCursor, limit int) ([]Vet, error)
	UpdateVet(ctx context.Context, userID, id uuid.UUID, f VetFields) (Vet, error)
	DeleteVet(ctx context.Context, userID, id uuid.UUID) error
}

// Service implements the clinic and vet use cases.
type Service struct{ store Store }

// NewService returns a service on top of store.
func NewService(store Store) *Service { return &Service{store: store} }

// CreateClinic saves a clinic for userID.
func (s *Service) CreateClinic(ctx context.Context, userID uuid.UUID, f ClinicFields) (Clinic, error) {
	f.Name, f.Address, f.Phone, f.Email = strings.TrimSpace(f.Name), strings.TrimSpace(f.Address), strings.TrimSpace(f.Phone), strings.TrimSpace(f.Email)
	if err := f.validate(); err != nil {
		return Clinic{}, err
	}
	return s.store.CreateClinic(ctx, userID, f)
}

// GetClinic returns one of the caller's clinics.
func (s *Service) GetClinic(ctx context.Context, userID, id uuid.UUID) (Clinic, error) {
	return s.store.GetClinic(ctx, userID, id)
}

// ListClinics returns the caller's clinics, newest first, and the next cursor (nil on the last page).
func (s *Service) ListClinics(ctx context.Context, userID uuid.UUID, after *PageCursor, limit int) ([]Clinic, *PageCursor, error) {
	items, err := s.store.ListClinics(ctx, userID, after, limit+1)
	if err != nil {
		return nil, nil, err
	}
	var next *PageCursor
	if len(items) > limit {
		items = items[:limit]
		next = &PageCursor{CreatedAt: items[limit-1].CreatedAt, ID: items[limit-1].ID}
	}
	return items, next, nil
}

// UpdateClinic changes one of the caller's clinics.
func (s *Service) UpdateClinic(ctx context.Context, userID, id uuid.UUID, u ClinicUpdate) (Clinic, error) {
	c, err := s.store.GetClinic(ctx, userID, id)
	if err != nil {
		return Clinic{}, err
	}
	f := ClinicFields{Name: c.Name, Address: c.Address, Phone: c.Phone, Email: c.Email}
	apply(&f.Name, u.Name)
	apply(&f.Address, u.Address)
	apply(&f.Phone, u.Phone)
	apply(&f.Email, u.Email)
	if err := f.validate(); err != nil {
		return Clinic{}, err
	}
	return s.store.UpdateClinic(ctx, userID, id, f)
}

// DeleteClinic hard deletes a clinic and its vets (BR-13).
func (s *Service) DeleteClinic(ctx context.Context, userID, id uuid.UUID) error {
	return s.store.DeleteClinic(ctx, userID, id)
}

// CreateVet saves a vet at one of the caller's clinics.
func (s *Service) CreateVet(ctx context.Context, userID, clinicID uuid.UUID, f VetFields) (Vet, error) {
	if _, err := s.store.GetClinic(ctx, userID, clinicID); err != nil {
		return Vet{}, err
	}
	f.Name, f.Phone, f.Email = strings.TrimSpace(f.Name), strings.TrimSpace(f.Phone), strings.TrimSpace(f.Email)
	if err := f.validate(); err != nil {
		return Vet{}, err
	}
	return s.store.CreateVet(ctx, userID, clinicID, f)
}

// GetVet returns one of the caller's vets.
func (s *Service) GetVet(ctx context.Context, userID, id uuid.UUID) (Vet, error) {
	return s.store.GetVet(ctx, userID, id)
}

// ListVets returns the caller's vets, optionally of one clinic (which must be the caller's).
func (s *Service) ListVets(ctx context.Context, userID uuid.UUID, clinicID *uuid.UUID, after *PageCursor, limit int) ([]Vet, *PageCursor, error) {
	if clinicID != nil {
		if _, err := s.store.GetClinic(ctx, userID, *clinicID); err != nil {
			return nil, nil, err
		}
	}
	items, err := s.store.ListVets(ctx, userID, clinicID, after, limit+1)
	if err != nil {
		return nil, nil, err
	}
	var next *PageCursor
	if len(items) > limit {
		items = items[:limit]
		next = &PageCursor{CreatedAt: items[limit-1].CreatedAt, ID: items[limit-1].ID}
	}
	return items, next, nil
}

// UpdateVet changes one of the caller's vets.
func (s *Service) UpdateVet(ctx context.Context, userID, id uuid.UUID, u VetUpdate) (Vet, error) {
	v, err := s.store.GetVet(ctx, userID, id)
	if err != nil {
		return Vet{}, err
	}
	f := VetFields{Name: v.Name, Phone: v.Phone, Email: v.Email}
	apply(&f.Name, u.Name)
	apply(&f.Phone, u.Phone)
	apply(&f.Email, u.Email)
	if err := f.validate(); err != nil {
		return Vet{}, err
	}
	return s.store.UpdateVet(ctx, userID, id, f)
}

// DeleteVet hard deletes a vet.
func (s *Service) DeleteVet(ctx context.Context, userID, id uuid.UUID) error {
	return s.store.DeleteVet(ctx, userID, id)
}

func apply(dst *string, src *string) {
	if src != nil {
		*dst = strings.TrimSpace(*src)
	}
}

type checker struct{ errs []FieldError }

func (c *checker) check(field, value string, required bool, limit int) {
	switch {
	case required && value == "":
		c.errs = append(c.errs, FieldError{field, "is required"})
	case utf8.RuneCountInString(value) > limit:
		c.errs = append(c.errs, FieldError{field, "is too long"})
	}
}

func (c *checker) result() error {
	if len(c.errs) > 0 {
		return &ValidationError{Fields: c.errs}
	}
	return nil
}

func (f ClinicFields) validate() error {
	var c checker
	c.check("name", f.Name, true, 200)
	c.check("address", f.Address, false, 500)
	c.check("phone", f.Phone, false, 50)
	c.check("email", f.Email, false, 254)
	return c.result()
}

func (f VetFields) validate() error {
	var c checker
	c.check("name", f.Name, true, 200)
	c.check("phone", f.Phone, false, 50)
	c.check("email", f.Email, false, 254)
	return c.result()
}
