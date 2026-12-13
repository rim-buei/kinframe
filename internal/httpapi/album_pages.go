package httpapi

import (
	"io"
	"net/http"
	"net/url"

	"github.com/go-chi/chi/v5"
	"github.com/rim-buei/kinframe/internal/auth"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/space"
)

func uploadOpts(albumID, accountID, filename, contentType string, size int64, body io.Reader) media.UploadOptions {
	return media.UploadOptions{
		AlbumID:     albumID,
		UploadedBy:  accountID,
		Filename:    filename,
		ContentType: contentType,
		Size:        size,
		Body:        body,
	}
}

func (s *Server) handleAlbumPage(w http.ResponseWriter, r *http.Request) {
	a, ok := auth.AccountFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}
	al, err := s.media.GetAlbum(r.Context(), chi.URLParam(r, "albumID"))
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	sp, m, err := s.spaces.RequireMembership(r.Context(), al.SpaceID, a.ID, space.RoleViewer)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	items, err := s.media.ListMedia(r.Context(), al.ID)
	if err != nil {
		http.Error(w, "Could not load photos.", 500)
		return
	}
	s.renderPage(w, "album", map[string]any{
		"DisplayName": a.DisplayName,
		"Album":       al,
		"Media":       items,
		"SpaceSlug":   sp.Slug,
		"SpaceName":   sp.Name,
		"CanEdit":     m.Role.CanEditContent(),
		"CanArchive":  m.Role.CanArchive(),
		"StateLabel":  archiveStateLabel(al.ArchiveState),
		"Flash":       r.URL.Query().Get("flash"),
		"Error":       r.URL.Query().Get("error"),
	})
}

func archiveStateLabel(st media.ArchiveState) string {
	switch st {
	case media.ArchiveHot:
		return "Available"
	case media.ArchiveArchiving:
		return "archiving"
	case media.ArchiveGlacier:
		return "archived"
	case media.ArchiveRestoring:
		return "restoring"
	default:
		return string(st)
	}
}

func (s *Server) handleAlbumUploadForm(w http.ResponseWriter, r *http.Request) {
	a, ok := auth.AccountFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}
	al, err := s.media.GetAlbum(r.Context(), chi.URLParam(r, "albumID"))
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if _, _, err := s.spaces.RequireMembership(r.Context(), al.SpaceID, a.ID, space.RoleEditor); err != nil {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	maxMem := s.cfg.MaxUploadBytes + (1 << 20)
	if err := r.ParseMultipartForm(maxMem); err != nil {
		http.Redirect(w, r, "/albums/"+al.ID+"?error="+url.QueryEscape("invalid upload"), http.StatusFound)
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		http.Redirect(w, r, "/albums/"+al.ID+"?error="+url.QueryEscape("file required"), http.StatusFound)
		return
	}
	defer file.Close()
	ct := hdr.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/octet-stream"
	}
	_, err = s.media.UploadMedia(r.Context(), uploadOpts(al.ID, a.ID, hdr.Filename, ct, hdr.Size, file))
	if err != nil {
		http.Redirect(w, r, "/albums/"+al.ID+"?error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	http.Redirect(w, r, "/albums/"+al.ID+"?flash="+url.QueryEscape("Uploaded"), http.StatusFound)
}

func (s *Server) handleAlbumDeleteMediaForm(w http.ResponseWriter, r *http.Request) {
	a, ok := auth.AccountFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}
	al, err := s.media.GetAlbum(r.Context(), chi.URLParam(r, "albumID"))
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if _, _, err := s.spaces.RequireMembership(r.Context(), al.SpaceID, a.ID, space.RoleEditor); err != nil {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	_ = s.media.SoftDeleteMedia(r.Context(), chi.URLParam(r, "mediaID"))
	http.Redirect(w, r, "/albums/"+al.ID+"?flash="+url.QueryEscape("Deleted"), http.StatusFound)
}

func (s *Server) handleAlbumDeleteForm(w http.ResponseWriter, r *http.Request) {
	a, ok := auth.AccountFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}
	al, err := s.media.GetAlbum(r.Context(), chi.URLParam(r, "albumID"))
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	sp, _, err := s.spaces.RequireMembership(r.Context(), al.SpaceID, a.ID, space.RoleEditor)
	if err != nil {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := s.media.DeleteAlbum(r.Context(), al.ID); err != nil {
		http.Redirect(w, r, "/albums/"+al.ID+"?error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	http.Redirect(w, r, "/spaces/"+sp.Slug+"?flash="+url.QueryEscape("Album deleted"), http.StatusFound)
}
