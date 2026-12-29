-- Visits belong to a pet (BR-15); treatments belong to a visit (BR-17). Hard deleted (BR-13): deleting a visit
-- takes its treatments with it. Money is integer minor units plus an ISO 4217 code (BR-16, ADR-010).
-- Dates are date-only (no time zone). created_by/updated_by record who changed the row (BR-12).
CREATE TABLE visits (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    pet_id        uuid        NOT NULL REFERENCES pets (id) ON DELETE CASCADE,
    visited_on    date        NOT NULL,
    clinic_id     uuid        REFERENCES clinics (id) ON DELETE SET NULL,
    vet_id        uuid        REFERENCES vets (id) ON DELETE SET NULL,
    reason        text        NOT NULL DEFAULT '',
    type          text        NOT NULL,
    diagnosis     text        NOT NULL DEFAULT '',
    notes         text        NOT NULL DEFAULT '',
    cost_minor    bigint,
    cost_currency text,
    follow_up_on  date,
    created_by    uuid        NOT NULL REFERENCES users (id),
    updated_by    uuid        NOT NULL REFERENCES users (id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT visits_type_valid CHECK (type IN ('check-up', 'illness', 'injury', 'surgery', 'dental', 'emergency')),
    CONSTRAINT visits_cost_nonnegative CHECK (cost_minor IS NULL OR cost_minor >= 0),
    CONSTRAINT visits_cost_pair CHECK ((cost_minor IS NULL) = (cost_currency IS NULL)),
    CONSTRAINT visits_currency_format CHECK (cost_currency IS NULL OR cost_currency ~ '^[A-Z]{3}$'),
    CONSTRAINT visits_follow_up_not_before_visit CHECK (follow_up_on IS NULL OR follow_up_on >= visited_on)
);
CREATE INDEX visits_pet_idx ON visits (pet_id, visited_on DESC, id DESC);
CREATE INDEX visits_follow_up_idx ON visits (follow_up_on) WHERE follow_up_on IS NOT NULL;

CREATE TABLE treatments (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    visit_id     uuid        NOT NULL REFERENCES visits (id) ON DELETE CASCADE,
    medication   text        NOT NULL,
    dosage       text        NOT NULL DEFAULT '',
    frequency    text        NOT NULL DEFAULT '',
    start_on     date,
    end_on       date,
    instructions text        NOT NULL DEFAULT '',
    created_by   uuid        NOT NULL REFERENCES users (id),
    updated_by   uuid        NOT NULL REFERENCES users (id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT treatments_medication_not_blank CHECK (btrim(medication) <> ''),
    CONSTRAINT treatments_end_not_before_start CHECK (start_on IS NULL OR end_on IS NULL OR end_on >= start_on)
);
CREATE INDEX treatments_visit_idx ON treatments (visit_id, created_at, id);
CREATE INDEX treatments_end_idx ON treatments (end_on) WHERE end_on IS NOT NULL;
