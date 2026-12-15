package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	database "github.com/rim-buei/kinframe/internal/db"
	"github.com/rim-buei/kinframe/internal/storage"
	"github.com/rim-buei/kinframe/internal/validation"
)

// Kind is photo or video.
type Kind string

const (
	KindPhoto Kind = "photo"
	KindVideo Kind = "video"
)

// ArchiveState mirrors albums.archive_state (Glacier hooks later).
type ArchiveState string

const (
	ArchiveHot       ArchiveState = "hot"
	ArchiveArchiving ArchiveState = "archiving"
	ArchiveGlacier   ArchiveState = "glacier"
	ArchiveRestoring ArchiveState = "restoring"
)

// Common errors.
var (
	ErrNotFound         = errors.New("not found")
	ErrForbiddenEdit    = errors.New("album not editable in current archive state")
	ErrTooLarge         = errors.New("file exceeds upload limit")
	ErrDuplicate        = errors.New("duplicate in album")
	ErrUploadConflict   = errors.New("upload key already used for different, moved or deleted media")
	ErrAlbumLimit       = errors.New("album capacity exceeded")
	ErrOriginalArchived = errors.New("original is archived; use thumb or preview")
)

// Album is a media collection inside a space.
type Album struct {
	ID                 string
	SpaceID            string
	Title              string
	Description        string
	ArchiveState       ArchiveState
	ArchiveJobID       string
	MaxUploadBytes     *int64
	MaxItems           *int
	CreatedByAccountID string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// MediaItem is an uploaded photo or video.
type MediaItem struct {
	OriginalFilename    string
	CaptureOffsetKnown  bool
	ID                  string
	AlbumID             string
	SpaceID             string
	Kind                Kind
	OriginalKey         string
	ByteSize            int64
	ContentType         string
	Width               *int
	Height              *int
	SHA256Hex           string
	UploadedByAccountID string
	CreatedAt           time.Time
	IsCover             bool
	CapturedAt          *time.Time
	Camera              Camera
	DeletedAt           *time.Time
	ThumbKey            string
	PreviewKey          string
}

// Store persists albums/media and writes objects via ObjectStore.
type Store struct {
	Location       *time.Location
	Disk           *storage.DiskBudget
	db             *sql.DB
	objects        storage.ObjectStore
	maxUploadBytes int64
	decodeSlot     chan struct{}
	uploadSlots    chan struct{}
}

// NewStore wires DB + object store. maxUploadBytes is the instance default (100MiB).
func NewStore(db *sql.DB, objects storage.ObjectStore, maxUploadBytes int64) *Store {
	if maxUploadBytes <= 0 {
		maxUploadBytes = 100 * 1024 * 1024
	}
	return &Store{db: db, objects: objects, maxUploadBytes: maxUploadBytes, uploadSlots: make(chan struct{}, 2), decodeSlot: make(chan struct{}, 1)}
}

// CreateAlbum inserts an album in hot state.
func (s *Store) CreateAlbum(ctx context.Context, spaceID, title, description, createdByAccountID string) (Album, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Album{}, validation.Error("title required")
	}
	id := uuid.NewString()
	res, err := s.db.ExecContext(ctx, `
INSERT INTO albums (id, space_id, title, description, created_by_account_id)
SELECT ?, id, ?, ?, ? FROM spaces WHERE id=? AND deleted_at IS NULL
`, id, title, strings.TrimSpace(description), createdByAccountID, spaceID)
	if err != nil {
		return Album{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Album{}, err
	} else if n == 0 {
		return Album{}, ErrNotFound
	}
	return s.GetAlbum(ctx, id)
}

// ListAlbums returns albums for a space.
func (s *Store) ListAlbums(ctx context.Context, spaceID string) ([]Album, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, space_id, title, description, archive_state, archive_job_id, max_upload_bytes, max_items,
       created_by_account_id, created_at, updated_at
FROM albums WHERE space_id = ? AND deleted_at IS NULL ORDER BY created_at DESC,sequence DESC
`, spaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Album
	for rows.Next() {
		a, err := scanAlbum(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetAlbum loads by id.
func (s *Store) GetAlbum(ctx context.Context, albumID string) (Album, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, space_id, title, description, archive_state, archive_job_id, max_upload_bytes, max_items,
       created_by_account_id, created_at, updated_at
FROM albums WHERE id = ? AND deleted_at IS NULL
`, albumID)
	a, err := scanAlbum(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Album{}, ErrNotFound
	}
	return a, err
}

