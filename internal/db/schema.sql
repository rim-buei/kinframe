CREATE TABLE accounts (
    id TEXT PRIMARY KEY NOT NULL,
    provider TEXT NOT NULL CHECK (provider = 'google'),
    provider_subject TEXT NOT NULL,
    is_instance_admin INTEGER NOT NULL DEFAULT 0 CHECK (is_instance_admin IN (0,1)),
    last_login_at TEXT,
    email TEXT NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    avatar_url TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    UNIQUE (provider, provider_subject)
);

CREATE UNIQUE INDEX one_instance_admin ON accounts(is_instance_admin) WHERE is_instance_admin=1;

CREATE TABLE spaces (
    id TEXT PRIMARY KEY NOT NULL,
    name TEXT NOT NULL,
    created_by_account_id TEXT NOT NULL REFERENCES accounts(id),
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    deleted_at TEXT
);

CREATE TABLE memberships (
    id TEXT PRIMARY KEY NOT NULL,
    space_id TEXT NOT NULL REFERENCES spaces(id),
    account_id TEXT NOT NULL REFERENCES accounts(id),
    role TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'editor', 'viewer')),
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    UNIQUE (space_id, account_id)
);

CREATE TABLE invite_links (
    id TEXT PRIMARY KEY NOT NULL,
    space_id TEXT NOT NULL REFERENCES spaces(id),
    token_hash TEXT NOT NULL UNIQUE,
    default_role TEXT NOT NULL CHECK (default_role IN ('admin', 'editor', 'viewer')),
    created_by_account_id TEXT NOT NULL REFERENCES accounts(id),
    expires_at TEXT,
    revoked_at TEXT,
    max_uses INTEGER CHECK (max_uses > 0),
    use_count INTEGER NOT NULL DEFAULT 0 CHECK (use_count >= 0 AND (max_uses IS NULL OR use_count <= max_uses))
);

CREATE TABLE albums (
    sequence INTEGER PRIMARY KEY AUTOINCREMENT,
    id TEXT NOT NULL UNIQUE,
    space_id TEXT NOT NULL REFERENCES spaces(id),
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    archive_state TEXT NOT NULL DEFAULT 'hot'
        CHECK (archive_state IN ('hot', 'archiving', 'glacier', 'restoring')),
    archive_job_id TEXT REFERENCES jobs(id) ON DELETE SET NULL DEFERRABLE INITIALLY DEFERRED,
    max_upload_bytes INTEGER CHECK (max_upload_bytes > 0),
    max_items INTEGER CHECK (max_items > 0),
    created_by_account_id TEXT NOT NULL REFERENCES accounts(id),
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT NOT NULL DEFAULT (datetime('now')),
    deleted_at TEXT,
    FOREIGN KEY (archive_job_id,id) REFERENCES jobs(id,album_id) DEFERRABLE INITIALLY DEFERRED,
    UNIQUE (id, space_id)
);

CREATE TABLE media (
    sequence INTEGER PRIMARY KEY AUTOINCREMENT,
    id TEXT NOT NULL UNIQUE,
    album_id TEXT NOT NULL,
    space_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('photo', 'video')),
    object_key TEXT NOT NULL UNIQUE,
    byte_size INTEGER NOT NULL CHECK (byte_size > 0),
    content_type TEXT NOT NULL,
    width INTEGER CHECK (width > 0),
    height INTEGER CHECK (height > 0),
    sha256_hex TEXT NOT NULL CHECK (length(sha256_hex) = 64 AND sha256_hex NOT GLOB '*[^0-9a-f]*'),
    uploaded_by_account_id TEXT NOT NULL REFERENCES accounts(id),
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    deleted_at TEXT,
    original_filename TEXT NOT NULL DEFAULT '',
    captured_at TEXT,
    capture_offset_known INTEGER NOT NULL DEFAULT 0 CHECK (capture_offset_known IN (0,1)),
    capture_sort_at TEXT,
    is_cover INTEGER NOT NULL DEFAULT 0 CHECK (is_cover IN (0,1)),
    upload_key TEXT,
    -- Keep the retry scope even after the source album is purged.
    upload_album_id TEXT CHECK ((upload_key IS NULL) = (upload_album_id IS NULL)),
    deleted_with_album INTEGER NOT NULL DEFAULT 0 CHECK (deleted_with_album IN (0,1) AND (deleted_with_album=0 OR deleted_at IS NOT NULL)),
    camera_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(camera_json)),
    CHECK ((captured_at IS NULL) = (capture_sort_at IS NULL)),
    FOREIGN KEY (album_id, space_id) REFERENCES albums(id, space_id)
);

CREATE TABLE media_derivatives (
    id TEXT PRIMARY KEY NOT NULL,
    media_id TEXT NOT NULL REFERENCES media(id),
    kind TEXT NOT NULL CHECK (kind IN ('thumb', 'preview')),
    object_key TEXT NOT NULL UNIQUE,
    byte_size INTEGER NOT NULL CHECK (byte_size > 0),
    width INTEGER NOT NULL CHECK (width > 0),
    height INTEGER NOT NULL CHECK (height > 0),
    sha256_hex TEXT NOT NULL CHECK (length(sha256_hex) = 64 AND sha256_hex NOT GLOB '*[^0-9a-f]*'),
    UNIQUE (media_id, kind)
);

