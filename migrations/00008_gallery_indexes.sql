-- +goose Up
-- SQLite appends rowid as the last ascending key. Reverse scans preserve
-- the gallery's descending tie-breaker without sorting the whole album.
CREATE INDEX media_capture_order ON media(album_id, COALESCE(datetime(captured_at), created_at), created_at)
    WHERE deleted_at IS NULL;
CREATE INDEX media_upload_order ON media(album_id, created_at)
    WHERE deleted_at IS NULL;
CREATE INDEX media_cover_order ON media(album_id, is_cover, COALESCE(datetime(captured_at), created_at), created_at)
    WHERE deleted_at IS NULL AND kind='photo';

-- +goose Down
DROP INDEX media_cover_order;
DROP INDEX media_upload_order;
DROP INDEX media_capture_order;
