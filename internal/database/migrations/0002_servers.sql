CREATE TABLE servers (
    id                    bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name                  text NOT NULL,
    enrollment_token_hash bytea UNIQUE,
    enrollment_expires_at timestamptz,
    public_key            bytea,
    next_public_key       bytea,
    system                jsonb,
    agent_version         text NOT NULL DEFAULT '',
    capabilities          text[] NOT NULL DEFAULT '{}',
    metrics               jsonb,
    last_seen_at          timestamptz,
    created_at            timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX servers_name_key ON servers (lower(name));

-- One row per server and minute. Memory and disk are percentages.
CREATE TABLE server_metrics (
    server_id   bigint NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    recorded_at timestamptz NOT NULL,
    cpu         real NOT NULL,
    memory      real NOT NULL,
    disk        real NOT NULL,
    network_rx  bigint NOT NULL,
    network_tx  bigint NOT NULL,
    PRIMARY KEY (server_id, recorded_at)
);
CREATE INDEX server_metrics_recorded_at_idx ON server_metrics (recorded_at);

-- History outlives the server it was about.
ALTER TABLE tasks ADD COLUMN server_id bigint REFERENCES servers (id) ON DELETE SET NULL;
CREATE INDEX tasks_server_id_idx ON tasks (server_id, id) WHERE server_id IS NOT NULL;
