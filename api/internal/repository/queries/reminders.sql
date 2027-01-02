-- name: GenerateReminders :execrows
-- Creates a reminder for every opted-in member of every non-archived pet for each item due in
-- [from_on, to_on]. Existing reminders are left alone (idempotent).
INSERT INTO reminders (user_id, pet_id, kind, source_id, due_on, title)
SELECT m.user_id, c.pet_id, c.kind, c.source_id, c.due_on, c.title
FROM (
    SELECT v.pet_id, 'vaccination'::text AS kind, v.id AS source_id, v.next_due_on AS due_on, v.vaccine AS title
    FROM vaccinations v
    WHERE v.next_due_on BETWEEN @from_on::date AND @to_on::date
    UNION ALL
    SELECT vi.pet_id, 'follow_up'::text, vi.id, vi.follow_up_on, ''::text
    FROM visits vi
    WHERE vi.follow_up_on BETWEEN @from_on::date AND @to_on::date
    UNION ALL
    SELECT vi.pet_id, 'medication_end'::text, t.id, t.end_on, t.medication
    FROM treatments t JOIN visits vi ON vi.id = t.visit_id
    WHERE t.end_on BETWEEN @from_on::date AND @to_on::date
) c
JOIN pets p ON p.id = c.pet_id AND p.archived_at IS NULL
JOIN pet_members m ON m.pet_id = c.pet_id AND m.reminders_enabled
ON CONFLICT (user_id, kind, source_id, due_on) DO NOTHING;

-- name: ClaimReminderEmails :many
-- Marks up to row_limit unsent, active reminders as emailed and returns them with what the email needs.
-- FOR UPDATE SKIP LOCKED plus the emailed_at marker mean two workers never claim the same reminder.
WITH claimed AS (
    UPDATE reminders r
    SET emailed_at = now(), updated_at = now()
    WHERE r.id IN (
        SELECT q.id FROM reminders q
        WHERE q.emailed_at IS NULL
          AND q.dismissed_at IS NULL
          AND (q.snoozed_until IS NULL OR q.snoozed_until <= now())
          AND q.id <> ALL(@skip_ids::uuid[])
        ORDER BY q.created_at, q.id
        LIMIT @row_limit
        FOR UPDATE SKIP LOCKED
    )
    RETURNING r.id, r.user_id, r.pet_id, r.kind, r.due_on, r.title
)
SELECT c.id, c.user_id, c.pet_id, c.kind, c.due_on, c.title, u.email, p.name AS pet_name
FROM claimed c
JOIN users u ON u.id = c.user_id
JOIN pets p ON p.id = c.pet_id
ORDER BY c.due_on, c.id;

-- name: UnclaimReminderEmail :exec
UPDATE reminders SET emailed_at = NULL, updated_at = now() WHERE id = @id;
