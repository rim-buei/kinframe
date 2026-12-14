CREATE TABLE accounts (
    id TEXT PRIMARY KEY,
    provider TEXT NOT NULL CHECK (provider = 'google'),
    provider_subject TEXT NOT NULL,
    email TEXT NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    avatar_url TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    UNIQUE (provider, provider_subject)
);

CREATE TABLE spaces (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    slug TEXT NOT NULL UNIQUE,
    created_by_account_id TEXT NOT NULL REFERENCES accounts(id),
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    deleted_at TEXT
);

CREATE TABLE memberships (
    id TEXT PRIMARY KEY,
    space_id TEXT NOT NULL REFERENCES spaces(id),
    account_id TEXT NOT NULL REFERENCES accounts(id),
    role TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'editor', 'viewer')),
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    UNIQUE (space_id, account_id)
);

CREATE TABLE invite_links (
    id TEXT PRIMARY KEY,
    space_id TEXT NOT NULL REFERENCES spaces(id),
    token_hash TEXT NOT NULL UNIQUE,
    default_role TEXT NOT NULL CHECK (default_role IN ('admin', 'editor', 'viewer')),
    created_by TEXT NOT NULL REFERENCES accounts(id),
    expires_at TEXT,
    revoked_at TEXT,
    max_uses INTEGER,
    use_count INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE albums (
    id TEXT PRIMARY KEY,
    space_id TEXT NOT NULL REFERENCES spaces(id),
    title TEXT NOT NULL,
    description TEXT,
    archive_state TEXT NOT NULL DEFAULT 'hot'
        CHECK (archive_state IN ('hot', 'archiving', 'glacier', 'restoring')),
    archive_job_id TEXT,
    max_bytes INTEGER,
    max_items INTEGER,
    created_by TEXT NOT NULL REFERENCES accounts(id),
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT NOT NULL DEFAULT (datetime('now')),
    deleted_at TEXT
);

CREATE TABLE media (
    id TEXT PRIMARY KEY,
    album_id TEXT NOT NULL REFERENCES albums(id),
    space_id TEXT NOT NULL REFERENCES spaces(id),
    kind TEXT NOT NULL CHECK (kind IN ('photo', 'video')),
    original_key TEXT NOT NULL,
    byte_size INTEGER NOT NULL,
    content_type TEXT NOT NULL,
    width INTEGER,
    height INTEGER,
    duration_ms INTEGER,
    checksum TEXT,
    uploaded_by TEXT NOT NULL REFERENCES accounts(id),
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    deleted_at TEXT,
    upload_key TEXT,
    captured_at TEXT,
    is_cover INTEGER NOT NULL DEFAULT 0 CHECK (is_cover IN (0,1)),
    upload_album_id TEXT,
    deleted_with_album INTEGER NOT NULL DEFAULT 0 CHECK (deleted_with_album IN (0,1)),
    camera_details TEXT NOT NULL DEFAULT ''
);

CREATE TABLE media_derivatives (
    id TEXT PRIMARY KEY,
    media_id TEXT NOT NULL REFERENCES media(id),
    kind TEXT NOT NULL CHECK (kind IN ('thumb', 'preview')),
    object_key TEXT NOT NULL,
    byte_size INTEGER NOT NULL,
    width INTEGER NOT NULL,
    height INTEGER NOT NULL,
    checksum TEXT CHECK (length(checksum) = 64),
    UNIQUE (media_id, kind)
);

CREATE TABLE jobs (
    id TEXT PRIMARY KEY,
    type TEXT NOT NULL CHECK (type IN ('album_archive', 'album_restore')),
    album_id TEXT NOT NULL REFERENCES albums(id),
    space_id TEXT NOT NULL REFERENCES spaces(id),
    status TEXT NOT NULL DEFAULT 'queued'
        CHECK (status IN ('queued', 'running', 'succeeded', 'failed')),
    progress_pct INTEGER NOT NULL DEFAULT 0,
    eta_seconds INTEGER,
    error TEXT,
    attempts INTEGER NOT NULL DEFAULT 0,
    run_after TEXT NOT NULL DEFAULT (datetime('now')),
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE sessions (
    id TEXT PRIMARY KEY,
    account_id TEXT NOT NULL REFERENCES accounts(id),
    token_hash TEXT NOT NULL UNIQUE,
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE space_settings (
    space_id TEXT PRIMARY KEY REFERENCES spaces(id),
    theme_id TEXT NOT NULL DEFAULT 'default',
    max_upload_bytes INTEGER
);

CREATE INDEX idx_memberships_account ON memberships(account_id);
CREATE INDEX idx_albums_space ON albums(space_id);
CREATE INDEX idx_media_album ON media(album_id);
CREATE INDEX idx_jobs_status_run_after ON jobs(status, run_after);

-- SQLite appends rowid as the last ascending key. Reverse scans preserve
-- the gallery's descending tie-breaker without sorting the whole album.
CREATE INDEX media_capture_order ON media(album_id, COALESCE(datetime(captured_at), created_at), created_at)
    WHERE deleted_at IS NULL;
CREATE INDEX media_upload_order ON media(album_id, created_at)
    WHERE deleted_at IS NULL;
CREATE INDEX media_cover_order ON media(album_id, is_cover, COALESCE(datetime(captured_at), created_at), created_at)
    WHERE deleted_at IS NULL AND kind='photo';

CREATE TABLE object_cleanup (
    object_key TEXT PRIMARY KEY NOT NULL,
    retry_at TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX cleanup_due ON object_cleanup(retry_at);
CREATE INDEX expired_albums ON albums(deleted_at) WHERE deleted_at IS NOT NULL;
CREATE INDEX expired_media ON media(deleted_at) WHERE deleted_at IS NOT NULL AND deleted_with_album=0;

CREATE INDEX media_active_checksum ON media(album_id, checksum) WHERE deleted_at IS NULL;

CREATE UNIQUE INDEX media_cover ON media(album_id) WHERE is_cover=1 AND deleted_at IS NULL;
-- Retries remain scoped to the original album after media moves.
CREATE UNIQUE INDEX media_upload_key ON media(COALESCE(upload_album_id,album_id), uploaded_by, upload_key)
    WHERE upload_key IS NOT NULL;
CREATE INDEX trash_media ON media(space_id, deleted_at DESC, id)
    WHERE deleted_at IS NOT NULL AND deleted_with_album=0;
CREATE INDEX trash_albums ON albums(space_id, deleted_at DESC, id)
    WHERE deleted_at IS NOT NULL;
