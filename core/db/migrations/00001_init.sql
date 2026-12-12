-- +goose Up
CREATE TABLE visits (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    visited_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
DROP TABLE visits;
