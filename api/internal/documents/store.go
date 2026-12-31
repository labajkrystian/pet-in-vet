package documents

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
)

// PgStore is the PostgreSQL Store.
type PgStore struct{ q *repository.Queries }

// NewPgStore returns a store on pool.
func NewPgStore(pool *pgxpool.Pool) *PgStore { return &PgStore{q: repository.New(pool)} }

var _ Store = (*PgStore)(nil)

func fromRow(r repository.Document) Document {
	return Document{
		ID: r.ID, PetID: r.PetID, VisitID: r.VisitID, Kind: r.Kind, Filename: r.Filename, ContentType: r.ContentType,
		SizeBytes: r.SizeBytes, StorageKey: r.StorageKey, CreatedBy: r.CreatedBy, UpdatedBy: r.UpdatedBy,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// Create inserts the metadata.
func (s *PgStore) Create(ctx context.Context, d Document) (Document, error) {
	row, err := s.q.InsertDocument(ctx, repository.InsertDocumentParams{
		ID: d.ID, PetID: d.PetID, VisitID: d.VisitID, Kind: d.Kind, Filename: d.Filename, ContentType: d.ContentType,
		SizeBytes: d.SizeBytes, StorageKey: d.StorageKey, UserID: d.CreatedBy,
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return Document{}, ErrConflict
	}
	if err != nil {
		return Document{}, fmt.Errorf("documents: insert: %w", err)
	}
	return fromRow(row), nil
}

// Get returns one document of the pet.
func (s *PgStore) Get(ctx context.Context, petID, id uuid.UUID) (Document, error) {
	row, err := s.q.GetDocumentForPet(ctx, repository.GetDocumentForPetParams{ID: id, PetID: petID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Document{}, ErrNotFound
	}
	if err != nil {
		return Document{}, fmt.Errorf("documents: get: %w", err)
	}
	return fromRow(row), nil
}

// List returns a page of the pet's documents, newest first.
func (s *PgStore) List(ctx context.Context, petID uuid.UUID, after *Cursor, limit int) ([]Document, error) {
	arg := repository.ListDocumentsForPetParams{PetID: petID, RowLimit: int32(limit)} //nolint:gosec // limit <= 101
	if after != nil {
		arg.AfterCreatedAt = &after.T
		arg.AfterID = &after.ID
	}
	rows, err := s.q.ListDocumentsForPet(ctx, arg)
	if err != nil {
		return nil, fmt.Errorf("documents: list: %w", err)
	}
	out := make([]Document, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r)
	}
	return out, nil
}

// VisitInPet reports whether the visit belongs to the pet.
func (s *PgStore) VisitInPet(ctx context.Context, petID, visitID uuid.UUID) (bool, error) {
	ok, err := s.q.VisitBelongsToPet(ctx, repository.VisitBelongsToPetParams{ID: visitID, PetID: petID})
	if err != nil {
		return false, fmt.Errorf("documents: visit check: %w", err)
	}
	return ok, nil
}
