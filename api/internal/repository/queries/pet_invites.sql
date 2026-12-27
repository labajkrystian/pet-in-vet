-- name: ListPetMembers :many
SELECT m.user_id, u.email, u.display_name, m.role, m.created_at
FROM pet_members m
JOIN users u ON u.id = m.user_id
WHERE m.pet_id = @pet_id
ORDER BY m.created_at, m.user_id;

-- name: PetMemberEmailExists :one
SELECT EXISTS (
    SELECT 1 FROM pet_members m JOIN users u ON u.id = m.user_id
    WHERE m.pet_id = @pet_id AND lower(u.email) = @email
);

-- name: LockPetOwners :many
SELECT user_id FROM pet_members
WHERE pet_id = @pet_id AND role = 'owner'
FOR UPDATE;

-- name: GetPetMemberRole :one
SELECT role FROM pet_members
WHERE pet_id = @pet_id AND user_id = @user_id;

-- name: UpdatePetMemberRole :execrows
UPDATE pet_members
SET role = @role, updated_by = @actor_id, updated_at = now()
WHERE pet_id = @pet_id AND user_id = @user_id;

-- name: DeletePetMember :execrows
DELETE FROM pet_members
WHERE pet_id = @pet_id AND user_id = @user_id;

-- name: GetPetMemberView :one
SELECT m.user_id, u.email, u.display_name, m.role, m.created_at
FROM pet_members m
JOIN users u ON u.id = m.user_id
WHERE m.pet_id = @pet_id AND m.user_id = @user_id;

-- name: RevokePendingPetInvitesForEmail :exec
UPDATE pet_invites
SET revoked_at = @now, updated_at = now()
WHERE pet_id = @pet_id AND email = @email AND accepted_at IS NULL AND revoked_at IS NULL;

-- name: InsertPetInvite :one
INSERT INTO pet_invites (pet_id, email, role, token_hash, expires_at, created_by)
VALUES (@pet_id, @email, @role, @token_hash, @expires_at, @created_by)
RETURNING *;

-- name: ListPendingPetInvites :many
SELECT * FROM pet_invites
WHERE pet_id = @pet_id AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > @now
ORDER BY created_at DESC, id DESC;

-- name: RevokePetInvite :execrows
UPDATE pet_invites
SET revoked_at = @now, updated_at = now()
WHERE id = @id AND pet_id = @pet_id AND accepted_at IS NULL AND revoked_at IS NULL;

-- name: GetPetInviteByTokenHashForUpdate :one
SELECT * FROM pet_invites
WHERE token_hash = @token_hash
FOR UPDATE;

-- name: MarkPetInviteAccepted :exec
UPDATE pet_invites
SET accepted_at = @now, accepted_by = @user_id, updated_at = now()
WHERE id = @id;

-- name: InsertPetMemberIfAbsent :execrows
INSERT INTO pet_members (pet_id, user_id, role, created_by, updated_by)
VALUES (@pet_id, @user_id, @role, @actor_id, @actor_id)
ON CONFLICT (pet_id, user_id) DO NOTHING;
