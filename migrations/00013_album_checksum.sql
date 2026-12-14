-- +goose Up
CREATE INDEX media_active_checksum ON media(album_id, checksum) WHERE deleted_at IS NULL;

-- +goose Down
DROP INDEX media_active_checksum;
