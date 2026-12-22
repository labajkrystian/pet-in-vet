-- name: CreateEmailToken :one
INSERT INTO email_tokens (user_id, purpose, token_hash, expires_at)
VALUES (@user_id, @purpose, @token_hash, @expires_at)
RETURNING *;

-- Marks a live token as used and returns it. Succeeds once: an unknown, expired or used token returns no rows.
-- name: ConsumeEmailToken :one
UPDATE email_tokens
SET used_at = sqlc.arg(now)::timestamptz
WHERE token_hash = @token_hash AND purpose = @purpose AND used_at IS NULL AND expires_at > sqlc.arg(now)::timestamptz
RETURNING *;

-- A new link replaces earlier unused ones.
-- name: InvalidateEmailTokens :execrows
UPDATE email_tokens
SET used_at = sqlc.arg(now)::timestamptz
WHERE user_id = @user_id AND purpose = @purpose AND used_at IS NULL;
