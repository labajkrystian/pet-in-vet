package reminders

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/labajkrystian/pet-in-vet/api/internal/mail"
)

// LockKey is the Postgres advisory lock key of the daily reminder job (BR-26).
const LockKey int64 = 0x7065745f72656d // "pet_rem"

// batchSize is how many reminders one claim takes.
const batchSize = 100

// Pending is a claimed reminder that still has to be emailed.
type Pending struct {
	ID      uuid.UUID
	UserID  uuid.UUID
	PetID   uuid.UUID
	Kind    string
	Title   string
	DueOn   time.Time
	Email   string
	PetName string
}

// Store is what the Runner needs from the database. Services depend on interfaces so the rules
// unit-test without one (ADR-001).
type Store interface {
	// TryLock takes the job's advisory lock without waiting. ok is false when another worker holds it.
	// The returned release function must be called when the run ends.
	TryLock(ctx context.Context) (release func(), ok bool, err error)
	// Generate creates the missing reminders for items due in [from, to] and returns how many it created.
	Generate(ctx context.Context, from, to time.Time) (int64, error)
	// Claim marks up to limit unsent reminders (not in skip) as emailed and returns them.
	// Two workers never get the same reminder.
	Claim(ctx context.Context, limit int, skip []uuid.UUID) ([]Pending, error)
	// Unclaim makes a reminder whose email failed available again for the next run.
	Unclaim(ctx context.Context, id uuid.UUID) error
}

// Result summarises one run.
type Result struct {
	Skipped bool  // another worker held the lock
	Created int64 // reminders created
	Sent    int   // emails sent
	Failed  int   // emails that failed and will be retried by the next run
}

// Runner runs the daily job.
type Runner struct {
	store      Store
	mailer     mail.Sender
	notifier   Notifier
	appBaseURL string
	log        *slog.Logger
}

// Notifier pushes a reminder to the registered devices of a user (BR-29).
type Notifier interface {
	NotifyText(ctx context.Context, userID, petID uuid.UUID, title, body string) error
}

// Option customises a Runner.
type Option func(*Runner)

// WithNotifier makes the Runner push every reminder it emailed to the user's devices.
func WithNotifier(n Notifier) Option { return func(r *Runner) { r.notifier = n } }

// NewRunner builds a Runner. appBaseURL is the web app origin used in email links.
func NewRunner(store Store, mailer mail.Sender, appBaseURL string, log *slog.Logger, opts ...Option) *Runner {
	if log == nil {
		log = slog.Default()
	}
	r := &Runner{store: store, mailer: mailer, appBaseURL: appBaseURL, log: log}
	for _, o := range opts {
		o(r)
	}
	return r
}

// Run executes the job for the day of now: create reminders (BR-25), then email them to every
// opted-in member (BR-27). Only the worker holding the advisory lock does anything (BR-26).
func (r *Runner) Run(ctx context.Context, now time.Time) (Result, error) {
	release, ok, err := r.store.TryLock(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("reminders: lock: %w", err)
	}
	if !ok {
		r.log.Info("reminder job skipped: another worker holds the lock")
		return Result{Skipped: true}, nil
	}
	defer release()

	var res Result
	from, to := Window(now)
	res.Created, err = r.store.Generate(ctx, from, to)
	if err != nil {
		return res, fmt.Errorf("reminders: generate: %w", err)
	}

	var failedIDs []uuid.UUID
	for {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		batch, err := r.store.Claim(ctx, batchSize, failedIDs)
		if err != nil {
			return res, fmt.Errorf("reminders: claim: %w", err)
		}
		if len(batch) == 0 {
			break
		}
		for _, p := range batch {
			msg := Compose(p.Kind, p.Title, p.PetName, p.DueOn, now, r.appBaseURL)
			if err := r.mailer.Send(ctx, mail.Message{To: p.Email, Subject: msg.Subject, Body: msg.Body}); err != nil {
				// Give the reminder back so the next run retries it. No address or content in the log (BR-31).
				res.Failed++
				failedIDs = append(failedIDs, p.ID)
				r.log.Warn("reminder email failed", slog.String("reminder_id", p.ID.String()))
				if uerr := r.store.Unclaim(context.WithoutCancel(ctx), p.ID); uerr != nil {
					return res, errors.Join(fmt.Errorf("reminders: unclaim: %w", uerr))
				}
				continue
			}
			res.Sent++
			// Push goes out with the email, once per reminder: a failed email is retried (and pushed) next run.
			// Push is best effort; a failure is logged without content and never blocks the job.
			if r.notifier != nil {
				body, _, _ := strings.Cut(msg.Body, "\n") // first line only: the link line is for email
				if err := r.notifier.NotifyText(ctx, p.UserID, p.PetID, msg.Subject, body); err != nil {
					r.log.Warn("reminder push failed", slog.String("reminder_id", p.ID.String()))
				}
			}
		}
	}
	r.log.Info("reminder job finished",
		slog.Int64("created", res.Created), slog.Int("sent", res.Sent), slog.Int("failed", res.Failed))
	return res, nil
}
