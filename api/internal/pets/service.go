// Package pets holds pets and their members: the pet CRUD and the reusable role check that every
// pet-scoped route uses (ADR-008, ADR-009).
package pets

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Role is a member's role on a pet (BR-08).
type Role string

// The three roles.
const (
	RoleOwner  Role = "owner"
	RoleEditor Role = "editor"
	RoleViewer Role = "viewer"
)

// Permission is what a caller wants to do with a pet.
type Permission int

// Permissions, from weakest to strongest.
const (
	// PermRead: any member. Viewers only read.
	PermRead Permission = iota
	// PermWrite: owners and editors add and change records.
	PermWrite
	// PermManage: owners only (archive, members, roles).
	PermManage
)

// Allows reports whether the role may do p.
func (r Role) Allows(p Permission) bool {
	switch r {
	case RoleOwner:
		return true
	case RoleEditor:
		return p <= PermWrite
	case RoleViewer:
		return p <= PermRead
	}
	return false
}

// Errors the handler maps to HTTP statuses.
var (
	// ErrNotFound: the pet does not exist or the caller is not a member. Both look the same (BR-09).
	ErrNotFound = errors.New("pets: not found")
	// ErrForbidden: the caller is a member but the role does not allow the action.
	ErrForbidden = errors.New("pets: forbidden")
)

// FieldError describes one invalid input field.
type FieldError struct{ Field, Message string }

// ValidationError lists the invalid fields of a request.
type ValidationError struct{ Fields []FieldError }

func (e *ValidationError) Error() string { return "pets: invalid input" }

// Pet is a pet as seen by one member.
type Pet struct {
	ID                uuid.UUID
	Name              string
	Species           string
	Breed             string
	Sex               string
	BirthOn           *time.Time
	Microchip         string
	Allergies         string
	ChronicConditions string
	ArchivedAt        *time.Time
	Role              Role
	CreatedBy         uuid.UUID
	UpdatedBy         uuid.UUID
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// Fields are the editable pet fields.
type Fields struct {
	Name              string
	Species           string
	Breed             string
	Sex               string
	BirthOn           *time.Time
	Microchip         string
	Allergies         string
	ChronicConditions string
}

// Update is a partial change: nil fields stay as they are.
type Update struct {
	Name              *string
	Species           *string
	Breed             *string
	Sex               *string
	BirthOnSet        bool       // true when birthOn was sent
	BirthOn           *time.Time // nil with BirthOnSet clears the date
	Microchip         *string
	Allergies         *string
	ChronicConditions *string
}

// PageCursor is the keyset position of a list page.
type PageCursor struct {
	CreatedAt time.Time
	ID        uuid.UUID
}

// Store is the persistence the service needs. ErrNotFound means "no such pet for this member".
type Store interface {
	// Create inserts the pet and its owner membership for userID in one transaction.
	Create(ctx context.Context, userID uuid.UUID, f Fields) (Pet, error)
	GetForMember(ctx context.Context, userID, petID uuid.UUID) (Pet, error)
	List(ctx context.Context, userID uuid.UUID, includeArchived bool, after *PageCursor, limit int) ([]Pet, error)
	Update(ctx context.Context, userID, petID uuid.UUID, f Fields) error
	Archive(ctx context.Context, userID, petID uuid.UUID) error
}

// Service implements the pet use cases and the permission check.
type Service struct {
	store Store
	now   func() time.Time
}

// NewService returns a service on top of store.
func NewService(store Store) *Service { return &Service{store: store, now: time.Now} }

// Authorize is the reusable role check (ADR-009). It returns the pet with the caller's role when the caller
// is a member whose role allows need. Non-members get ErrNotFound, never ErrForbidden (BR-09).
func (s *Service) Authorize(ctx context.Context, userID, petID uuid.UUID, need Permission) (Pet, error) {
	p, err := s.store.GetForMember(ctx, userID, petID)
	if err != nil {
		return Pet{}, err
	}
	if !p.Role.Allows(need) {
		return Pet{}, ErrForbidden
	}
	return p, nil
}

// Create makes userID the owner of a new pet (BR-07).
func (s *Service) Create(ctx context.Context, userID uuid.UUID, f Fields) (Pet, error) {
	f.trim()
	if f.Sex == "" {
		f.Sex = "unknown"
	}
	if err := f.validate(s.now()); err != nil {
		return Pet{}, err
	}
	return s.store.Create(ctx, userID, f)
}

// Get returns a pet to any member.
func (s *Service) Get(ctx context.Context, userID, petID uuid.UUID) (Pet, error) {
	return s.Authorize(ctx, userID, petID, PermRead)
}

// List returns the caller's pets, newest first, and the cursor of the next page (nil on the last page).
func (s *Service) List(ctx context.Context, userID uuid.UUID, includeArchived bool, after *PageCursor, limit int) ([]Pet, *PageCursor, error) {
	items, err := s.store.List(ctx, userID, includeArchived, after, limit+1)
	if err != nil {
		return nil, nil, err
	}
	var next *PageCursor
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		next = &PageCursor{CreatedAt: last.CreatedAt, ID: last.ID}
	}
	return items, next, nil
}

