-- +goose Up
-- A retry belongs to the original upload album even after a move.
ALTER TABLE media ADD COLUMN upload_album_id TEXT;
DROP INDEX media_upload_key;
CREATE UNIQUE INDEX media_upload_key ON media(COALESCE(upload_album_id,album_id), uploaded_by, upload_key)
    WHERE upload_key IS NOT NULL;

-- +goose Down
DROP INDEX media_upload_key;
UPDATE media SET upload_key=NULL WHERE upload_album_id IS NOT NULL AND upload_album_id<>album_id;
ALTER TABLE media DROP COLUMN upload_album_id;
CREATE UNIQUE INDEX media_upload_key ON media(album_id, uploaded_by, upload_key)
    WHERE upload_key IS NOT NULL;
