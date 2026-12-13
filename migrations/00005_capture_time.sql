-- +goose Up
ALTER TABLE media ADD COLUMN captured_at TEXT;

-- +goose Down
ALTER TABLE media DROP COLUMN captured_at;
