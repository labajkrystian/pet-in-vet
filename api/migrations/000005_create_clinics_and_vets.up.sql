-- Clinics and vets are a personal directory: owned by the user who created them (BR-14).
-- A vet belongs to one clinic. Hard deleted; deleting a clinic takes its vets with it (BR-13).
CREATE TABLE clinics (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_user_id uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name          text        NOT NULL,
    address       text        NOT NULL DEFAULT '',
    phone         text        NOT NULL DEFAULT '',
    email         text        NOT NULL DEFAULT '',
    created_by    uuid        NOT NULL REFERENCES users (id),
    updated_by    uuid        NOT NULL REFERENCES users (id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT clinics_name_not_blank CHECK (btrim(name) <> '')
);
CREATE INDEX clinics_owner_idx ON clinics (owner_user_id, created_at DESC, id DESC);

CREATE TABLE vets (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_user_id uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    clinic_id     uuid        NOT NULL REFERENCES clinics (id) ON DELETE CASCADE,
    name          text        NOT NULL,
    phone         text        NOT NULL DEFAULT '',
    email         text        NOT NULL DEFAULT '',
    created_by    uuid        NOT NULL REFERENCES users (id),
    updated_by    uuid        NOT NULL REFERENCES users (id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT vets_name_not_blank CHECK (btrim(name) <> '')
);
CREATE INDEX vets_owner_idx ON vets (owner_user_id, created_at DESC, id DESC);
CREATE INDEX vets_clinic_idx ON vets (clinic_id);
