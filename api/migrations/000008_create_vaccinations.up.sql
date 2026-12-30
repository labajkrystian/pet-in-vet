-- Vaccinations belong to a pet (BR-19) and may link to a visit of the same pet (BR-81). Hard deleted (BR-13).
-- Deleting the visit keeps the vaccination and clears the link. Dates are date-only (ADR-010).
-- created_by/updated_by record who changed the row (BR-12).
CREATE TABLE vaccinations (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    pet_id       uuid        NOT NULL REFERENCES pets (id) ON DELETE CASCADE,
    visit_id     uuid        REFERENCES visits (id) ON DELETE SET NULL,
    vaccine      text        NOT NULL,
    given_on     date        NOT NULL,
    batch_number text        NOT NULL DEFAULT '',
    next_due_on  date,
    created_by   uuid        NOT NULL REFERENCES users (id),
    updated_by   uuid        NOT NULL REFERENCES users (id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT vaccinations_vaccine_not_blank CHECK (btrim(vaccine) <> ''),
    CONSTRAINT vaccinations_next_due_not_before_given CHECK (next_due_on IS NULL OR next_due_on >= given_on)
);
CREATE INDEX vaccinations_pet_idx ON vaccinations (pet_id, given_on DESC, id DESC);
CREATE INDEX vaccinations_visit_idx ON vaccinations (visit_id) WHERE visit_id IS NOT NULL;
CREATE INDEX vaccinations_next_due_idx ON vaccinations (next_due_on) WHERE next_due_on IS NOT NULL;
