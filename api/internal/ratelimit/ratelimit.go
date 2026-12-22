// Package ratelimit holds the in-memory limiters for auth endpoints (BR-06):
// a fixed-window request limiter and a failed-login lockout tracker.
// State is per process; it is not shared between API replicas.
package ratelimit

import (
	"sync"
	"time"
)

// Limiter allows at most max events per key in each window.
type Limiter struct {
	max    int
	window time.Duration
	now    func() time.Time

	mu      sync.Mutex
	entries map[string]*window
	sweepAt time.Time
}

type window struct {
	start time.Time
	count int
}

// NewLimiter returns a Limiter. now may be nil (time.Now).
func NewLimiter(limit int, win time.Duration, now func() time.Time) *Limiter {
	if now == nil {
		now = time.Now
	}
	return &Limiter{max: limit, window: win, now: now, entries: map[string]*window{}}
}

// Allow records one event for key. When the limit is exceeded it returns false and the time to wait.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)
	w := l.entries[key]
	if w == nil || !now.Before(w.start.Add(l.window)) {
		w = &window{start: now}
		l.entries[key] = w
	}
	if w.count >= l.max {
		return false, w.start.Add(l.window).Sub(now)
	}
	w.count++
	return true, 0
}

func (l *Limiter) sweep(now time.Time) {
	if now.Before(l.sweepAt) {
		return
	}
	l.sweepAt = now.Add(l.window)
	for k, w := range l.entries {
		if !now.Before(w.start.Add(l.window)) {
			delete(l.entries, k)
		}
	}
}

// Lockout locks a key after threshold failures and unlocks it after duration.
// Failure counts that never reach the threshold expire duration after the last
// failure, and stale entries are swept so the map cannot grow without bound.
type Lockout struct {
	threshold int
	duration  time.Duration
	now       func() time.Time

	mu      sync.Mutex
	entries map[string]*lockState
	sweepAt time.Time
}

type lockState struct {
	failures int
	last     time.Time // time of the last failure
	until    time.Time
}

// NewLockout returns a Lockout. now may be nil (time.Now).
func NewLockout(threshold int, duration time.Duration, now func() time.Time) *Lockout {
	if now == nil {
		now = time.Now
	}
	return &Lockout{threshold: threshold, duration: duration, now: now, entries: map[string]*lockState{}}
}

// expired reports whether the entry no longer matters at now.
func (l *Lockout) expired(s *lockState, now time.Time) bool {
	if !s.until.IsZero() {
		return !now.Before(s.until)
	}
	return !now.Before(s.last.Add(l.duration))
}

func (l *Lockout) sweep(now time.Time) {
	if now.Before(l.sweepAt) {
		return
	}
	l.sweepAt = now.Add(l.duration)
	for k, s := range l.entries {
		if l.expired(s, now) {
			delete(l.entries, k)
		}
	}
}

// Locked reports whether key is locked and for how much longer.
func (l *Lockout) Locked(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)
	s := l.entries[key]
	if s == nil || s.until.IsZero() {
		return false, 0
	}
	if now.Before(s.until) {
		return true, s.until.Sub(now)
	}
	delete(l.entries, key) // timeout passed: the lock lifts with a clean slate
	return false, 0
}

// Fail records a failed attempt and locks key once the threshold is reached.
func (l *Lockout) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)
	s := l.entries[key]
	if s == nil || l.expired(s, now) {
		s = &lockState{}
		l.entries[key] = s
	}
	s.failures++
	s.last = now
	if s.failures >= l.threshold {
		s.until = now.Add(l.duration)
	}
}

// Reset clears the failures of key (after a successful login).
func (l *Lockout) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}
