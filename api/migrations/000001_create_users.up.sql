-- Accounts. Passwords are stored only as Argon2id hashes (PHC string format).
CREATE TABLE users (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    email         text        NOT NULL,
    password_hash text        NOT NULL,
    display_name  text        NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_email_not_blank CHECK (btrim(email) <> ''),
    CONSTRAINT users_password_hash_not_blank CHECK (password_hash <> '')
);

-- Emails are unique regardless of case; lookups use lower(email).
CREATE UNIQUE INDEX users_email_lower_key ON users (lower(email));
