-- +goose Up
ALTER TABLE media ADD COLUMN camera_details TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE media DROP COLUMN camera_details;