// Recheck space visibility at the write, even after HTTP authorization.
const activeAlbumSpace = "EXISTS (SELECT 1 FROM spaces WHERE id=albums.space_id AND deleted_at IS NULL)"

// UpdateAlbum updates title/description.
func (s *Store) UpdateAlbum(ctx context.Context, albumID, title, description string) (Album, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Album{}, validation.Error("title required")
	}
	res, err := s.db.ExecContext(ctx, `
UPDATE albums SET title = ?, description = ?, updated_at = datetime('now') WHERE id = ? AND archive_state='hot' AND deleted_at IS NULL AND `+activeAlbumSpace, title, strings.TrimSpace(description), albumID)
	if err != nil {
		return Album{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Album{}, err
	}
	if n == 0 {
		if _, err := s.GetAlbum(ctx, albumID); err != nil {
			return Album{}, err
		}
		return Album{}, ErrForbiddenEdit
	}
	return s.GetAlbum(ctx, albumID)
}

// DeleteAlbum hides an editable album and its media without orphaning history.
func (s *Store) DeleteAlbum(ctx context.Context, albumID string) error {
	return database.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE albums SET deleted_at=datetime('now'), updated_at=datetime('now')
WHERE id=? AND archive_state='hot' AND deleted_at IS NULL AND `+activeAlbumSpace, albumID)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			var exists bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM albums WHERE id=? AND deleted_at IS NULL)", albumID).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return ErrNotFound
			}
			return ErrForbiddenEdit
		}
		_, err = tx.ExecContext(ctx, `UPDATE media SET deleted_with_album=1, deleted_at=datetime('now') WHERE album_id=? AND deleted_at IS NULL`, albumID)
		return err
	})
}

// Normalize offsets for ordering while retaining the local date for display.
const mediaDate = "COALESCE(m.capture_sort_at, m.created_at)"
const newestMedia = mediaDate + " DESC, m.created_at DESC, m.sequence DESC"

// ListMedia returns visible media by capture time, newest first.
func (s *Store) ListMedia(ctx context.Context, albumID string) ([]MediaItem, error) {
	return s.ListMediaSorted(ctx, albumID, "newest")
}

// ListMediaSorted accepts only known sort modes. Unknown modes use the default.
func (s *Store) ListMediaSorted(ctx context.Context, albumID, mode string) ([]MediaItem, error) {
	return listMedia(ctx, s.db, albumID, mode, -1, 0)
}

const selectMedia = `SELECT m.id, m.album_id, m.space_id, m.kind, m.object_key, m.byte_size, m.content_type,
       m.width, m.height, m.sha256_hex, m.uploaded_by_account_id, m.created_at, m.is_cover, m.captured_at, m.deleted_at, m.camera_json,m.original_filename,m.capture_offset_known,
       COALESCE(t.object_key, ''), COALESCE(p.object_key, '')
FROM media m
LEFT JOIN media_derivatives t ON t.media_id = m.id AND t.kind = 'thumb'
LEFT JOIN media_derivatives p ON p.media_id = m.id AND p.kind = 'preview'
`

type mediaQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func listMedia(ctx context.Context, q mediaQuerier, albumID, mode string, limit, offset int) ([]MediaItem, error) {
	order := newestMedia
	switch mode {
	case "oldest":
		order = mediaDate + " ASC, m.created_at ASC, m.sequence ASC"
	case "uploaded":
		order = "m.created_at DESC, m.sequence DESC"
	}

	// Page through the ordering index before fetching rows and derivatives.
	rows, err := q.QueryContext(ctx, selectMedia+`
 WHERE m.sequence IN (
   SELECT m.sequence FROM media m WHERE m.album_id=? AND m.deleted_at IS NULL
   ORDER BY `+order+` LIMIT ? OFFSET ?
 ) ORDER BY `+order, albumID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MediaItem
	for rows.Next() {
		item, err := scanMedia(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// GetMedia loads a media row (including soft-deleted for auth path checks).
func (s *Store) GetMedia(ctx context.Context, mediaID string) (MediaItem, error) {
	row := s.db.QueryRowContext(ctx, selectMedia+`WHERE m.id = ?
`, mediaID)
	item, err := scanMedia(row)
	if errors.Is(err, sql.ErrNoRows) {
		return MediaItem{}, ErrNotFound
	}
	return item, err
}

// UploadOptions configures a single upload.
type UploadOptions struct {
	// RequestBytes is the HTTP body length, an upper bound for a multipart part.
	RequestBytes int64
	// Staged is an exclusively held chunk file. The caller retains ownership.
	Staged              *os.File
	SkipDuplicates      bool
	UploadKey           string
	AlbumID             string
	UploadedByAccountID string
	Filename            string
	ContentType         string
	Size                int64
	Body                io.Reader
}

// UploadLimit returns the effective per-file limit in bytes.
func (s *Store) UploadLimit(album Album) int64 {
	limit := s.maxUploadBytes
	if album.MaxUploadBytes != nil && *album.MaxUploadBytes > 0 && *album.MaxUploadBytes < limit {
		limit = *album.MaxUploadBytes
	}
	return limit
}

// An upload key identifies one selection, not every copy of the same photo.
func (s *Store) previousUpload(ctx context.Context, opt UploadOptions, checksum string) (MediaItem, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM media
WHERE upload_album_id=? AND uploaded_by_account_id=? AND upload_key=?`, opt.AlbumID, opt.UploadedByAccountID, opt.UploadKey).Scan(&id)
	if err != nil {
		return MediaItem{}, err
	}
	item, err := s.GetMedia(ctx, id)
	if err != nil {
		return MediaItem{}, err
	}
	if item.AlbumID != opt.AlbumID || item.DeletedAt != nil || item.SHA256Hex != checksum {
		return MediaItem{}, ErrUploadConflict
	}
	return item, nil
}

