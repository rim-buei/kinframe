-- +goose Up
-- Old timestamps have second precision and cannot establish which items
-- belonged to an album deletion. Leave those items for explicit recovery.
ALTER TABLE media ADD COLUMN deleted_with_album INTEGER NOT NULL DEFAULT 0 CHECK (deleted_with_album IN (0,1));
CREATE INDEX trash_media ON media(space_id, deleted_at DESC, id)
    WHERE deleted_at IS NOT NULL AND deleted_with_album=0;
CREATE INDEX trash_albums ON albums(space_id, deleted_at DESC, id)
    WHERE deleted_at IS NOT NULL;

-- +goose Down
DROP INDEX trash_albums;
DROP INDEX trash_media;
ALTER TABLE media DROP COLUMN deleted_with_album;
