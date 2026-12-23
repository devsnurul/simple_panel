CREATE TABLE mcp_settings (
    singleton      boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    enabled        boolean NOT NULL DEFAULT false,
    disabled_tools text[] NOT NULL DEFAULT '{}'
);
INSERT INTO mcp_settings DEFAULT VALUES;

-- AI applications. They register themselves, so everything here is their own claim,
-- except that an https client_id proves control of that address.
CREATE TABLE mcp_clients (
    client_id     text PRIMARY KEY,
    name          text NOT NULL,
    redirect_uris text[] NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

-- One user's permission for one client.
CREATE TABLE mcp_grants (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id      bigint NOT NULL REFERENCES users (id),
    client_id    text NOT NULL REFERENCES mcp_clients (client_id),
    resource     text NOT NULL,
    server_ids   bigint[], -- null means every server the user may see
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    revoked_at   timestamptz
);
CREATE INDEX mcp_grants_user_id_idx ON mcp_grants (user_id);
CREATE INDEX mcp_grants_client_id_idx ON mcp_grants (client_id);

CREATE TABLE mcp_tokens (
    token_hash     bytea PRIMARY KEY,
    grant_id       bigint NOT NULL REFERENCES mcp_grants (id) ON DELETE CASCADE,
    kind           text NOT NULL CHECK (kind IN ('code', 'access', 'refresh')),
    expires_at     timestamptz NOT NULL,
    used_at        timestamptz, -- codes and refresh tokens work once
    code_challenge text,
    redirect_uri   text
);
CREATE INDEX mcp_tokens_grant_id_idx ON mcp_tokens (grant_id);

-- Names and IDs are copied so that the record outlives what it describes.
CREATE TABLE mcp_activity (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    created_at  timestamptz NOT NULL DEFAULT now(),
    user_id     bigint NOT NULL REFERENCES users (id),
    grant_id    bigint NOT NULL,
    client_name text NOT NULL,
    tool        text NOT NULL,
    category    text NOT NULL,
    server_id   bigint,
    approval    text NOT NULL,
    status      text NOT NULL CHECK (status IN ('succeeded', 'failed', 'denied')),
    task_id     bigint,
    input       jsonb NOT NULL,
    result      text NOT NULL,
    error       text NOT NULL,
    duration_ms integer NOT NULL
);
CREATE INDEX mcp_activity_created_at_idx ON mcp_activity (created_at);
CREATE INDEX mcp_activity_user_id_idx ON mcp_activity (user_id, id);
