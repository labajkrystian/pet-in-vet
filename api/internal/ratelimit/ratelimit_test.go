package ratelimit_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/labajkrystian/pet-in-vet/api/internal/ratelimit"
)

func TestLimiterWindow(t *testing.T) {
	now := time.Now()
	l := ratelimit.NewLimiter(2, time.Minute, func() time.Time { return now })
	ok, _ := l.Allow("k")
	assert.True(t, ok)
	ok, _ = l.Allow("k")
	assert.True(t, ok)
	ok, wait := l.Allow("k")
	assert.False(t, ok)
	assert.Equal(t, time.Minute, wait)

	now = now.Add(time.Minute)
	ok, _ = l.Allow("k")
	assert.True(t, ok)
}

func TestLockoutResetClearsFailures(t *testing.T) {
	now := time.Now()
	l := ratelimit.NewLockout(2, time.Minute, func() time.Time { return now })
	l.Fail("k")
	l.Reset("k")
	l.Fail("k")
	locked, _ := l.Locked("k")
	assert.False(t, locked)
	l.Fail("k")
	locked, wait := l.Locked("k")
	assert.True(t, locked)
	assert.Equal(t, time.Minute, wait)
	now = now.Add(time.Minute)
	locked, _ = l.Locked("k")
	assert.False(t, locked)
}
