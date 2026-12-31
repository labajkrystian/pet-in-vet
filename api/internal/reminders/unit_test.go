package reminders

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/labajkrystian/pet-in-vet/api/internal/mail"
)

func day(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestWindow(t *testing.T) {
	// The time of day and zone of "today" never matter: only the UTC date does.
	from, to := Window(time.Date(2026, 3, 10, 23, 59, 0, 0, time.UTC))
	assert.Equal(t, day("2026-02-08"), from)
	assert.Equal(t, day("2026-03-17"), to)
}

func TestInWindow(t *testing.T) {
	today := day("2026-03-10")
	tests := []struct {
		name string
		due  string
		want bool
	}{
		{"due today", "2026-03-10", true},
		{"last lead day", "2026-03-17", true},
		{"one day past the lead", "2026-03-18", false},
		{"overdue by one day", "2026-03-09", true},
		{"oldest overdue still reminded", "2026-02-08", true},
		{"too old", "2026-02-07", false},
		{"far future", "2027-01-01", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, InWindow(day(tt.due), today))
		})
	}
}

func TestNextRun(t *testing.T) {
	tests := []struct {
		name string
		now  time.Time
		want time.Time
	}{
		{"before the hour", time.Date(2026, 3, 10, 5, 0, 0, 0, time.UTC), time.Date(2026, 3, 10, 7, 0, 0, 0, time.UTC)},
		{"exactly at the hour", time.Date(2026, 3, 10, 7, 0, 0, 0, time.UTC), time.Date(2026, 3, 10, 7, 0, 0, 0, time.UTC)},
		{"after the hour", time.Date(2026, 3, 10, 7, 0, 1, 0, time.UTC), time.Date(2026, 3, 11, 7, 0, 0, 0, time.UTC)},
		{"month end", time.Date(2026, 1, 31, 20, 0, 0, 0, time.UTC), time.Date(2026, 2, 1, 7, 0, 0, 0, time.UTC)},
		{"other zone is converted to UTC", time.Date(2026, 3, 10, 9, 0, 0, 0, time.FixedZone("x", 3*3600)), time.Date(2026, 3, 10, 7, 0, 0, 0, time.UTC)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, NextRun(tt.now, 7))
		})
	}
}

func TestCompose(t *testing.T) {
	today := day("2026-03-10")
	tests := []struct {
		name        string
		kind, title string
		due         string
		subject     string
		bodyHas     string
	}{
		{"vaccine in a week", KindVaccination, "Rabies", "2026-03-17", "Rex: Rabies vaccination", "is due in 7 days (2026-03-17)"},
		{"vaccine tomorrow", KindVaccination, "", "2026-03-11", "Rex: vaccination", "is due tomorrow"},
		{"follow-up today", KindFollowUp, "", "2026-03-10", "Rex: follow-up visit", "is due today"},
		{"medication overdue", KindMedicationEnd, "Amoxicillin", "2026-03-08", "Rex: end of Amoxicillin", "was due on 2026-03-08"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := Compose(tt.kind, tt.title, "Rex", day(tt.due), today, "https://app.example")
			assert.Equal(t, tt.subject, e.Subject)
			assert.Contains(t, e.Body, tt.bodyHas)
			assert.Contains(t, e.Body, "https://app.example/reminders")
		})
	}
}

// fakeStore is an in-memory Store. Several runners may share one, like workers share a database.
type fakeStore struct {
	mu        sync.Mutex
	locked    bool
	generated [][2]time.Time
	pending   []Pending
	unclaimed []uuid.UUID
	genErr    error
}

func (f *fakeStore) TryLock(context.Context) (func(), bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.locked {
		return nil, false, nil
	}
	f.locked = true
	return func() { f.mu.Lock(); f.locked = false; f.mu.Unlock() }, true, nil
}

func (f *fakeStore) Generate(_ context.Context, from, to time.Time) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.generated = append(f.generated, [2]time.Time{from, to})
	return int64(len(f.pending)), f.genErr
}

