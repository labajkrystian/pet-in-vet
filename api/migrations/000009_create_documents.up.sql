-- Documents (BR-22, BR-24): metadata of files kept in object storage (ADR-005). The file itself never touches the
-- database; storage_key points at it. A document belongs to a pet and optionally to a visit; deleting the visit
-- keeps the document (visit_id is cleared). created_by/updated_by record who changed the row (BR-12).
CREATE TABLE documents (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    pet_id       uuid        NOT NULL REFERENCES pets (id) ON DELETE CASCADE,
    visit_id     uuid        REFERENCES visits (id) ON DELETE SET NULL,
    kind         text        NOT NULL,
    filename     text        NOT NULL,
    content_type text        NOT NULL,
    size_bytes   bigint      NOT NULL,
    storage_key  text        NOT NULL UNIQUE,
    created_by   uuid        NOT NULL REFERENCES users (id),
    updated_by   uuid        NOT NULL REFERENCES users (id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT documents_kind_valid CHECK (kind IN ('invoice', 'lab', 'imaging', 'other')),
    CONSTRAINT documents_size_valid CHECK (size_bytes > 0 AND size_bytes <= 20971520),
    CONSTRAINT documents_filename_not_blank CHECK (btrim(filename) <> '')
);
CREATE INDEX documents_pet_idx ON documents (pet_id, created_at DESC, id DESC);
CREATE INDEX documents_visit_idx ON documents (visit_id) WHERE visit_id IS NOT NULL;
