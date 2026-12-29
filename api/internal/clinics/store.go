package clinics

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
)

// PgStore is the PostgreSQL implementation of Store.
type PgStore struct{ q *repository.Queries }

// NewPgStore returns a store on pool.
func NewPgStore(pool *pgxpool.Pool) *PgStore { return &PgStore{q: repository.New(pool)} }

var _ Store = (*PgStore)(nil)

func clinicFromRow(c repository.Clinic) Clinic {
	return Clinic{
		ID: c.ID, Name: c.Name, Address: c.Address, Phone: c.Phone, Email: c.Email,
		CreatedBy: c.CreatedBy, UpdatedBy: c.UpdatedBy, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

func vetFromRow(v repository.Vet) Vet {
	return Vet{
		ID: v.ID, ClinicID: v.ClinicID, Name: v.Name, Phone: v.Phone, Email: v.Email,
		CreatedBy: v.CreatedBy, UpdatedBy: v.UpdatedBy, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
}

func mapErr(op string, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return fmt.Errorf("clinics: %s: %w", op, err)
}

// CreateClinic inserts a clinic owned by userID.
func (s *PgStore) CreateClinic(ctx context.Context, userID uuid.UUID, f ClinicFields) (Clinic, error) {
	row, err := s.q.InsertClinic(ctx, repository.InsertClinicParams{
		UserID: userID, Name: f.Name, Address: f.Address, Phone: f.Phone, Email: f.Email,
	})
	if err != nil {
		return Clinic{}, mapErr("insert clinic", err)
	}
	return clinicFromRow(row), nil
}

// GetClinic returns the clinic if userID owns it.
func (s *PgStore) GetClinic(ctx context.Context, userID, id uuid.UUID) (Clinic, error) {
	row, err := s.q.GetClinicForOwner(ctx, repository.GetClinicForOwnerParams{ID: id, UserID: userID})
	if err != nil {
		return Clinic{}, mapErr("get clinic", err)
	}
	return clinicFromRow(row), nil
}

// ListClinics lists the owner's clinics, newest first.
func (s *PgStore) ListClinics(ctx context.Context, userID uuid.UUID, after *PageCursor, limit int) ([]Clinic, error) {
	arg := repository.ListClinicsForOwnerParams{UserID: userID, RowLimit: int32(limit)} //nolint:gosec // limit is capped by the handler
	if after != nil {
		arg.AfterCreatedAt = &after.CreatedAt
		arg.AfterID = &after.ID
	}
	rows, err := s.q.ListClinicsForOwner(ctx, arg)
	if err != nil {
		return nil, mapErr("list clinics", err)
	}
	out := make([]Clinic, len(rows))
	for i, r := range rows {
		out[i] = clinicFromRow(r)
	}
	return out, nil
}

// UpdateClinic writes the editable fields.
func (s *PgStore) UpdateClinic(ctx context.Context, userID, id uuid.UUID, f ClinicFields) (Clinic, error) {
	row, err := s.q.UpdateClinic(ctx, repository.UpdateClinicParams{
		ID: id, UserID: userID, Name: f.Name, Address: f.Address, Phone: f.Phone, Email: f.Email,
	})
	if err != nil {
		return Clinic{}, mapErr("update clinic", err)
	}
	return clinicFromRow(row), nil
}

// DeleteClinic deletes the clinic (its vets cascade).
func (s *PgStore) DeleteClinic(ctx context.Context, userID, id uuid.UUID) error {
	n, err := s.q.DeleteClinic(ctx, repository.DeleteClinicParams{ID: id, UserID: userID})
	if err != nil {
		return mapErr("delete clinic", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// CreateVet inserts a vet owned by userID at clinicID.
func (s *PgStore) CreateVet(ctx context.Context, userID, clinicID uuid.UUID, f VetFields) (Vet, error) {
	row, err := s.q.InsertVet(ctx, repository.InsertVetParams{
		UserID: userID, ClinicID: clinicID, Name: f.Name, Phone: f.Phone, Email: f.Email,
	})
	if err != nil {
		return Vet{}, mapErr("insert vet", err)
	}
	return vetFromRow(row), nil
}

// GetVet returns the vet if userID owns it.
func (s *PgStore) GetVet(ctx context.Context, userID, id uuid.UUID) (Vet, error) {
	row, err := s.q.GetVetForOwner(ctx, repository.GetVetForOwnerParams{ID: id, UserID: userID})
	if err != nil {
		return Vet{}, mapErr("get vet", err)
	}
	return vetFromRow(row), nil
}

// ListVets lists the owner's vets, newest first, optionally of one clinic.
func (s *PgStore) ListVets(ctx context.Context, userID uuid.UUID, clinicID *uuid.UUID, after *PageCursor, limit int) ([]Vet, error) {
	arg := repository.ListVetsForOwnerParams{UserID: userID, ClinicID: clinicID, RowLimit: int32(limit)} //nolint:gosec // limit is capped by the handler
	if after != nil {
		arg.AfterCreatedAt = &after.CreatedAt
		arg.AfterID = &after.ID
	}
	rows, err := s.q.ListVetsForOwner(ctx, arg)
	if err != nil {
		return nil, mapErr("list vets", err)
	}
	out := make([]Vet, len(rows))
	for i, r := range rows {
		out[i] = vetFromRow(r)
	}
	return out, nil
}

// UpdateVet writes the editable fields.
func (s *PgStore) UpdateVet(ctx context.Context, userID, id uuid.UUID, f VetFields) (Vet, error) {
	row, err := s.q.UpdateVet(ctx, repository.UpdateVetParams{ID: id, UserID: userID, Name: f.Name, Phone: f.Phone, Email: f.Email})
	if err != nil {
		return Vet{}, mapErr("update vet", err)
	}
	return vetFromRow(row), nil
}

// DeleteVet deletes the vet.
func (s *PgStore) DeleteVet(ctx context.Context, userID, id uuid.UUID) error {
	n, err := s.q.DeleteVet(ctx, repository.DeleteVetParams{ID: id, UserID: userID})
	if err != nil {
		return mapErr("delete vet", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
