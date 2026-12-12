-- +goose Up
DROP TABLE visits;

CREATE TABLE rooms (
    key                TEXT NOT NULL PRIMARY KEY,
    owner_id           TEXT NOT NULL,
    owner_identity_key BLOB NOT NULL,
    max_participants   INTEGER NOT NULL CHECK (max_participants BETWEEN 2 AND 16),
    is_open            INTEGER NOT NULL DEFAULT 1,
    last_seq           INTEGER NOT NULL DEFAULT 0,
    stored_bytes       INTEGER NOT NULL DEFAULT 0,
    created_at         TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_activity_at   TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX rooms_owner ON rooms (owner_id);
CREATE INDEX rooms_activity ON rooms (last_activity_at);

CREATE TABLE members (
    room_key     TEXT NOT NULL REFERENCES rooms (key) ON DELETE CASCADE,
    machine_id   TEXT NOT NULL,
    identity_key BLOB NOT NULL,
    status       TEXT NOT NULL CHECK (status IN ('member', 'pending', 'waiting', 'allowed', 'banned')),
    -- Set on every transition to member; a member's stream only shows seq > joined_seq.
    joined_seq   INTEGER,
    user_name    TEXT,
    alias        TEXT,
    accepted_by  TEXT,
    updated_at   TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (room_key, machine_id)
);

CREATE TABLE events (
    room_key   TEXT NOT NULL REFERENCES rooms (key) ON DELETE CASCADE,
    seq        INTEGER NOT NULL,
    type       TEXT NOT NULL,
    -- NULL: every member. Otherwise a JSON array of the machine ids that may see it.
    audience   TEXT,
    payload    TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (room_key, seq)
);

-- The highest key-exchange epoch each member has offered each peer. A sender may not
-- reuse or go below its own last epoch, nor below the pair's highest; the 409 carries the
-- pair's highest so a peer that lost its local state can jump past it.
CREATE TABLE kx_epochs (
    room_key TEXT NOT NULL REFERENCES rooms (key) ON DELETE CASCADE,
    from_id  TEXT NOT NULL,
    to_id    TEXT NOT NULL,
    epoch    INTEGER NOT NULL,
    PRIMARY KEY (room_key, from_id, to_id)
);

-- Request nonces seen inside the signature skew window. Persisted (not in memory) so a
-- request captured before a restart can't be replayed after it.
CREATE TABLE auth_nonces (
    machine_id TEXT NOT NULL,
    nonce      BLOB NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    PRIMARY KEY (machine_id, nonce)
);
CREATE INDEX auth_nonces_expiry ON auth_nonces (expires_at);

-- +goose Down
DROP TABLE auth_nonces;
DROP TABLE kx_epochs;
DROP TABLE events;
DROP TABLE members;
DROP TABLE rooms;
CREATE TABLE visits (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    visited_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
