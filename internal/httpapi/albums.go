package httpapi

import (
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/space"
	"github.com/rim-buei/kinframe/internal/validation"
)

func albumJSON(a media.Album) map[string]any {
	return map[string]any{
		"id":            a.ID,
		"space_id":      a.SpaceID,
		"title":         a.Title,
		"description":   a.Description,
		"archive_state": a.ArchiveState,
		"max_bytes":     a.MaxUploadBytes,
		"max_items":     a.MaxItems,
		"created_at":    a.CreatedAt.UTC().Format(time.RFC3339),
		"updated_at":    a.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func (s *Server) mediaJSON(m media.MediaItem) map[string]any {
	return map[string]any{
		"id":                   m.ID,
		"album_id":             m.AlbumID,
		"space_id":             m.SpaceID,
		"kind":                 m.Kind,
		"byte_size":            m.ByteSize,
		"content_type":         m.ContentType,
		"width":                m.Width,
		"height":               m.Height,
		"checksum":             m.SHA256Hex,
		"uploaded_by":          m.UploadedByAccountID,
		"captured_at":          nullIfEmpty(m.CaptureISO()),
		"capture_offset_known": m.CaptureOffsetKnown,
		"camera":               m.Camera,
		"original_filename":    m.OriginalFilename,
		"created_at":           m.CreatedAt.UTC().Format(time.RFC3339),
		"thumb_url":            s.basePath + "/api/v1/media/" + m.ID + "/file?kind=thumb",
		"preview_url":          s.basePath + "/api/v1/media/" + m.ID + "/file?kind=preview",
		"original_url":         s.basePath + "/api/v1/media/" + m.ID + "/file?kind=original",
	}
}

func (s *Server) handleListAlbums(w http.ResponseWriter, r *http.Request) {
	access, ok := s.apiSpace(w, r, space.RoleViewer)
	if !ok {
		return
	}
	list, err := s.library.Media.ListAlbums(r.Context(), access.Space.ID)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, al := range list {
		out = append(out, albumJSON(al))
	}
	writeJSON(w, http.StatusOK, map[string]any{"albums": out})
}

func (s *Server) handleCreateAlbum(w http.ResponseWriter, r *http.Request) {
	access, ok := s.apiSpace(w, r, space.RoleEditor)
	if !ok {
		return
	}
	var body struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if !readMetadata(w, r, &body) {
		return
	}
	al, err := s.library.Media.CreateAlbum(r.Context(), access.Space.ID, body.Title, body.Description, access.Account.ID)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, albumJSON(al))
}

func (s *Server) handleGetAlbum(w http.ResponseWriter, r *http.Request) {
	access, ok := s.apiAlbum(w, r, space.RoleViewer)
	if !ok {
		return
	}
	al := access.Album
	writeJSON(w, http.StatusOK, albumJSON(al))
}

func (s *Server) handleUpdateAlbum(w http.ResponseWriter, r *http.Request) {
	access, ok := s.apiAlbum(w, r, space.RoleEditor)
	if !ok {
		return
	}
	al := access.Album
	var body struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if !readMetadata(w, r, &body) {
		return
	}
	updated, err := s.library.Media.UpdateAlbum(r.Context(), al.ID, body.Title, body.Description)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, albumJSON(updated))
}

func (s *Server) handleDeleteAlbum(w http.ResponseWriter, r *http.Request) {
	access, ok := s.apiAlbum(w, r, space.RoleEditor)
	if !ok {
		return
	}
	al := access.Album
	if err := s.library.Media.DeleteAlbum(r.Context(), al.ID); err != nil {
		s.apiError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func pageNumber(r *http.Request, key string, fallback int) (int, error) {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 0, validation.Error("invalid " + key)
	}
	return n, nil
}

func (s *Server) handleListMedia(w http.ResponseWriter, r *http.Request) {
	access, ok := s.apiAlbum(w, r, space.RoleViewer)
	if !ok {
		return
	}
	number, err := pageNumber(r, "page", 1)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	size, err := pageNumber(r, "per_page", media.DefaultPageSize)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	page, err := s.library.Media.MediaPage(r.Context(), access.Album.ID, r.URL.Query().Get("sort"), number, size)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(page.Items))
	for _, m := range page.Items {
		out = append(out, s.mediaJSON(m))
	}
	writeJSON(w, http.StatusOK, map[string]any{"media": out, "page": page.Number, "per_page": page.Size, "total": page.Total, "total_pages": page.Pages})
}

func (s *Server) handleUploadMedia(w http.ResponseWriter, r *http.Request) {
	access, ok := s.apiAlbum(w, r, space.RoleEditor)
	if !ok {
		return
	}
	item, err := s.uploadAlbumMedia(r, access)
	if err == media.ErrDuplicate {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.mediaJSON(item))
}

func (s *Server) handleDeleteMedia(w http.ResponseWriter, r *http.Request) {
	a, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	item, err := s.library.MediaItem(r.Context(), chi.URLParam(r, "mediaID"), a.ID, space.RoleEditor)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	if err := s.library.Media.SoftDeleteMedia(r.Context(), item.AlbumID, item.ID); err != nil {
		s.apiError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMediaFile(w http.ResponseWriter, r *http.Request) {
	a, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	item, err := s.library.MediaItem(r.Context(), chi.URLParam(r, "mediaID"), a.ID, space.RoleViewer)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	if item.DeletedAt != nil {
		s.apiError(w, r, media.ErrNotFound)
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind == "" {
		kind = "preview"
	}
	rc, ct, err := s.library.Media.OpenObject(r.Context(), item, kind)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	defer rc.Close()
	if kind == "original" {
		switch ct {
		case "image/jpeg", "image/png", "image/webp", "image/gif", "image/heif", "image/heic", "video/mp4", "video/quicktime", "video/webm", "video/x-m4v", "video/ogg", "video/x-msvideo", "video/x-matroska":
		default:
			ct = "application/octet-stream"
		}
	}
	w.Header().Set("Content-Type", ct)
	if kind == "original" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": item.DownloadName()}))
		if item.Kind == media.KindVideo {
			if file, ok := rc.(io.ReadSeeker); ok {
				http.ServeContent(w, r, "", time.Time{}, file)
				return
			}
		}
		w.Header().Set("Content-Length", strconv.FormatInt(item.ByteSize, 10))
	}
	_, _ = io.Copy(w, rc)
}

func (s *Server) handleCompatibleVideo(w http.ResponseWriter, r *http.Request) {
	a, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	item, err := s.library.MediaItem(r.Context(), chi.URLParam(r, "mediaID"), a.ID, space.RoleViewer)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	data, err := s.library.Media.CompatibleVideo(r.Context(), item)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	// Conversion may take long enough for access or archive state to change.
	current, err := s.library.MediaItem(r.Context(), item.ID, a.ID, space.RoleViewer)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	if current.DeletedAt != nil {
		s.apiError(w, r, media.ErrNotFound)
		return
	}
	al, err := s.library.Media.GetAlbum(r.Context(), current.AlbumID)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	if al.ArchiveState != media.ArchiveHot {
		s.apiError(w, r, media.ErrOriginalArchived)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}
