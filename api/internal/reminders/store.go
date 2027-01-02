package reminders

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
)

// PgStore is the PostgreSQL Store.
type PgStore struct {
	pool *pgxpool.Pool
	q    *repository.Queries
}

// NewPgStore builds a PgStore on pool.
func NewPgStore(pool *pgxpool.Pool) *PgStore {
	return &PgStore{pool: pool, q: repository.New(pool)}
}

// TryLock takes a session-level advisory lock on a dedicated connection, held until release.
// If the process dies the connection closes and Postgres frees the lock.
func (s *PgStore) TryLock(ctx context.Context) (func(), bool, error) {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	var got bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", LockKey).Scan(&got); err != nil {
		conn.Release()
		return nil, false, err
	}
	if !got {
		conn.Release()
		return nil, false, nil
	}
	release := func() {
		// Unlock even when the run's context is cancelled. If unlock fails, destroy the connection
		// instead of returning it to the pool with the lock still held.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var unlocked bool
		if err := conn.QueryRow(ctx, "SELECT pg_advisory_unlock($1)", LockKey).Scan(&unlocked); err != nil || !unlocked {
			_ = conn.Conn().Close(ctx)
		}
		conn.Release()
	}
	return release, true, nil
}

// Generate creates the missing reminders for items due in [from, to].
func (s *PgStore) Generate(ctx context.Context, from, to time.Time) (int64, error) {
	return s.q.GenerateReminders(ctx, repository.GenerateRemindersParams{FromOn: from, ToOn: to})
}

// Claim marks up to limit unsent reminders as emailed and returns them.
func (s *PgStore) Claim(ctx context.Context, limit int, skip []uuid.UUID) ([]Pending, error) {
	if skip == nil {
		skip = []uuid.UUID{}
	}
	rowLimit := int32(100)
	if limit > 0 && limit <= math.MaxInt32 {
		rowLimit = int32(limit)
	}
	rows, err := s.q.ClaimReminderEmails(ctx, repository.ClaimReminderEmailsParams{SkipIds: skip, RowLimit: rowLimit})
	if err != nil {
		return nil, fmt.Errorf("claim reminders: %w", err)
	}
	out := make([]Pending, len(rows))
	for i, r := range rows {
		out[i] = Pending{ID: r.ID, UserID: r.UserID, PetID: r.PetID, Kind: r.Kind, Title: r.Title, DueOn: r.DueOn, Email: r.Email, PetName: r.PetName}
	}
	return out, nil
}

// Unclaim makes a reminder available to the next run again.
func (s *PgStore) Unclaim(ctx context.Context, id uuid.UUID) error {
	return s.q.UnclaimReminderEmail(ctx, id)
}