// Serialize memory-intensive image work without holding the slot during
// network reads, object writes or database transactions.
func (s *Store) photoDerivatives(ctx context.Context, raw []byte) (int, int, Derivative, Derivative, error) {
	select {
	case s.decodeSlot <- struct{}{}:
		defer func() { <-s.decodeSlot }()
	case <-ctx.Done():
		return 0, 0, Derivative{}, Derivative{}, ctx.Err()
	}
	return BuildImageDerivatives(raw)
}

func (s *Store) ReserveUpload(dir string, remaining, total int64) (func(), error) {
	return s.Disk.ReserveUpload(s.objects, dir, remaining, total)
}

// UploadMedia stores original + derivatives and inserts DB rows.
func (s *Store) UploadMedia(ctx context.Context, opt UploadOptions) (MediaItem, error) {
	album, err := s.GetAlbum(ctx, opt.AlbumID)
	if err != nil {
		return MediaItem{}, err
	}
	if album.ArchiveState != ArchiveHot {
		return MediaItem{}, ErrForbiddenEdit
	}
	limit := s.UploadLimit(album)
	if opt.Size > 0 && opt.Size > limit {
		return MediaItem{}, ErrTooLarge
	}
	kind, err := classifyContentType(opt.ContentType, opt.Filename)
	if err != nil {
		return MediaItem{}, err
	}

	select {
	case s.uploadSlots <- struct{}{}:
		defer func() { <-s.uploadSlots }()
	case <-ctx.Done():
		return MediaItem{}, ctx.Err()
	}
	// Stream multipart originals to private scratch space. Completed chunk
	// files are already seekable and need no second temporary copy.
	input := opt.Staged
	hash := sha256.New()
	var dst io.Writer = hash
	src := opt.Body
	var release func()
	if input == nil {
		if opt.RequestBytes > 0 {
			limit = min(limit, opt.RequestBytes)
		}
		release, err = s.ReserveUpload("", limit, limit)
		if err != nil {
			return MediaItem{}, err
		}
		defer release()
		input, err = os.CreateTemp("", "kinframe-upload-*")
		if err != nil {
			return MediaItem{}, err
		}
		defer input.Close()
		if err = os.Remove(input.Name()); err != nil {
			return MediaItem{}, err
		}
		dst = io.MultiWriter(hash, input)
	} else {
		src = io.NewSectionReader(input, 0, limit+1)
	}
	size, err := io.Copy(dst, io.LimitReader(src, limit+1))
	if err != nil {
		return MediaItem{}, err
	}
	if size > limit {
		return MediaItem{}, ErrTooLarge
	}
	if release != nil {
		release()
	}
	return s.finishUpload(ctx, opt, album, kind, input, size, hex.EncodeToString(hash.Sum(nil)))
}

