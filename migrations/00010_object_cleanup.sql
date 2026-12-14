-- +goose Up
CREATE TABLE object_cleanup (
    object_key TEXT PRIMARY KEY NOT NULL,
    retry_at TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX cleanup_due ON object_cleanup(retry_at);
CREATE INDEX expired_albums ON albums(deleted_at) WHERE deleted_at IS NOT NULL;
CREATE INDEX expired_media ON media(deleted_at) WHERE deleted_at IS NOT NULL AND deleted_with_album=0;

-- +goose Down
DROP INDEX expired_media;
DROP INDEX expired_albums;
DROP TABLE object_cleanup;
