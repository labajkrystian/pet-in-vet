-- name: ListRemindersForUser :many
-- The caller's active reminders: not dismissed, not snoozed into the future, for pets they still belong to (BR-09, BR-28).
SELECT r.id, r.pet_id, p.name AS pet_name, r.kind, r.due_on, r.title, r.dismissed_at, r.snoozed_until, r.created_at
FROM reminders r
JOIN pets p ON p.id = r.pet_id
JOIN pet_members m ON m.pet_id = r.pet_id AND m.user_id = r.user_id
WHERE r.user_id = @user_id
  AND r.dismissed_at IS NULL
  AND (r.snoozed_until IS NULL OR r.snoozed_until <= now())
  AND (sqlc.narg('after_due_on')::date IS NULL
       OR (r.due_on, r.id) > (sqlc.narg('after_due_on')::date, sqlc.narg('after_id')::uuid))
ORDER BY r.due_on, r.id
LIMIT @row_limit;

-- name: UpdateReminderForUser :one
-- Dismisses or snoozes the caller's own reminder. set_dismissed / set_snooze say which change was requested.
UPDATE reminders r
SET dismissed_at = CASE WHEN @set_dismissed::boolean THEN now() ELSE r.dismissed_at END,
    snoozed_until = CASE WHEN @set_snooze::boolean THEN sqlc.narg('snoozed_until')::timestamptz ELSE r.snoozed_until END,
    updated_at = now()
FROM pets p
WHERE r.id = @id AND r.user_id = @user_id AND p.id = r.pet_id
  AND EXISTS (SELECT 1 FROM pet_members m WHERE m.pet_id = r.pet_id AND m.user_id = r.user_id)
RETURNING r.id, r.pet_id, p.name AS pet_name, r.kind, r.due_on, r.title, r.dismissed_at, r.snoozed_until, r.created_at;
