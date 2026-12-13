-- +goose Up
-- Retain media and job references when an album is removed.
ALTER TABLE albums ADD COLUMN deleted_at TEXT;

-- +goose Down
ALTER TABLE albums DROP COLUMN deleted_at;
