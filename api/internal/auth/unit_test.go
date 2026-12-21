package auth_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
)

func TestPasswordHashIsArgon2idAndVerifies(t *testing.T) {
	hash, err := auth.HashPassword("correct horse battery")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(hash, "$argon2id$v=19$"))
	assert.NotContains(t, hash, "correct horse")

	ok, err := auth.VerifyPassword("correct horse battery", hash)
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = auth.VerifyPassword("wrong password!", hash)
	require.NoError(t, err)
	assert.False(t, ok)

	other, err := auth.HashPassword("correct horse battery")
	require.NoError(t, err)
	assert.NotEqual(t, hash, other, "salt must differ")
}

func TestVerifyPasswordRejectsMalformedHashes(t *testing.T) {
	for _, h := range []string{"", "plain", "$bcrypt$x$y$z$w", "$argon2id$v=19$m=1,t=0,p=1$AAAA$AAAA", "$argon2id$v=19$m=x$AAAA$AAAA"} {
		ok, err := auth.VerifyPassword("x", h)
		assert.Error(t, err, h)
		assert.False(t, ok)
	}
}

func TestAccessTokens(t *testing.T) {
	secret := "0123456789abcdef0123456789abcdef"
	tokens := auth.NewTokens(secret)
	id := uuid.New()

	tok, err := tokens.Issue(id)
	require.NoError(t, err)
	got, err := tokens.Parse(tok)
	require.NoError(t, err)
	assert.Equal(t, id, got)

	_, err = auth.NewTokens("ffffffffffffffffffffffffffffffff").Parse(tok)
	assert.Error(t, err, "token signed with another secret")
	_, err = tokens.Parse(tok + "x")
	assert.Error(t, err, "tampered token")
	_, err = tokens.Parse("")
	assert.Error(t, err)
}
