-- name: UpsertPushDevice :one
-- Registers a device token for a user. An existing token moves to the caller (same device, new login).
INSERT INTO push_devices (user_id, platform, token)
VALUES (@user_id, @platform, @token)
ON CONFLICT (token) DO UPDATE
    SET user_id = EXCLUDED.user_id, platform = EXCLUDED.platform, updated_at = now()
RETURNING *;

-- name: DeletePushDeviceForUser :execrows
DELETE FROM push_devices WHERE id = @id AND user_id = @user_id;

-- name: ListPushDevicesByUser :many
SELECT * FROM push_devices WHERE user_id = @user_id ORDER BY created_at, id;

-- name: DeletePushDevice :exec
-- Used by the sender when FCM or APNs say the token is no longer valid (BR-29).
DELETE FROM push_devices WHERE id = @id;