func (s *Store) finishUpload(ctx context.Context, opt UploadOptions, album Album, kind Kind, input *os.File, size int64, checksum string) (MediaItem, error) {
	var err error
	if size == 0 {
		return MediaItem{}, validation.Error("empty upload")
	}

	full := false
	if album.MaxItems != nil {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM media WHERE album_id = ? AND deleted_at IS NULL`, album.ID).Scan(&n); err != nil {
			return MediaItem{}, err
		}
		full = n >= *album.MaxItems
	}
	if opt.UploadKey != "" {
		item, err := s.previousUpload(ctx, opt, checksum)
		if !errors.Is(err, sql.ErrNoRows) {
			return item, err
		}
	}

	const duplicates = "SELECT EXISTS(SELECT 1 FROM media WHERE album_id=? AND sha256_hex=? AND deleted_at IS NULL)"
	checkDuplicate := func(row *sql.Row) error {
		var exists bool
		if err := row.Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrDuplicate
		}
		return nil
	}
	if opt.SkipDuplicates {
		if err := checkDuplicate(s.db.QueryRowContext(ctx, duplicates, album.ID, checksum)); err != nil {
			return MediaItem{}, err
		}
	}
	if full {
		return MediaItem{}, ErrAlbumLimit
	}
	mediaID := uuid.NewString()
	origKey := storage.OriginalKey(album.SpaceID, mediaID)
	thumbKey := storage.ThumbKey(album.SpaceID, mediaID)
	previewKey := storage.PreviewKey(album.SpaceID, mediaID)

	var capturedAt, sortAt *string
	var known bool
	var camera Camera
	var width, height *int
	var thumb, preview Derivative

	switch kind {
	case KindPhoto:
		// The image and EXIF readers use slices. Keep the original file-backed.
		raw, err := syscall.Mmap(int(input.Fd()), 0, int(size), syscall.PROT_READ, syscall.MAP_PRIVATE)
		if err != nil {
			return MediaItem{}, err
		}
		defer syscall.Munmap(raw)
		photo := raw
		// Never serve an original using an arbitrary multipart Content-Type.
		opt.ContentType = http.DetectContentType(raw)
		if !strings.HasPrefix(opt.ContentType, "image/") {
			opt.ContentType = "application/octet-stream"
		}
		if typ := heifType(raw); typ != "" {
			opt.ContentType = typ
			photo, err = s.decodeHEIF(ctx, raw)
			if err != nil {
				return MediaItem{}, err
			}
		}
		ow, oh, th, pr, err := s.photoDerivatives(ctx, photo)
		if err != nil {
			return MediaItem{}, err
		}
		capturedAt, sortAt, known = captureMetadata(photo, s.Location)
		camera = readCamera(photo)
		width, height = &ow, &oh
		thumb, preview = th, pr
	case KindVideo:
		opt.ContentType = strings.ToLower(strings.TrimSpace(strings.SplitN(opt.ContentType, ";", 2)[0]))
		switch opt.ContentType {
		case "video/mp4", "video/quicktime", "video/webm", "video/x-m4v", "video/ogg", "video/x-msvideo", "video/x-matroska":
		default:
			opt.ContentType = "application/octet-stream"
		}
		th, pr, err := s.videoFileDerivatives(ctx, input)
		if err != nil {
			return MediaItem{}, err
		}
		thumb, preview = th, pr
	}

	details, err := json.Marshal(camera)
	if err != nil {
		return MediaItem{}, err
	}
	release, err := s.Disk.ReserveObjects(s.objects, size+int64(len(thumb.JPEG))+int64(len(preview.JPEG)))
	if err != nil {
		return MediaItem{}, err
	}
	defer release()
	files := []struct {
		key, contentType string
		data             io.Reader
	}{
		{origKey, opt.ContentType, io.NewSectionReader(input, 0, size)}, {thumbKey, "image/jpeg", bytes.NewReader(thumb.JPEG)}, {previewKey, "image/jpeg", bytes.NewReader(preview.JPEG)},
	}
	var stored []string
	cleanup := func(cause error) error {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		for _, key := range stored {
			if err := s.objects.Delete(cleanupCtx, key); err != nil {
				cause = errors.Join(cause, fmt.Errorf("cleanup upload: %w", err))
			}
		}
		return cause
	}
	for _, file := range files {
		// A failed Put can still leave an object if the final acknowledgement was lost.
		stored = append(stored, file.key)
		if err := s.objects.Put(ctx, file.key, file.data, file.contentType); err != nil {
			return MediaItem{}, cleanup(fmt.Errorf("store upload: %w", err))
		}
	}

	err = database.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		// State and quota may have changed while decoding or writing objects.
		var maxItems sql.NullInt64
		err := tx.QueryRowContext(ctx, `
UPDATE albums SET updated_at=datetime('now')
WHERE id=? AND archive_state='hot' AND deleted_at IS NULL
AND EXISTS (SELECT 1 FROM spaces s JOIN memberships m ON m.space_id=s.id
 WHERE s.id=albums.space_id AND s.deleted_at IS NULL AND m.account_id=? AND m.role IN ('owner','admin','editor'))
RETURNING max_items`, album.ID, opt.UploadedByAccountID).Scan(&maxItems)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrForbiddenEdit
		}
		if err != nil {
			return err
		}
		// The album update serializes this check against concurrent inserts.
		if opt.SkipDuplicates {
			if err := checkDuplicate(tx.QueryRowContext(ctx, duplicates, album.ID, checksum)); err != nil {
				return err
			}
		}
		if maxItems.Valid {
			var count int64
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM media WHERE album_id=? AND deleted_at IS NULL`, album.ID).Scan(&count); err != nil {
				return err
			}
			if count >= maxItems.Int64 {
				return ErrAlbumLimit
			}
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO media (id, album_id, space_id, kind, object_key, byte_size, content_type, width, height, sha256_hex, uploaded_by_account_id, upload_key, upload_album_id, captured_at, camera_json, original_filename, capture_sort_at, capture_offset_known)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?)
`, mediaID, album.ID, album.SpaceID, string(kind), origKey, size, opt.ContentType, width, height, checksum, opt.UploadedByAccountID, opt.UploadKey, sql.NullString{String: album.ID, Valid: opt.UploadKey != ""}, capturedAt, string(details), safeFilename(opt.Filename), sortAt, known)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO media_derivatives (id, media_id, kind, object_key, byte_size, width, height, sha256_hex)
VALUES (?, ?, 'thumb', ?, ?, ?, ?, ?), (?, ?, 'preview', ?, ?, ?, ?, ?)
`, uuid.NewString(), mediaID, thumbKey, len(thumb.JPEG), thumb.Width, thumb.Height, fileDigest(thumb.JPEG),
			uuid.NewString(), mediaID, previewKey, len(preview.JPEG), preview.Width, preview.Height, fileDigest(preview.JPEG))
		return err
	})
	if err != nil {
		if cleanupErr := cleanup(nil); cleanupErr != nil {
			return MediaItem{}, errors.Join(err, cleanupErr)
		}
		// Another request may have committed the same key while we wrote
		// our objects. The unique index serializes competing inserts.
		if opt.UploadKey != "" {
			item, lookupErr := s.previousUpload(ctx, opt, checksum)
			if lookupErr == nil || errors.Is(lookupErr, ErrUploadConflict) {
				return item, lookupErr
			}
		}
		return MediaItem{}, err
	}
	return s.GetMedia(ctx, mediaID)
}

