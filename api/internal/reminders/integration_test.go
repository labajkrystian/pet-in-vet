package reminders_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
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

func (f *fixture) visit(t *testing.T, pet, by uuid.UUID, followUp *string) uuid.UUID {
	var id uuid.UUID
	require.NoError(t, f.pool.QueryRow(f.ctx,
		`INSERT INTO visits (pet_id, visited_on, type, follow_up_on, created_by, updated_by)
		 VALUES ($1, $2::date - 60, 'check-up', $3::date, $4, $4) RETURNING id`, pet, ymd(0), followUp, by).Scan(&id))
	return id
}

func (f *fixture) count(t *testing.T, where string) int {
	var n int
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM reminders WHERE `+where).Scan(&n))
	return n
}

func run(t *testing.T, f *fixture, rec *mail.Recorder) reminders.Result {
	res, err := reminders.NewRunner(reminders.NewPgStore(f.pool), rec, "https://app.example", nil).Run(f.ctx, today)
	require.NoError(t, err)
	return res
}

func TestGeneratesRemindersForEverySourceAndEveryOptedInMember(t *testing.T) {
	f := newFixture(t)
	owner := f.user(t, "owner@example.com")
	editor := f.user(t, "editor@example.com")
	viewer := f.user(t, "viewer@example.com")
	pet := f.pet(t, "Rex", owner)
	f.member(t, pet, editor, owner, "editor")
	f.member(t, pet, viewer, owner, "viewer")
	f.exec(t, `UPDATE pet_members SET reminders_enabled = false WHERE user_id = $1`, viewer) // opted out (BR-27)

	soon, past := ymd(3), ymd(-2)
	visit := f.visit(t, pet, owner, &soon)
	f.exec(t, `INSERT INTO vaccinations (pet_id, vaccine, given_on, next_due_on, created_by, updated_by)
	           VALUES ($1, 'Rabies', $2::date - 300, $3::date, $4, $4)`, pet, ymd(0), past, owner)
	f.exec(t, `INSERT INTO treatments (visit_id, medication, end_on, created_by, updated_by) VALUES ($1, 'Amoxicillin', $2::date, $3, $3)`,
		visit, ymd(7), owner)

	rec := &mail.Recorder{}
	res := run(t, f, rec)

	assert.EqualValues(t, 6, res.Created, "3 sources x 2 opted-in members")
	assert.Equal(t, 6, res.Sent)
	assert.Equal(t, 2, f.count(t, "kind = 'vaccination'"))
	assert.Equal(t, 2, f.count(t, "kind = 'follow_up'"))
	assert.Equal(t, 2, f.count(t, "kind = 'medication_end'"))
	assert.Zero(t, f.count(t, "user_id = '"+viewer.String()+"'"), "opted-out member gets nothing")

	to := map[string]int{}
	for _, m := range rec.Messages() {
		to[m.To]++
	}
	assert.Equal(t, map[string]int{"owner@example.com": 3, "editor@example.com": 3}, to)
}

func TestOnlyItemsInTheSchedulingWindowAndOnlyActivePets(t *testing.T) {
	f := newFixture(t)
	owner := f.user(t, "owner@example.com")
	pet := f.pet(t, "Rex", owner)
	archived := f.pet(t, "Old", owner)
	f.exec(t, `UPDATE pets SET archived_at = now() WHERE id = $1`, archived)

	for _, off := range []int{8, -31, 365} { // outside the window
		d := ymd(off)
		f.visit(t, pet, owner, &d)
	}
	d := ymd(1)
	f.visit(t, archived, owner, &d)

	res := run(t, f, &mail.Recorder{})
	assert.Zero(t, res.Created)
	assert.Zero(t, res.Sent)
}

func TestSecondRunNeverCreatesOrSendsAgain(t *testing.T) {
	f := newFixture(t)
	owner := f.user(t, "owner@example.com")
	pet := f.pet(t, "Rex", owner)
	d := ymd(2)
	f.visit(t, pet, owner, &d)

	rec := &mail.Recorder{}
	assert.Equal(t, 1, run(t, f, rec).Sent)
	again := run(t, f, rec)
	assert.Zero(t, again.Created)
	assert.Zero(t, again.Sent)
	assert.Len(t, rec.Messages(), 1)
}

func TestDismissedAndSnoozedRemindersAreNotEmailed(t *testing.T) {
	f := newFixture(t)
	owner := f.user(t, "owner@example.com")
	pet := f.pet(t, "Rex", owner)
	for _, off := range []int{1, 2, 3} {
		d := ymd(off)
		f.visit(t, pet, owner, &d)
	}
	_, err := reminders.NewPgStore(f.pool).Generate(f.ctx, today.AddDate(0, 0, -30), today.AddDate(0, 0, 7))
	require.NoError(t, err)
	f.exec(t, `UPDATE reminders SET dismissed_at = now() WHERE due_on = $1::date`, ymd(1))
	f.exec(t, `UPDATE reminders SET snoozed_until = now() + interval '1 day' WHERE due_on = $1::date`, ymd(2))

	rec := &mail.Recorder{}
	assert.Equal(t, 1, run(t, f, rec).Sent)
}

func TestFailedEmailIsRetriedByTheNextRun(t *testing.T) {
	f := newFixture(t)
	owner := f.user(t, "owner@example.com")
	pet := f.pet(t, "Rex", owner)
	d := ymd(2)
	f.visit(t, pet, owner, &d)

	res := run(t, f, &mail.Recorder{Err: assert.AnError})
	assert.Equal(t, 1, res.Failed)
	assert.Equal(t, 1, f.count(t, "emailed_at IS NULL"))

	rec := &mail.Recorder{}
	assert.Equal(t, 1, run(t, f, rec).Sent)
	assert.Zero(t, f.count(t, "emailed_at IS NULL"))
}

func TestAdvisoryLockAllowsOnlyOneWorker(t *testing.T) {
	f := newFixture(t)
	store := reminders.NewPgStore(f.pool)

	release, ok, err := store.TryLock(f.ctx)
	require.NoError(t, err)
	require.True(t, ok)

	_, ok2, err := reminders.NewPgStore(f.pool).TryLock(f.ctx)
	require.NoError(t, err)
	assert.False(t, ok2, "second worker must not get the lock")

	owner := f.user(t, "owner@example.com")
	pet := f.pet(t, "Rex", owner)
	d := ymd(1)
	f.visit(t, pet, owner, &d)
	rec := &mail.Recorder{}
	assert.True(t, run(t, f, rec).Skipped)
	assert.Empty(t, rec.Messages())

	release()
	release2, ok3, err := store.TryLock(f.ctx)
	require.NoError(t, err)
	assert.True(t, ok3, "lock is free again after release")
	release2()
}

// Two workers (separate pools, like separate replicas) run at the same time: every reminder goes out once.
func TestTwoWorkersNeverSendTheSameReminder(t *testing.T) {
	f := newFixture(t)
	owner := f.user(t, "owner@example.com")
	pet := f.pet(t, "Rex", owner)
	for i := 0; i < 30; i++ {
		d := ymd(i % 7)
		f.visit(t, pet, owner, &d)
	}

	rec := &mail.Recorder{}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := reminders.NewRunner(reminders.NewPgStore(f.pool), rec, "https://app.example", nil).Run(f.ctx, today)
			assert.NoError(t, err)
		}()
	}
	wg.Wait()

	assert.Len(t, rec.Messages(), 30)
	assert.Zero(t, f.count(t, "emailed_at IS NULL"))
}

// Even without the job lock, the claim itself hands a reminder to one worker only.
func TestClaimNeverReturnsTheSameReminderTwice(t *testing.T) {
	f := newFixture(t)
	owner := f.user(t, "owner@example.com")
	pet := f.pet(t, "Rex", owner)
	for i := 0; i < 40; i++ {
		d := ymd(i % 7)
		f.visit(t, pet, owner, &d)
	}
	store := reminders.NewPgStore(f.pool)
	_, err := store.Generate(f.ctx, today.AddDate(0, 0, -30), today.AddDate(0, 0, 7))
	require.NoError(t, err)

	var mu sync.Mutex
	seen := map[uuid.UUID]int{}
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				batch, err := store.Claim(f.ctx, 7, nil)
				assert.NoError(t, err)
				if len(batch) == 0 {
					return
				}
				mu.Lock()
				for _, p := range batch {
					seen[p.ID]++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	assert.Len(t, seen, 40)
	for id, n := range seen {
		assert.Equal(t, 1, n, "reminder %s claimed %d times", id, n)
	}
}
