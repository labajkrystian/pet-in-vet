-- name: CreateRefreshToken :one
INSERT INTO refresh_tokens (user_id, family_id, token_hash, expires_at)
VALUES (@user_id, @family_id, @token_hash, @expires_at)
RETURNING *;

-- name: GetRefreshTokenByHash :one
SELECT * FROM refresh_tokens
WHERE token_hash = @token_hash;

-- Marks a token as used. Only succeeds once: a second call returns no rows, which callers treat as reuse.
-- name: RevokeRefreshToken :one
UPDATE refresh_tokens
SET revoked_at = now(), replaced_by = sqlc.narg(replaced_by)
WHERE id = @id AND revoked_at IS NULL
RETURNING *;

-- name: RevokeRefreshTokenFamily :execrows
UPDATE refresh_tokens
SET revoked_at = now()
WHERE family_id = @family_id AND revoked_at IS NULL;

-- name: RevokeUserRefreshTokens :execrows
UPDATE refresh_tokens
SET revoked_at = now()
WHERE user_id = @user_id AND revoked_at IS NULL;
