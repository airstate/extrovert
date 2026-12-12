-- Some development databases ran an early draft of 00002 without auth_nonces and are
-- recorded at version 2, so goose never adds it. Recreate it where missing; a no-op elsewhere.

-- +goose Up
CREATE TABLE IF NOT EXISTS auth_nonces (
    machine_id TEXT NOT NULL,
    nonce      BLOB NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    PRIMARY KEY (machine_id, nonce)
);
CREATE INDEX IF NOT EXISTS auth_nonces_expiry ON auth_nonces (expires_at);

-- +goose Down
-- Nothing: 00002's Down owns the table.
SELECT 1;
