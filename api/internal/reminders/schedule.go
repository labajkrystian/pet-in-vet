// Package reminders holds the daily reminder job (BR-25 to BR-27, ADR-006): the scheduling rules,
// the email text and the Runner that creates and sends reminders under a Postgres advisory lock.
package reminders

import (
	"fmt"
	"time"
	"unicode"
	"unicode/utf8"
)

// Kinds of reminder, one per source of due dates (BR-25).
const (
	KindVaccination   = "vaccination"    // vaccinations.next_due_on
	KindFollowUp      = "follow_up"      // visits.follow_up_on
	KindMedicationEnd = "medication_end" // treatments.end_on (BR-17)
)

// Scheduling defaults. A reminder is created LeadDays before the due date and, for a worker that was
// down, up to OverdueDays after it. Older overdue items are ignored so a first run never floods users.
const (
	LeadDays    = 7
	OverdueDays = 30
)

// Window returns the inclusive range of due dates (date-only, UTC) that get a reminder on the given day.
func Window(today time.Time) (from, to time.Time) {
	d := dateOnly(today)
	return d.AddDate(0, 0, -OverdueDays), d.AddDate(0, 0, LeadDays)
}

// InWindow reports whether an item due on dueOn gets a reminder when the job runs on today.
func InWindow(dueOn, today time.Time) bool {
	from, to := Window(today)
	d := dateOnly(dueOn)
	return !d.Before(from) && !d.After(to)
}

// NextRun returns the next time at or after now (UTC) at which the daily job runs: hourUTC:00.
// If now is exactly at that moment the job runs now.
func NextRun(now time.Time, hourUTC int) time.Time {
	n := now.UTC()
	next := time.Date(n.Year(), n.Month(), n.Day(), hourUTC, 0, 0, 0, time.UTC)
	if next.Before(n) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

// Email is the text of one reminder email.
type Email struct{ Subject, Body string }

// Compose builds the reminder email for a due item. Links point at the web app.
func Compose(kind, title, petName string, dueOn, today time.Time, appBaseURL string) Email {
	var what string
	switch kind {
	case KindVaccination:
		what = "vaccination"
		if title != "" {
			what = title + " vaccination"
		}
	case KindFollowUp:
		what = "follow-up visit"
	case KindMedicationEnd:
		what = "end of medication"
		if title != "" {
			what = "end of " + title
		}
	default:
		what = "reminder"
	}

	due := dateOnly(dueOn)
	days := int(due.Sub(dateOnly(today)).Hours() / 24)
	var when string
	switch {
	case days > 1:
		when = fmt.Sprintf("is due in %d days (%s)", days, due.Format("2006-01-02"))
	case days == 1:
		when = fmt.Sprintf("is due tomorrow (%s)", due.Format("2006-01-02"))
	case days == 0:
		when = "is due today"
	default:
		when = fmt.Sprintf("was due on %s", due.Format("2006-01-02"))
	}

	return Email{
		Subject: fmt.Sprintf("%s: %s", petName, what),
		Body:    fmt.Sprintf("%s for %s %s.\n\nOpen your reminders: %s/reminders\n", capitalize(what), petName, when, appBaseURL),
	}
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[size:]
}

func dateOnly(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
