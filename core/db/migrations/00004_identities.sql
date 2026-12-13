-- Hybrid post-quantum identity keys (Ed25519 + ML-DSA-87, 2624 bytes) are too big to send on
-- every request, so a machine registers its key once and then signs requests by id.

-- +goose Up
CREATE TABLE identities (
    machine_id    TEXT NOT NULL PRIMARY KEY,
    identity_key  BLOB NOT NULL,
    registered_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX identities_registered ON identities (registered_at);

-- +goose Down
DROP TABLE identities;