func (f *fakeStore) Claim(_ context.Context, limit int, skip []uuid.UUID) ([]Pending, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out, rest []Pending
	for _, p := range f.pending {
		skipped := false
		for _, s := range skip {
			skipped = skipped || s == p.ID
		}
		if skipped || len(out) >= limit {
			rest = append(rest, p)
		} else {
			out = append(out, p)
		}
	}
	f.pending = rest
	return out, nil
}

func (f *fakeStore) Unclaim(_ context.Context, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.unclaimed = append(f.unclaimed, id)
	return nil
}

func TestRunnerSendsGeneratedReminders(t *testing.T) {
	store := &fakeStore{pending: []Pending{
		{ID: uuid.New(), Kind: KindVaccination, Title: "Rabies", DueOn: day("2026-03-12"), Email: "a@example.com", PetName: "Rex"},
		{ID: uuid.New(), Kind: KindFollowUp, DueOn: day("2026-03-11"), Email: "b@example.com", PetName: "Rex"},
	}}
	rec := &mail.Recorder{}
	res, err := NewRunner(store, rec, "https://app.example", nil).Run(context.Background(), day("2026-03-10"))
	require.NoError(t, err)

	assert.Equal(t, 2, res.Sent)
	assert.Equal(t, [][2]time.Time{{day("2026-02-08"), day("2026-03-17")}}, store.generated, "scans the scheduling window")
	require.Len(t, rec.Messages(), 2)
	assert.Equal(t, "a@example.com", rec.Messages()[0].To)
	assert.False(t, store.locked, "lock released")
}

func TestRunnerSkipsWhenAnotherWorkerHoldsTheLock(t *testing.T) {
	store := &fakeStore{locked: true, pending: []Pending{{ID: uuid.New(), Email: "a@example.com"}}}
	rec := &mail.Recorder{}
	res, err := NewRunner(store, rec, "https://app.example", nil).Run(context.Background(), day("2026-03-10"))
	require.NoError(t, err)
	assert.True(t, res.Skipped)
	assert.Empty(t, rec.Messages())
	assert.Empty(t, store.generated)
}

func TestRunnerSendFailureIsUnclaimedAndNotRetriedInTheSameRun(t *testing.T) {
	id := uuid.New()
	store := &fakeStore{pending: []Pending{{ID: id, Kind: KindFollowUp, DueOn: day("2026-03-11"), Email: "a@example.com", PetName: "Rex"}}}
	rec := &mail.Recorder{Err: errors.New("smtp down")}
	res, err := NewRunner(store, rec, "https://app.example", nil).Run(context.Background(), day("2026-03-10"))
	require.NoError(t, err)
	assert.Equal(t, 1, res.Failed)
	assert.Zero(t, res.Sent)
	assert.Equal(t, []uuid.UUID{id}, store.unclaimed)
}

func TestRunnerGenerateErrorStopsBeforeSending(t *testing.T) {
	store := &fakeStore{genErr: errors.New("boom"), pending: []Pending{{ID: uuid.New(), Email: "a@example.com"}}}
	rec := &mail.Recorder{}
	_, err := NewRunner(store, rec, "https://app.example", nil).Run(context.Background(), day("2026-03-10"))
	require.Error(t, err)
	assert.Empty(t, rec.Messages())
	assert.False(t, store.locked, "lock released after an error")
}

func TestTwoRunnersNeverSendTheSameReminder(t *testing.T) {
	pending := make([]Pending, 50)
	for i := range pending {
		pending[i] = Pending{ID: uuid.New(), Kind: KindVaccination, DueOn: day("2026-03-12"), Email: "a@example.com", PetName: "Rex"}
	}
	store := &fakeStore{pending: pending}
	rec := &mail.Recorder{}

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := NewRunner(store, rec, "https://app.example", nil).Run(context.Background(), day("2026-03-10"))
			assert.NoError(t, err)
		}()
	}
	wg.Wait()
	assert.Len(t, rec.Messages(), 50)
}
