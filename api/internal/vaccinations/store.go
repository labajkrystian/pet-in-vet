package vaccinations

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

func mapErr(op string, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return fmt.Errorf("vaccinations: %s: %w", op, err)
}

func fromRow(v repository.Vaccination) Vaccination {
	return Vaccination{
		ID: v.ID, PetID: v.PetID, VisitID: v.VisitID, Vaccine: v.Vaccine, GivenOn: v.GivenOn, BatchNumber: v.BatchNumber,
		NextDueOn: v.NextDueOn, CreatedBy: v.CreatedBy, UpdatedBy: v.UpdatedBy, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
}

// Create inserts a vaccination.
func (s *PgStore) Create(ctx context.Context, userID, petID uuid.UUID, f Fields) (Vaccination, error) {
	row, err := s.q.InsertVaccination(ctx, repository.InsertVaccinationParams{
		PetID: petID, VisitID: f.VisitID, Vaccine: f.Vaccine, GivenOn: f.GivenOn, BatchNumber: f.BatchNumber,
		NextDueOn: f.NextDueOn, UserID: userID,
	})
	if err != nil {
		return Vaccination{}, mapErr("insert", err)
	}
	return fromRow(row), nil
}

// Get returns the vaccination if it belongs to the pet.
func (s *PgStore) Get(ctx context.Context, petID, id uuid.UUID) (Vaccination, error) {
	row, err := s.q.GetVaccinationForPet(ctx, repository.GetVaccinationForPetParams{ID: id, PetID: petID})
	if err != nil {
		return Vaccination{}, mapErr("get", err)
	}
	return fromRow(row), nil
}

// List lists the pet's vaccinations, newest first.
func (s *PgStore) List(ctx context.Context, petID uuid.UUID, after *Cursor, limit int) ([]Vaccination, error) {
	arg := repository.ListVaccinationsForPetParams{PetID: petID, RowLimit: int32(limit)} //nolint:gosec // limit is capped by the handler
	if after != nil {
		arg.AfterGivenOn = &after.On
		arg.AfterID = &after.ID
	}
	rows, err := s.q.ListVaccinationsForPet(ctx, arg)
	if err != nil {
		return nil, mapErr("list", err)
	}
	out := make([]Vaccination, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r)
	}
	return out, nil
}

// Update writes the editable fields.
func (s *PgStore) Update(ctx context.Context, userID, petID, id uuid.UUID, f Fields) (Vaccination, error) {
	row, err := s.q.UpdateVaccination(ctx, repository.UpdateVaccinationParams{
		ID: id, PetID: petID, VisitID: f.VisitID, Vaccine: f.Vaccine, GivenOn: f.GivenOn, BatchNumber: f.BatchNumber,
		NextDueOn: f.NextDueOn, UserID: userID,
	})
	if err != nil {
		return Vaccination{}, mapErr("update", err)
	}
	return fromRow(row), nil
}

// Delete deletes the vaccination.
func (s *PgStore) Delete(ctx context.Context, petID, id uuid.UUID) error {
	n, err := s.q.DeleteVaccination(ctx, repository.DeleteVaccinationParams{ID: id, PetID: petID})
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
