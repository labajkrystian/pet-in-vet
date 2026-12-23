-- Email verification and password reset tokens (BR-05). Only a SHA-256 hash of the opaque token is stored.
-- A token works once (used_at) and expires (expires_at).
ALTER TABLE users ADD COLUMN email_verified_at timestamptz;

CREATE TABLE email_tokens (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    purpose    text        NOT NULL,
    token_hash bytea       NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    used_at    timestamptz,
    CONSTRAINT email_tokens_purpose_valid CHECK (purpose IN ('verify_email', 'reset_password')),
    CONSTRAINT email_tokens_token_hash_key UNIQUE (token_hash),
    CONSTRAINT email_tokens_token_hash_sha256 CHECK (octet_length(token_hash) = 32),
    CONSTRAINT email_tokens_expires_after_created CHECK (expires_at > created_at)
);

CREATE INDEX email_tokens_user_purpose_idx ON email_tokens (user_id, purpose);