// Update changes a pet. Owners and editors only.
func (s *Service) Update(ctx context.Context, userID, petID uuid.UUID, u Update) (Pet, error) {
	p, err := s.Authorize(ctx, userID, petID, PermWrite)
	if err != nil {
		return Pet{}, err
	}
	f := Fields{
		Name: p.Name, Species: p.Species, Breed: p.Breed, Sex: p.Sex, BirthOn: p.BirthOn,
		Microchip: p.Microchip, Allergies: p.Allergies, ChronicConditions: p.ChronicConditions,
	}
	set := func(dst *string, src *string) {
		if src != nil {
			*dst = *src
		}
	}
	set(&f.Name, u.Name)
	set(&f.Species, u.Species)
	set(&f.Breed, u.Breed)
	set(&f.Sex, u.Sex)
	set(&f.Microchip, u.Microchip)
	set(&f.Allergies, u.Allergies)
	set(&f.ChronicConditions, u.ChronicConditions)
	if u.BirthOnSet {
		f.BirthOn = u.BirthOn
	}
	f.trim()
	if err := f.validate(s.now()); err != nil {
		return Pet{}, err
	}
	if err := s.store.Update(ctx, userID, petID, f); err != nil {
		return Pet{}, err
	}
	return s.store.GetForMember(ctx, userID, petID)
}

// Archive archives a pet (BR-13). Owners only.
func (s *Service) Archive(ctx context.Context, userID, petID uuid.UUID) error {
	if _, err := s.Authorize(ctx, userID, petID, PermManage); err != nil {
		return err
	}
	return s.store.Archive(ctx, userID, petID)
}

func (f *Fields) trim() {
	f.Name = strings.TrimSpace(f.Name)
	f.Species = strings.TrimSpace(f.Species)
	f.Breed = strings.TrimSpace(f.Breed)
	f.Microchip = strings.TrimSpace(f.Microchip)
	f.Allergies = strings.TrimSpace(f.Allergies)
	f.ChronicConditions = strings.TrimSpace(f.ChronicConditions)
}

func (f Fields) validate(now time.Time) error {
	var errs []FieldError
	check := func(field, value string, required bool, limit int) {
		switch {
		case required && value == "":
			errs = append(errs, FieldError{field, "is required"})
		case utf8.RuneCountInString(value) > limit:
			errs = append(errs, FieldError{field, "is too long"})
		}
	}
	check("name", f.Name, true, 100)
	check("species", f.Species, true, 50)
	check("breed", f.Breed, false, 100)
	check("microchip", f.Microchip, false, 50)
	check("allergies", f.Allergies, false, 2000)
	check("chronicConditions", f.ChronicConditions, false, 2000)
	switch f.Sex {
	case "unknown", "male", "female":
	default:
		errs = append(errs, FieldError{"sex", "must be unknown, male or female"})
	}
	if f.BirthOn != nil && f.BirthOn.After(now.UTC()) {
		errs = append(errs, FieldError{"birthOn", "cannot be in the future"})
	}
	if len(errs) > 0 {
		return &ValidationError{Fields: errs}
	}
	return nil
}
