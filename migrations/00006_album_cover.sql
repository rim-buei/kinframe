-- +goose Up
ALTER TABLE media ADD COLUMN is_cover INTEGER NOT NULL DEFAULT 0 CHECK (is_cover IN (0,1));
CREATE UNIQUE INDEX media_cover ON media(album_id) WHERE is_cover=1 AND deleted_at IS NULL;

-- +goose Down
DROP INDEX media_cover;
ALTER TABLE media DROP COLUMN is_cover;
