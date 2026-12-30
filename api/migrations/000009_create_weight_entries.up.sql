-- Weight is stored as integer grams (BR-20, ADR-010). An entry belongs to a pet and may link to the visit it was
-- taken at. Deleting the visit keeps the measurement (visit_id is cleared). Hard deleted (BR-13).
CREATE TABLE weight_entries (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    pet_id       uuid        NOT NULL REFERENCES pets (id) ON DELETE CASCADE,
    visit_id     uuid        REFERENCES visits (id) ON DELETE SET NULL,
    measured_on  date        NOT NULL,
    weight_grams integer     NOT NULL,
    created_by   uuid        NOT NULL REFERENCES users (id),
    updated_by   uuid        NOT NULL REFERENCES users (id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT weight_entries_positive CHECK (weight_grams > 0)
);
CREATE INDEX weight_entries_pet_idx ON weight_entries (pet_id, measured_on DESC, id DESC);
