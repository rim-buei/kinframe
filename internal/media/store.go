package media

import (
	"database/sql"
	"errors"
	"time"

	"github.com/rim-buei/kinframe/internal/storage"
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
