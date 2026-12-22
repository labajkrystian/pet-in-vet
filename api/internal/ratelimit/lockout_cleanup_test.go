package ratelimit

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestLockoutSweepsStaleEntries(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := NewLockout(5, 15*time.Minute, func() time.Time { return now })

	for i := 0; i < 100; i++ {
		l.Fail(fmt.Sprintf("user%d@example.com", i)) // never reach the threshold, never retried
	}
	assert.Len(t, l.entries, 100)

	now = now.Add(16 * time.Minute)
	l.Fail("other@example.com") // any call sweeps the stale entries
	assert.Len(t, l.entries, 1)
}

func TestLockoutFailuresExpire(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := NewLockout(3, 15*time.Minute, func() time.Time { return now })

	l.Fail("a")
	l.Fail("a")
	now = now.Add(16 * time.Minute)
	l.Fail("a") // old failures expired, this is the first of a new run
	locked, _ := l.Locked("a")
	assert.False(t, locked)
}
