-- name: InsertVaccination :one
INSERT INTO vaccinations (pet_id, visit_id, vaccine, given_on, batch_number, next_due_on, created_by, updated_by)
VALUES (@pet_id, @visit_id, @vaccine, @given_on, @batch_number, @next_due_on, @user_id, @user_id)
RETURNING *;

-- name: GetVaccinationForPet :one
SELECT * FROM vaccinations WHERE id = @id AND pet_id = @pet_id;

-- name: ListVaccinationsForPet :many
SELECT * FROM vaccinations
WHERE pet_id = @pet_id
  AND (sqlc.narg('after_given_on')::date IS NULL
       OR (given_on, id) < (sqlc.narg('after_given_on')::date, sqlc.narg('after_id')::uuid))
ORDER BY given_on DESC, id DESC
LIMIT @row_limit;

-- name: UpdateVaccination :one
UPDATE vaccinations
SET visit_id = @visit_id, vaccine = @vaccine, given_on = @given_on, batch_number = @batch_number,
    next_due_on = @next_due_on, updated_by = @user_id, updated_at = now()
WHERE id = @id AND pet_id = @pet_id
RETURNING *;

-- name: DeleteVaccination :execrows
DELETE FROM vaccinations WHERE id = @id AND pet_id = @pet_id;
