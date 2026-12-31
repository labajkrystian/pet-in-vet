-- Push devices (BR-29). One row per device token. The token is unique: registering a token that
-- already exists moves it to the caller, so a phone shared by two accounts only pushes to the latest one.
-- Rows are deleted when the user is deleted, on unregister, and when FCM or APNs report the token invalid.
CREATE TABLE push_devices (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    platform    text        NOT NULL,
    token       text        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT push_devices_platform_valid CHECK (platform IN ('ios', 'android')),
    CONSTRAINT push_devices_token_unique UNIQUE (token)
);
CREATE INDEX push_devices_user_idx ON push_devices (user_id);
