package remindersapi_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/labajkrystian/pet-in-vet/api/internal/dbtest"
	"github.com/labajkrystian/pet-in-vet/api/internal/mail"
	"github.com/labajkrystian/pet-in-vet/api/internal/reminders"
	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

var today = time.Date(2026, 3, 10, 7, 0, 0, 0, time.UTC)

func ymd(offsetDays int) string { return today.AddDate(0, 0, offsetDays).Format("2006-01-02") }

type fixture struct {
	pool *pgxpool.Pool
	ctx  context.Context
}

func newFixture(t *testing.T) *fixture {
	return &fixture{pool: dbtest.NewMigratedPool(t), ctx: context.Background()}
}

func (f *fixture) user(t *testing.T, email string) uuid.UUID {
	u, err := repository.New(f.pool).CreateUser(f.ctx, repository.CreateUserParams{Email: email, PasswordHash: "x", DisplayName: "T"})
	require.NoError(t, err)
	return u.ID
}

func (f *fixture) exec(t *testing.T, sql string, args ...any) {
	_, err := f.pool.Exec(f.ctx, sql, args...)
	require.NoError(t, err)
}

func (f *fixture) pet(t *testing.T, name string, owner uuid.UUID) uuid.UUID {
	var id uuid.UUID
	require.NoError(t, f.pool.QueryRow(f.ctx,
		`INSERT INTO pets (name, species, created_by, updated_by) VALUES ($1, 'dog', $2, $2) RETURNING id`, name, owner).Scan(&id))
	f.member(t, id, owner, owner, "owner")
	return id
}

func (f *fixture) member(t *testing.T, pet, user, by uuid.UUID, role string) {
	f.exec(t, `INSERT INTO pet_members (pet_id, user_id, role, created_by, updated_by) VALUES ($1, $2, $3, $4, $4)`, pet, user, role, by)
}

func run(t *testing.T, f *fixture, rec *mail.Recorder) reminders.Result {
	res, err := reminders.NewRunner(reminders.NewPgStore(f.pool), rec, "https://app.example", nil).Run(f.ctx, today)
	require.NoError(t, err)
	return res
}
