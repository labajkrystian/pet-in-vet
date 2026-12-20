package repository_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/labajkrystian/pet-in-vet/api/internal/dbtest"
	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

// pgCode returns the PostgreSQL SQLSTATE of err, or "" when err is not a server error.
func pgCode(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

const (
	uniqueViolation     = "23505"
	checkViolation      = "23514"
	foreignKeyViolation = "23503"
)

func hashOf(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

func createUser(t *testing.T, q *repository.Queries, email string) repository.User {
	t.Helper()
	u, err := q.CreateUser(context.Background(), repository.CreateUserParams{
		Email:        email,
		PasswordHash: "$argon2id$v=19$m=65536,t=3,p=2$c2FsdA$aGFzaA",
		DisplayName:  "Ola",
	})
	require.NoError(t, err)
	return u
}

func TestUsers(t *testing.T) {
	t.Parallel()
	pool := dbtest.NewMigratedPool(t)
	q := repository.New(pool)
	ctx := context.Background()

	u := createUser(t, q, "Ola@Example.com")
	assert.NotEqual(t, uuid.Nil, u.ID)
	assert.Equal(t, "Ola@Example.com", u.Email)
	assert.False(t, u.CreatedAt.IsZero())
	assert.False(t, u.UpdatedAt.IsZero())

	byID, err := q.GetUserByID(ctx, u.ID)
	require.NoError(t, err)
	assert.Equal(t, u, byID)

	byEmail, err := q.GetUserByEmail(ctx, "ola@EXAMPLE.com")
	require.NoError(t, err, "email lookup ignores case")
	assert.Equal(t, u.ID, byEmail.ID)

	_, err = q.GetUserByEmail(ctx, "nobody@example.com")
	assert.ErrorIs(t, err, pgx.ErrNoRows)

	_, err = q.CreateUser(ctx, repository.CreateUserParams{Email: "OLA@example.COM", PasswordHash: "x"})
	assert.Equal(t, uniqueViolation, pgCode(err), "emails are unique regardless of case")
}

func TestUsersRejectBlankFields(t *testing.T) {
	t.Parallel()
	q := repository.New(dbtest.NewMigratedPool(t))

	tests := []struct {
		name   string
		params repository.CreateUserParams
	}{
		{"blank email", repository.CreateUserParams{Email: "  ", PasswordHash: "x"}},
		{"empty password hash", repository.CreateUserParams{Email: "a@example.com", PasswordHash: ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := q.CreateUser(context.Background(), tt.params)
			assert.Equal(t, checkViolation, pgCode(err))
		})
	}
}

func TestRefreshTokens(t *testing.T) {
	t.Parallel()
	pool := dbtest.NewMigratedPool(t)
	q := repository.New(pool)
	ctx := context.Background()

	user := createUser(t, q, "owner@example.com")
	family := uuid.New()
	expires := time.Now().Add(30 * 24 * time.Hour).UTC().Truncate(time.Microsecond)

	first, err := q.CreateRefreshToken(ctx, repository.CreateRefreshTokenParams{
		UserID: user.ID, FamilyID: family, TokenHash: hashOf("first"), ExpiresAt: expires,
	})
	require.NoError(t, err)
	assert.Equal(t, user.ID, first.UserID)
	assert.True(t, expires.Equal(first.ExpiresAt))
	assert.Nil(t, first.RevokedAt)
	assert.Nil(t, first.ReplacedBy)

	got, err := q.GetRefreshTokenByHash(ctx, hashOf("first"))
	require.NoError(t, err)
	assert.Equal(t, first.ID, got.ID)

	_, err = q.GetRefreshTokenByHash(ctx, hashOf("unknown"))
	assert.ErrorIs(t, err, pgx.ErrNoRows)

	// Rotation: issue the next token in the same family, then revoke the first one, pointing at it.
	second, err := q.CreateRefreshToken(ctx, repository.CreateRefreshTokenParams{
		UserID: user.ID, FamilyID: family, TokenHash: hashOf("second"), ExpiresAt: expires,
	})
	require.NoError(t, err)

	revoked, err := q.RevokeRefreshToken(ctx, repository.RevokeRefreshTokenParams{ID: first.ID, ReplacedBy: &second.ID})
	require.NoError(t, err)
	require.NotNil(t, revoked.RevokedAt)
	require.NotNil(t, revoked.ReplacedBy)
	assert.Equal(t, second.ID, *revoked.ReplacedBy)

	_, err = q.RevokeRefreshToken(ctx, repository.RevokeRefreshTokenParams{ID: first.ID})
	assert.ErrorIs(t, err, pgx.ErrNoRows, "a token can be revoked (used) only once")

	n, err := q.RevokeRefreshTokenFamily(ctx, family)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n, "only the still-active token of the family is revoked")

	other, err := q.CreateRefreshToken(ctx, repository.CreateRefreshTokenParams{
		UserID: user.ID, FamilyID: uuid.New(), TokenHash: hashOf("other"), ExpiresAt: expires,
	})
	require.NoError(t, err)
	n, err = q.RevokeUserRefreshTokens(ctx, user.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)
	other, err = q.GetRefreshTokenByHash(ctx, other.TokenHash)
	require.NoError(t, err)
	assert.NotNil(t, other.RevokedAt)
}

func TestRefreshTokenConstraints(t *testing.T) {
	t.Parallel()
	pool := dbtest.NewMigratedPool(t)
	q := repository.New(pool)
	ctx := context.Background()
	user := createUser(t, q, "c@example.com")
	expires := time.Now().Add(time.Hour)

	_, err := q.CreateRefreshToken(ctx, repository.CreateRefreshTokenParams{
		UserID: user.ID, FamilyID: uuid.New(), TokenHash: hashOf("dup"), ExpiresAt: expires,
	})
	require.NoError(t, err)

	tests := []struct {
		name   string
		params repository.CreateRefreshTokenParams
		code   string
	}{
		{"duplicate hash", repository.CreateRefreshTokenParams{
			UserID: user.ID, FamilyID: uuid.New(), TokenHash: hashOf("dup"), ExpiresAt: expires}, uniqueViolation},
		{"hash is not sha-256", repository.CreateRefreshTokenParams{
			UserID: user.ID, FamilyID: uuid.New(), TokenHash: []byte("plain-token"), ExpiresAt: expires}, checkViolation},
		{"already expired", repository.CreateRefreshTokenParams{
			UserID: user.ID, FamilyID: uuid.New(), TokenHash: hashOf("old"), ExpiresAt: time.Now().Add(-time.Hour)}, checkViolation},
		{"unknown user", repository.CreateRefreshTokenParams{
			UserID: uuid.New(), FamilyID: uuid.New(), TokenHash: hashOf("ghost"), ExpiresAt: expires}, foreignKeyViolation},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := q.CreateRefreshToken(ctx, tt.params)
			assert.Equal(t, tt.code, pgCode(err))
		})
	}
}

func TestDeletingUserDeletesRefreshTokens(t *testing.T) {
	t.Parallel()
	pool := dbtest.NewMigratedPool(t)
	q := repository.New(pool)
	ctx := context.Background()
	user := createUser(t, q, "gone@example.com")

	_, err := q.CreateRefreshToken(ctx, repository.CreateRefreshTokenParams{
		UserID: user.ID, FamilyID: uuid.New(), TokenHash: hashOf("t"), ExpiresAt: time.Now().Add(time.Hour),
	})
	require.NoError(t, err)

	_, err = pool.Exec(ctx, "DELETE FROM users WHERE id = $1", user.ID)
	require.NoError(t, err)

	_, err = q.GetRefreshTokenByHash(ctx, hashOf("t"))
	assert.ErrorIs(t, err, pgx.ErrNoRows)
}
