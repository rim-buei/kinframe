-- +goose Up
-- Legacy derivatives have no trusted digest until regenerated.
ALTER TABLE media_derivatives ADD COLUMN checksum TEXT CHECK (length(checksum) = 64);

-- +goose Down
ALTER TABLE media_derivatives DROP COLUMN checksum;