// SoftDeleteMedia marks a photo or video deleted only within the selected
// album. Check the archive state in the write itself to avoid a stale read.
func (s *Store) SoftDeleteMedia(ctx context.Context, albumID, mediaID string) error {
	result, err := s.db.ExecContext(ctx, `
UPDATE media SET is_cover=0, deleted_at = datetime('now')
WHERE id = ? AND album_id = ? AND deleted_at IS NULL
  AND EXISTS (SELECT 1 FROM albums WHERE id = media.album_id AND archive_state = 'hot' AND `+activeAlbumSpace+`)
`, mediaID, albumID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil || n > 0 {
		return err
	}

	// Repeated deletes are idempotent, even after the album is archived.
	var deleted bool
	err = s.db.QueryRowContext(ctx, `
SELECT deleted_at IS NOT NULL FROM media WHERE id = ? AND album_id = ?
`, mediaID, albumID).Scan(&deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if !deleted {
		return ErrForbiddenEdit
	}
	return nil
}

// ListOriginalKeys returns object keys for non-deleted originals in an album.
func (s *Store) ListOriginalKeys(ctx context.Context, albumID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT object_key FROM media WHERE album_id = ? AND deleted_at IS NULL ORDER BY created_at ASC
`, albumID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

// OpenObject returns a reader for original/thumb/preview.
// Thumbnails and previews remain readable while originals are archived.
func (s *Store) OpenObject(ctx context.Context, item MediaItem, kind string) (io.ReadCloser, string, error) {
	switch kind {
	case "original", "":
		album, err := s.GetAlbum(ctx, item.AlbumID)
		if err != nil {
			return nil, "", err
		}
		if album.ArchiveState == ArchiveGlacier || album.ArchiveState == ArchiveArchiving || album.ArchiveState == ArchiveRestoring {
			return nil, "", ErrOriginalArchived
		}
		rc, ct, err := open(ctx, s.objects, item.OriginalKey, item.ContentType)
		if errors.Is(err, storage.ErrObjectArchived) {
			return nil, "", ErrOriginalArchived
		}
		return rc, ct, err
	case "thumb":
		if item.ThumbKey == "" {
			return nil, "", ErrNotFound
		}
		return open(ctx, s.objects, item.ThumbKey, "image/jpeg")
	case "preview":
		if item.PreviewKey == "" {
			return nil, "", ErrNotFound
		}
		return open(ctx, s.objects, item.PreviewKey, "image/jpeg")
	default:
		return nil, "", validation.Error("unknown media kind")
	}
}

func open(ctx context.Context, store storage.ObjectStore, key, ct string) (io.ReadCloser, string, error) {
	rc, err := store.Get(ctx, key)
	return rc, ct, err
}

type scannable interface {
	Scan(dest ...any) error
}

func scanAlbum(row scannable) (Album, error) {
	var album Album
	var jobID sql.NullString
	err := row.Scan(&album.ID, &album.SpaceID, &album.Title, &album.Description,
		&album.ArchiveState, &jobID, &album.MaxUploadBytes, &album.MaxItems,
		&album.CreatedByAccountID, database.Time(&album.CreatedAt), database.Time(&album.UpdatedAt))
	if err != nil {
		return Album{}, err
	}
	album.ArchiveJobID = jobID.String
	return album, nil
}

func scanMedia(row scannable) (MediaItem, error) {
	var item MediaItem
	var camera []byte
	err := row.Scan(&item.ID, &item.AlbumID, &item.SpaceID, &item.Kind, &item.OriginalKey,
		&item.ByteSize, &item.ContentType, &item.Width, &item.Height, &item.SHA256Hex,
		&item.UploadedByAccountID, database.Time(&item.CreatedAt), &item.IsCover,
		database.OptionalTime(&item.CapturedAt), database.OptionalTime(&item.DeletedAt),
		&camera, &item.OriginalFilename, &item.CaptureOffsetKnown, &item.ThumbKey, &item.PreviewKey)
	if err != nil {
		return MediaItem{}, err
	}
	if err := json.Unmarshal(camera, &item.Camera); err != nil {
		return MediaItem{}, err
	}
	return item, nil
}

func fileDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
