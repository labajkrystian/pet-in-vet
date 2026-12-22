-- Pets belong to their members (pet_members), not to one account (ADR-008).
-- Pets are archived, never deleted (BR-13). created_by/updated_by record who changed the row (BR-12).
CREATE TABLE pets (
    id                 uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    name               text        NOT NULL,
    species            text        NOT NULL,
    breed              text        NOT NULL DEFAULT '',
    sex                text        NOT NULL DEFAULT 'unknown',
    birth_on           date,
    microchip          text        NOT NULL DEFAULT '',
    allergies          text        NOT NULL DEFAULT '',
    chronic_conditions text        NOT NULL DEFAULT '',
    archived_at        timestamptz,
    created_by         uuid        NOT NULL REFERENCES users (id),
    updated_by         uuid        NOT NULL REFERENCES users (id),
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pets_name_not_blank CHECK (btrim(name) <> ''),
    CONSTRAINT pets_species_not_blank CHECK (btrim(species) <> ''),
    CONSTRAINT pets_sex_valid CHECK (sex IN ('unknown', 'male', 'female'))
);

CREATE TABLE pet_members (
    pet_id     uuid        NOT NULL REFERENCES pets (id) ON DELETE CASCADE,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role       text        NOT NULL,
    created_by uuid        NOT NULL REFERENCES users (id),
    updated_by uuid        NOT NULL REFERENCES users (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (pet_id, user_id),
    CONSTRAINT pet_members_role_valid CHECK (role IN ('owner', 'editor', 'viewer'))
);

-- Every pet-scoped query joins pet_members by user.
CREATE INDEX pet_members_user_id_idx ON pet_members (user_id);
