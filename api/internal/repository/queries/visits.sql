-- name: InsertVisit :one
INSERT INTO visits (pet_id, visited_on, clinic_id, vet_id, reason, type, diagnosis, notes, cost_minor, cost_currency, follow_up_on, created_by, updated_by)
VALUES (@pet_id, @visited_on, @clinic_id, @vet_id, @reason, @type, @diagnosis, @notes, @cost_minor, @cost_currency, @follow_up_on, @user_id, @user_id)
RETURNING *;

-- name: GetVisitForPet :one
SELECT * FROM visits WHERE id = @id AND pet_id = @pet_id;

-- name: ListVisitsForPet :many
SELECT * FROM visits
WHERE pet_id = @pet_id
  AND (sqlc.narg('after_visited_on')::date IS NULL
       OR (visited_on, id) < (sqlc.narg('after_visited_on')::date, sqlc.narg('after_id')::uuid))
ORDER BY visited_on DESC, id DESC
LIMIT @row_limit;

-- name: UpdateVisit :one
UPDATE visits
SET visited_on = @visited_on, clinic_id = @clinic_id, vet_id = @vet_id, reason = @reason, type = @type,
    diagnosis = @diagnosis, notes = @notes, cost_minor = @cost_minor, cost_currency = @cost_currency,
    follow_up_on = @follow_up_on, updated_by = @user_id, updated_at = now()
WHERE id = @id AND pet_id = @pet_id
RETURNING *;

-- name: DeleteVisit :execrows
DELETE FROM visits WHERE id = @id AND pet_id = @pet_id;

-- name: InsertTreatment :one
INSERT INTO treatments (visit_id, medication, dosage, frequency, start_on, end_on, instructions, created_by, updated_by)
VALUES (@visit_id, @medication, @dosage, @frequency, @start_on, @end_on, @instructions, @user_id, @user_id)
RETURNING *;

-- name: GetTreatmentForVisit :one
SELECT * FROM treatments WHERE id = @id AND visit_id = @visit_id;

-- name: ListTreatmentsForVisit :many
SELECT * FROM treatments
WHERE visit_id = @visit_id
  AND (sqlc.narg('after_created_at')::timestamptz IS NULL
       OR (created_at, id) > (sqlc.narg('after_created_at')::timestamptz, sqlc.narg('after_id')::uuid))
ORDER BY created_at ASC, id ASC
LIMIT @row_limit;

-- name: UpdateTreatment :one
UPDATE treatments
SET medication = @medication, dosage = @dosage, frequency = @frequency, start_on = @start_on, end_on = @end_on,
    instructions = @instructions, updated_by = @user_id, updated_at = now()
WHERE id = @id AND visit_id = @visit_id
RETURNING *;

-- name: DeleteTreatment :execrows
DELETE FROM treatments WHERE id = @id AND visit_id = @visit_id;
