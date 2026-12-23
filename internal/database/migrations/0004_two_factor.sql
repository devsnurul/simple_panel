ALTER TABLE users
    ADD COLUMN totp_secret    bytea, -- encrypted; set but not enabled while being set up
    ADD COLUMN totp_enabled   boolean NOT NULL DEFAULT false,
    ADD COLUMN totp_last_step bigint NOT NULL DEFAULT 0, -- a code works once
    ADD COLUMN totp_failures  integer NOT NULL DEFAULT 0,
    ADD COLUMN totp_failed_at timestamptz,
    ADD CHECK (NOT totp_enabled OR totp_secret IS NOT NULL);

CREATE TABLE recovery_codes (
    user_id   bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    code_hash bytea NOT NULL,
    PRIMARY KEY (user_id, code_hash)
);

ALTER TABLE sessions
    ADD COLUMN id         bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
    ADD COLUMN ip         inet,
    ADD COLUMN user_agent text NOT NULL DEFAULT '';
