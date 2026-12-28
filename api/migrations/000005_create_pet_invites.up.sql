-- Invites to join a pet (ADR-008, BR-11). Only the hash of the token is stored; the emailed link carries the token.
-- An invite is pending until accepted_at or revoked_at is set or expires_at passes.
CREATE TABLE pet_invites (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    pet_id      uuid        NOT NULL REFERENCES pets (id) ON DELETE CASCADE,
    email       text        NOT NULL,
    role        text        NOT NULL,
    token_hash  bytea       NOT NULL UNIQUE,
    expires_at  timestamptz NOT NULL,
    accepted_at timestamptz,
    accepted_by uuid        REFERENCES users (id) ON DELETE SET NULL,
    revoked_at  timestamptz,
    created_by  uuid        NOT NULL REFERENCES users (id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pet_invites_role_valid CHECK (role IN ('owner', 'editor', 'viewer')),
    CONSTRAINT pet_invites_email_lower CHECK (email = lower(email))
);

CREATE INDEX pet_invites_pet_id_idx ON pet_invites (pet_id);
