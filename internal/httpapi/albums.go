package httpapi

import (
	"encoding/json"

	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/space"
)

func albumJSON(a media.Album) map[string]any {
	return map[string]any{
		"id":            a.ID,
		"space_id":      a.SpaceID,
		"title":         a.Title,
		"description":   a.Description,
		"archive_state": a.ArchiveState,
		"max_bytes":     a.MaxBytes,
		"max_items":     a.MaxItems,
		"created_at":    a.CreatedAt.UTC().Format(time.RFC3339),
		"updated_at":    a.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func mediaJSON(m media.MediaItem) map[string]any {
	return map[string]any{
		"id":           m.ID,
		"album_id":     m.AlbumID,
		"space_id":     m.SpaceID,
		"kind":         m.Kind,
		"byte_size":    m.ByteSize,
		"content_type": m.ContentType,
		"width":        m.Width,
		"height":       m.Height,
		"checksum":     m.Checksum,
		"uploaded_by":  m.UploadedBy,
		"created_at":   m.CreatedAt.UTC().Format(time.RFC3339),
		"thumb_url":    "/api/media/" + m.ID + "/file?kind=thumb",
		"preview_url":  "/api/media/" + m.ID + "/file?kind=preview",
		"original_url": "/api/media/" + m.ID + "/file?kind=original",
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
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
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
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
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

func (s *Server) handleListMedia(w http.ResponseWriter, r *http.Request) {
	access, ok := s.apiAlbum(w, r, space.RoleViewer)
	if !ok {
		return
	}
	al := access.Album
	list, err := s.library.Media.ListMedia(r.Context(), al.ID)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, m := range list {
		out = append(out, mediaJSON(m))
	}
	writeJSON(w, http.StatusOK, map[string]any{"media": out})
}

func (s *Server) handleUploadMedia(w http.ResponseWriter, r *http.Request) {
	access, ok := s.apiAlbum(w, r, space.RoleEditor)
	if !ok {
		return
	}
	item, err := s.uploadAlbumMedia(r, access)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, mediaJSON(item))
}

func (s *Server) handleDeleteMedia(w http.ResponseWriter, r *http.Request) {
	a, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	item, err := s.library.Media.GetMedia(r.Context(), chi.URLParam(r, "mediaID"))
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	if _, _, err := s.library.Spaces.RequireMembership(r.Context(), item.SpaceID, a.ID, space.RoleEditor); err != nil {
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
	item, err := s.library.Media.GetMedia(r.Context(), chi.URLParam(r, "mediaID"))
	if err != nil || item.DeletedAt != nil {
		s.apiError(w, r, media.ErrNotFound)
		return
	}
	if _, _, err := s.library.Spaces.RequireMembership(r.Context(), item.SpaceID, a.ID, space.RoleViewer); err != nil {
		s.apiError(w, r, err)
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
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if kind == "original" {
		w.Header().Set("Content-Length", strconv.FormatInt(item.ByteSize, 10))
	}
	_, _ = io.Copy(w, rc)
}
