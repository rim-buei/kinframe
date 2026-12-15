package httpapi

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/space"
)

const chunkSize int64 = 4 << 20
const chunkLifetime = time.Hour

type uploadID struct{ account, album, key string }
type partialUpload struct {
	persistent    bool
	file          *os.File
	total, offset int64
	contentType   string
	busy          bool
	expires       *time.Timer
}

type chunkStore struct {
	dir     string
	mu      sync.Mutex
	uploads map[uploadID]*partialUpload
}

func (c *chunkStore) status(id uploadID) (int64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	u := c.uploads[id]
	if u == nil {
		return 0, true
	}
	return u.offset, !u.busy
}

// Reserve one writer per upload. Never hold the map lock during network,
// disk or codec work.
func (c *chunkStore) acquire(id uploadID, total, offset int64, ct string) (*partialUpload, int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	u := c.uploads[id]
	if u != nil {
		if u.busy || u.offset != offset || u.total != total || u.contentType != ct {
			return nil, 409, nil
		}
		u.expires.Stop()
	} else {
		if offset != 0 {
			return nil, 409, nil
		}
		count := 0
		for k := range c.uploads {
			if k.account == id.account {
				count++
			}
		}
		if count >= 4 || len(c.uploads) >= 16 {
			return nil, 429, nil
		}
		f, err := os.CreateTemp(c.dir, "kinframe-partial-*")
		if err != nil {
			return nil, 500, err
		}
		if c.dir == "" {
			if err := os.Remove(f.Name()); err != nil {
				f.Close()
				return nil, 500, err
			}
		}
		u = &partialUpload{persistent: c.dir != "", file: f, total: total, contentType: ct}
		if c.uploads == nil {
			c.uploads = make(map[uploadID]*partialUpload)
		}
		c.uploads[id] = u
	}
	u.busy = true
	return u, 0, nil
}

func (c *chunkStore) release(id uploadID, offset int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	u := c.uploads[id]
	if offset == u.total || offset == 0 {
		delete(c.uploads, id)
		_ = u.discard()
		return
	}
	u.offset = offset
	u.busy = false
	c.schedule(id, u, chunkLifetime)
}

func (c *chunkStore) cancel(id uploadID) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	u := c.uploads[id]
	if u == nil {
		return true, nil
	}
	if u.busy {
		return false, nil
	}
	delete(c.uploads, id)
	return true, u.discard()
}

func (c *chunkStore) schedule(id uploadID, u *partialUpload, delay time.Duration) {
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.uploads[id] == u && !u.busy && u.expires == timer {
			delete(c.uploads, id)
			_ = u.discard()
		}
	})
	u.expires = timer
}

func (s *Server) handleChunk(w http.ResponseWriter, r *http.Request) {
	access, ok := s.apiAlbum(w, r, space.RoleEditor)
	if !ok {
		return
	}
	if access.Album.ArchiveState != media.ArchiveHot {
		s.apiError(w, r, media.ErrForbiddenEdit)
		return
	}
	key, err := uuid.Parse(chi.URLParam(r, "key"))
	if err != nil || key == uuid.Nil {
		writeJSON(w, 400, map[string]string{"error": "invalid upload key"})
		return
	}
	id := uploadID{access.Account.ID, access.Album.ID, key.String()}
	conflict := map[string]string{"error": "Upload offset changed. Retry to resume."}
	if r.Method == http.MethodDelete {
		ok, err := s.chunks.cancel(id)
		if err != nil {
			s.apiError(w, r, err)
			return
		}
		if !ok {
			writeJSON(w, 409, conflict)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method == http.MethodGet {
		offset, ok := s.chunks.status(id)
		if !ok {
			writeJSON(w, 409, conflict)
			return
		}
		writeJSON(w, 200, map[string]int64{"offset": offset})
		return
	}
	total, e1 := strconv.ParseInt(r.Header.Get("Upload-Length"), 10, 64)
	offset, e2 := strconv.ParseInt(r.Header.Get("Upload-Offset"), 10, 64)
	if e1 != nil || e2 != nil || total <= 0 || offset < 0 || offset >= total || offset%chunkSize != 0 {
		writeJSON(w, 400, map[string]string{"error": "Invalid chunk boundaries."})
		return
	}
	if total > s.library.Media.UploadLimit(access.Album) {
		s.apiError(w, r, media.ErrTooLarge)
		return
	}
	ct := r.Header.Get("Content-Type")
	switch ct {
	case "image/jpeg", "image/png", "image/webp", "image/gif", "image/heic", "image/heif", "video/mp4", "video/webm", "video/quicktime", "video/x-m4v":
	default:
		writeJSON(w, 400, map[string]string{"error": "Unsupported upload type."})
		return
	}
	release, err := s.library.Media.ReserveUpload(s.chunks.dir, total-offset, total)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	defer release()
	u, code, err := s.chunks.acquire(id, total, offset, ct)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	if code == 429 {
		writeJSON(w, 429, map[string]string{"error": "Too many partial uploads. Finish an upload or retry later."})
		return
	}
	if code != 0 {
		writeJSON(w, code, conflict)
		return
	}
	released := false
	defer func() {
		if !released {
			s.chunks.release(id, offset)
		}
	}()
	size := min(chunkSize, total-offset)
	if _, err := u.file.Seek(offset, io.SeekStart); err != nil {
		s.apiError(w, r, err)
		return
	}
	n, err := io.Copy(u.file, io.LimitReader(r.Body, size+1))
	if err != nil || n != size {
		if err := u.file.Truncate(offset); err != nil {
			offset = 0
			s.apiError(w, r, err)
			return
		}
		if err != nil {
			s.apiError(w, r, err)
			return
		}
		writeJSON(w, 400, map[string]string{"error": "Incomplete or oversized chunk. Retry to resume."})
		return
	}
	release()

	if offset+n < total {
		if err := u.save(id, offset+n); err != nil {
			s.apiError(w, r, err)
			return
		}
		offset += n
		s.chunks.release(id, offset)
		released = true
		writeJSON(w, 200, map[string]int64{"offset": offset})
		return
	}
	offset += n
	filename, err := url.PathUnescape(r.Header.Get("Upload-Filename"))
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": "Invalid filename"})
		return
	}
	item, err := s.library.Media.UploadMedia(r.Context(), media.UploadOptions{
		SkipDuplicates: r.URL.Query().Get("duplicates") == "skip",
		AlbumID:        id.album, UploadedByAccountID: id.account, UploadKey: id.key, Size: total,
		Filename: filename, ContentType: ct, Staged: u.file,
	})
	if err == media.ErrDuplicate {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	writeJSON(w, 201, s.mediaJSON(item))
}
