-- Reminders (BR-25 to BR-28). The daily worker creates one reminder per opted-in pet member for each due
-- vaccination (next_due_on), visit follow-up (follow_up_on) and medication end (treatments.end_on).
-- UNIQUE (user_id, kind, source_id, due_on) makes generation idempotent, so a second run or a second
-- worker never creates the same reminder twice (BR-26). emailed_at is set when a worker claims the
-- reminder for sending, so it is never emailed twice.
ALTER TABLE pet_members ADD COLUMN reminders_enabled boolean NOT NULL DEFAULT true;

CREATE TABLE reminders (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    pet_id         uuid        NOT NULL REFERENCES pets (id) ON DELETE CASCADE,
    kind           text        NOT NULL,
    source_id      uuid        NOT NULL,
    due_on         date        NOT NULL,
    title          text        NOT NULL DEFAULT '',
    emailed_at     timestamptz,
    dismissed_at   timestamptz,
    snoozed_until  timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT reminders_kind_valid CHECK (kind IN ('vaccination', 'follow_up', 'medication_end')),
    CONSTRAINT reminders_unique UNIQUE (user_id, kind, source_id, due_on)
);
CREATE INDEX reminders_user_due_idx ON reminders (user_id, due_on);
CREATE INDEX reminders_unsent_idx ON reminders (created_at, id) WHERE emailed_at IS NULL;
