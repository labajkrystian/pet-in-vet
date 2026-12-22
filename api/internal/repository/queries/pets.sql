-- name: InsertPet :one
INSERT INTO pets (name, species, breed, sex, birth_on, microchip, allergies, chronic_conditions, created_by, updated_by)
VALUES (@name, @species, @breed, @sex, @birth_on, @microchip, @allergies, @chronic_conditions, @user_id, @user_id)
RETURNING *;

-- name: InsertPetMember :exec
INSERT INTO pet_members (pet_id, user_id, role, created_by, updated_by)
VALUES (@pet_id, @user_id, @role, @actor_id, @actor_id);

-- name: GetPetForMember :one
SELECT sqlc.embed(p), m.role
FROM pets p
JOIN pet_members m ON m.pet_id = p.id
WHERE p.id = @pet_id AND m.user_id = @user_id;

-- name: ListPetsForMember :many
SELECT sqlc.embed(p), m.role
FROM pets p
JOIN pet_members m ON m.pet_id = p.id
WHERE m.user_id = @user_id
  AND (@include_archived::boolean OR p.archived_at IS NULL)
  AND (sqlc.narg('after_created_at')::timestamptz IS NULL
       OR (p.created_at, p.id) < (sqlc.narg('after_created_at')::timestamptz, sqlc.narg('after_id')::uuid))
ORDER BY p.created_at DESC, p.id DESC
LIMIT @row_limit;

-- name: UpdatePet :one
UPDATE pets
SET name = @name, species = @species, breed = @breed, sex = @sex, birth_on = @birth_on,
    microchip = @microchip, allergies = @allergies, chronic_conditions = @chronic_conditions,
    updated_by = @user_id, updated_at = now()
WHERE id = @id
RETURNING *;

-- name: ArchivePet :exec
UPDATE pets
SET archived_at = COALESCE(archived_at, now()), updated_by = @user_id, updated_at = now()
WHERE id = @id;