CREATE TABLE jobs (
    sequence INTEGER PRIMARY KEY AUTOINCREMENT,
    id TEXT NOT NULL UNIQUE,
    type TEXT NOT NULL CHECK (type IN ('album_archive', 'album_restore')),
    album_id TEXT NOT NULL,
    space_id TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'queued'
        CHECK (status IN ('queued', 'running', 'succeeded', 'failed')),
    progress_pct INTEGER NOT NULL DEFAULT 0 CHECK (progress_pct BETWEEN 0 AND 100),
    error TEXT,
    attempts INTEGER NOT NULL DEFAULT 0,
    run_after TEXT NOT NULL DEFAULT (datetime('now')),
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT NOT NULL DEFAULT (datetime('now')),
    UNIQUE(id,album_id),
    FOREIGN KEY (album_id, space_id) REFERENCES albums(id, space_id)
);

CREATE TABLE job_objects (
    job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    object_key TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','succeeded','failed')),
    PRIMARY KEY(job_id,object_key)
) WITHOUT ROWID;

CREATE TABLE sessions (
    id TEXT PRIMARY KEY NOT NULL,
    account_id TEXT NOT NULL REFERENCES accounts(id),
    token_hash TEXT NOT NULL UNIQUE,
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE space_settings (
    space_id TEXT PRIMARY KEY NOT NULL REFERENCES spaces(id),
    theme_id TEXT NOT NULL DEFAULT 'default'
);

CREATE INDEX memberships_account ON memberships(account_id);
CREATE INDEX albums_space ON albums(space_id);
CREATE INDEX media_album ON media(album_id);
CREATE INDEX jobs_status_run_after ON jobs(status, run_after);

CREATE INDEX media_capture_order ON media(album_id, COALESCE(capture_sort_at, created_at), created_at, sequence)
    WHERE deleted_at IS NULL;
CREATE INDEX media_upload_order ON media(album_id, created_at, sequence)
    WHERE deleted_at IS NULL;
CREATE INDEX media_cover_order ON media(album_id, is_cover, COALESCE(capture_sort_at, created_at), created_at, sequence)
    WHERE deleted_at IS NULL AND kind='photo';

CREATE TABLE object_cleanup (
    object_key TEXT PRIMARY KEY NOT NULL,
    retry_at TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX cleanup_due ON object_cleanup(retry_at);
CREATE INDEX expired_albums ON albums(deleted_at) WHERE deleted_at IS NOT NULL;
CREATE INDEX expired_media ON media(deleted_at) WHERE deleted_at IS NOT NULL AND deleted_with_album=0;

CREATE INDEX media_active_sha256 ON media(album_id, sha256_hex) WHERE deleted_at IS NULL;

CREATE UNIQUE INDEX media_cover ON media(album_id) WHERE is_cover=1 AND deleted_at IS NULL;
-- Retries remain scoped to the original album after media moves.
CREATE UNIQUE INDEX media_upload_key ON media(upload_album_id, uploaded_by_account_id, upload_key)
    WHERE upload_key IS NOT NULL;
CREATE INDEX trash_media ON media(space_id, deleted_at DESC, id)
    WHERE deleted_at IS NOT NULL AND deleted_with_album=0;
CREATE INDEX trash_albums ON albums(space_id, deleted_at DESC, id)
    WHERE deleted_at IS NOT NULL;

CREATE UNIQUE INDEX memberships_owner ON memberships(space_id) WHERE role='owner';
CREATE UNIQUE INDEX jobs_active_album ON jobs(album_id) WHERE status IN ('queued','running');
CREATE INDEX sessions_expiry ON sessions(expires_at);

CREATE TABLE storage_destination (
    id INTEGER PRIMARY KEY CHECK (id=1),
    backend TEXT NOT NULL CHECK (backend IN ('fs','s3')),
    bucket TEXT NOT NULL,
    endpoint TEXT NOT NULL,
    CHECK ((backend='fs' AND bucket='' AND endpoint='') OR (backend='s3' AND bucket<>''))
);

CREATE TABLE original_storage (
    object_key TEXT PRIMARY KEY NOT NULL REFERENCES media(object_key) ON DELETE CASCADE,
    storage_class TEXT NOT NULL CHECK (storage_class IN ('STANDARD','GLACIER','GLACIER_IR','DEEP_ARCHIVE')),
    completed_job_id TEXT REFERENCES jobs(id) ON DELETE SET NULL
);

-- Project both kinds of files without duplicating their size or digest.
CREATE VIEW storage_objects AS
SELECT m.id AS media_id, 'original' AS kind, m.object_key, m.byte_size, m.sha256_hex,
       CASE WHEN d.backend='fs' AND a.archive_state IN ('glacier','restoring') AND m.deleted_at IS NULL THEN 'GLACIER' ELSE coalesce(o.storage_class,'STANDARD') END AS storage_class
FROM media m JOIN albums a ON a.id=m.album_id CROSS JOIN storage_destination d LEFT JOIN original_storage o ON o.object_key=m.object_key
UNION ALL
SELECT media_id,kind,object_key,byte_size,sha256_hex,'STANDARD' FROM media_derivatives;

PRAGMA application_id = 0x4B494E46;
PRAGMA user_version = 1;
