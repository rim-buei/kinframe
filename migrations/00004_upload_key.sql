-- +goose Up
ALTER TABLE media ADD COLUMN upload_key TEXT;
CREATE UNIQUE INDEX media_upload_key ON media(album_id, uploaded_by, upload_key)
    WHERE upload_key IS NOT NULL;

-- +goose Down
DROP INDEX media_upload_key;
ALTER TABLE media DROP COLUMN upload_key;
