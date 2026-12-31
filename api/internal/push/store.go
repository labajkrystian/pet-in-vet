package push

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
)

// PgStore is the PostgreSQL Store.
type PgStore struct{ q *repository.Queries }

// NewPgStore returns a store on pool.
func NewPgStore(pool *pgxpool.Pool) *PgStore { return &PgStore{q: repository.New(pool)} }

var _ Store = (*PgStore)(nil)

func fromRow(r repository.PushDevice) Device {
	return Device{ID: r.ID, UserID: r.UserID, Platform: r.Platform, Token: r.Token, CreatedAt: r.CreatedAt}
}

// Upsert registers the token for the user, moving it if it exists.
func (s *PgStore) Upsert(ctx context.Context, userID uuid.UUID, platform, token string) (Device, error) {
	row, err := s.q.UpsertPushDevice(ctx, repository.UpsertPushDeviceParams{UserID: userID, Platform: platform, Token: token})
	if err != nil {
		return Device{}, fmt.Errorf("upsert push device: %w", err)
	}
	return fromRow(row), nil
}

// DeleteForUser removes the user's device, or returns ErrNotFound.
func (s *PgStore) DeleteForUser(ctx context.Context, userID, id uuid.UUID) error {
	n, err := s.q.DeletePushDeviceForUser(ctx, repository.DeletePushDeviceForUserParams{ID: id, UserID: userID})
	if err != nil {
		return fmt.Errorf("delete push device: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListByUser returns the user's devices.
func (s *PgStore) ListByUser(ctx context.Context, userID uuid.UUID) ([]Device, error) {
	rows, err := s.q.ListPushDevicesByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list push devices: %w", err)
	}
	out := make([]Device, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r)
	}
	return out, nil
}

// Delete removes a device by ID.
func (s *PgStore) Delete(ctx context.Context, id uuid.UUID) error {
	if err := s.q.DeletePushDevice(ctx, id); err != nil {
		return fmt.Errorf("delete push device: %w", err)
	}
	return nil
}
