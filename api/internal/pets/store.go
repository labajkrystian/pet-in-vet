package pets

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
type PgStore struct {
	pool *pgxpool.Pool
	q    *repository.Queries
}

// NewPgStore returns a store on pool.
func NewPgStore(pool *pgxpool.Pool) *PgStore {
	return &PgStore{pool: pool, q: repository.New(pool)}
}

var _ Store = (*PgStore)(nil)

func fromRow(p repository.Pet, role string) Pet {
	return Pet{
		ID: p.ID, Name: p.Name, Species: p.Species, Breed: p.Breed, Sex: p.Sex, BirthOn: p.BirthOn,
		Microchip: p.Microchip, Allergies: p.Allergies, ChronicConditions: p.ChronicConditions,
		ArchivedAt: p.ArchivedAt, Role: Role(role), CreatedBy: p.CreatedBy, UpdatedBy: p.UpdatedBy,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

// Create inserts the pet and the creator's owner membership atomically (BR-07).
func (s *PgStore) Create(ctx context.Context, userID uuid.UUID, f Fields) (Pet, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Pet{}, fmt.Errorf("pets: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	row, err := q.InsertPet(ctx, repository.InsertPetParams{
		Name: f.Name, Species: f.Species, Breed: f.Breed, Sex: f.Sex, BirthOn: f.BirthOn,
		Microchip: f.Microchip, Allergies: f.Allergies, ChronicConditions: f.ChronicConditions, UserID: userID,
	})
	if err != nil {
		return Pet{}, fmt.Errorf("pets: insert pet: %w", err)
	}
	if err := q.InsertPetMember(ctx, repository.InsertPetMemberParams{
		PetID: row.ID, UserID: userID, Role: string(RoleOwner), ActorID: userID,
	}); err != nil {
		return Pet{}, fmt.Errorf("pets: insert owner: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Pet{}, fmt.Errorf("pets: commit: %w", err)
	}
	return fromRow(row, string(RoleOwner)), nil
}

// GetForMember returns the pet if userID is a member, else ErrNotFound.
func (s *PgStore) GetForMember(ctx context.Context, userID, petID uuid.UUID) (Pet, error) {
	row, err := s.q.GetPetForMember(ctx, repository.GetPetForMemberParams{PetID: petID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Pet{}, ErrNotFound
	}
	if err != nil {
		return Pet{}, fmt.Errorf("pets: get: %w", err)
	}
	return fromRow(row.Pet, row.Role), nil
}

// List returns up to limit pets of the member, newest first, after the cursor.
func (s *PgStore) List(ctx context.Context, userID uuid.UUID, includeArchived bool, after *PageCursor, limit int) ([]Pet, error) {
	arg := repository.ListPetsForMemberParams{UserID: userID, IncludeArchived: includeArchived, RowLimit: int32(limit)} //nolint:gosec // limit is capped by the handler
	if after != nil {
		arg.AfterCreatedAt = &after.CreatedAt
		arg.AfterID = &after.ID
	}
	rows, err := s.q.ListPetsForMember(ctx, arg)
	if err != nil {
		return nil, fmt.Errorf("pets: list: %w", err)
	}
	out := make([]Pet, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r.Pet, r.Role)
	}
	return out, nil
}

// Update writes the editable fields.
func (s *PgStore) Update(ctx context.Context, userID, petID uuid.UUID, f Fields) error {
	_, err := s.q.UpdatePet(ctx, repository.UpdatePetParams{
		ID: petID, UserID: userID, Name: f.Name, Species: f.Species, Breed: f.Breed, Sex: f.Sex,
		BirthOn: f.BirthOn, Microchip: f.Microchip, Allergies: f.Allergies, ChronicConditions: f.ChronicConditions,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("pets: update: %w", err)
	}
	return nil
}

// Archive sets archived_at (BR-13). Nothing is deleted.
func (s *PgStore) Archive(ctx context.Context, userID, petID uuid.UUID) error {
	if err := s.q.ArchivePet(ctx, repository.ArchivePetParams{ID: petID, UserID: userID}); err != nil {
		return fmt.Errorf("pets: archive: %w", err)
	}
	return nil
}
