-- name: InsertClinic :one
INSERT INTO clinics (owner_user_id, name, address, phone, email, created_by, updated_by)
VALUES (@user_id, @name, @address, @phone, @email, @user_id, @user_id)
RETURNING *;

-- name: GetClinicForOwner :one
SELECT * FROM clinics WHERE id = @id AND owner_user_id = @user_id;

-- name: ListClinicsForOwner :many
SELECT * FROM clinics
WHERE owner_user_id = @user_id
  AND (sqlc.narg('after_created_at')::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg('after_created_at')::timestamptz, sqlc.narg('after_id')::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @row_limit;

-- name: UpdateClinic :one
UPDATE clinics
SET name = @name, address = @address, phone = @phone, email = @email, updated_by = @user_id, updated_at = now()
WHERE id = @id AND owner_user_id = @user_id
RETURNING *;

-- name: DeleteClinic :execrows
DELETE FROM clinics WHERE id = @id AND owner_user_id = @user_id;

-- name: InsertVet :one
INSERT INTO vets (owner_user_id, clinic_id, name, phone, email, created_by, updated_by)
VALUES (@user_id, @clinic_id, @name, @phone, @email, @user_id, @user_id)
RETURNING *;

-- name: GetVetForOwner :one
SELECT * FROM vets WHERE id = @id AND owner_user_id = @user_id;

-- name: ListVetsForOwner :many
SELECT * FROM vets
WHERE owner_user_id = @user_id
  AND (sqlc.narg('clinic_id')::uuid IS NULL OR clinic_id = sqlc.narg('clinic_id')::uuid)
  AND (sqlc.narg('after_created_at')::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg('after_created_at')::timestamptz, sqlc.narg('after_id')::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @row_limit;

-- name: UpdateVet :one
UPDATE vets
SET name = @name, phone = @phone, email = @email, updated_by = @user_id, updated_at = now()
WHERE id = @id AND owner_user_id = @user_id
RETURNING *;

-- name: DeleteVet :execrows
DELETE FROM vets WHERE id = @id AND owner_user_id = @user_id;
