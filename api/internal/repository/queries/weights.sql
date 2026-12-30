-- name: InsertWeightEntry :one
INSERT INTO weight_entries (pet_id, visit_id, measured_on, weight_grams, created_by, updated_by)
VALUES (@pet_id, @visit_id, @measured_on, @weight_grams, @user_id, @user_id)
RETURNING *;

-- name: GetWeightEntryForPet :one
SELECT * FROM weight_entries WHERE id = @id AND pet_id = @pet_id;

-- name: ListWeightEntriesForPet :many
SELECT * FROM weight_entries
WHERE pet_id = @pet_id
  AND (sqlc.narg('after_measured_on')::date IS NULL
       OR (measured_on, id) < (sqlc.narg('after_measured_on')::date, sqlc.narg('after_id')::uuid))
ORDER BY measured_on DESC, id DESC
LIMIT @row_limit;

-- name: UpdateWeightEntry :one
UPDATE weight_entries
SET visit_id = @visit_id, measured_on = @measured_on, weight_grams = @weight_grams, updated_by = @user_id, updated_at = now()
WHERE id = @id AND pet_id = @pet_id
RETURNING *;

-- name: DeleteWeightEntry :execrows
DELETE FROM weight_entries WHERE id = @id AND pet_id = @pet_id;
