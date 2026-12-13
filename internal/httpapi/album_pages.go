package httpapi

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/go-chi/chi/v5"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/space"
)

func (s *Server) handleAlbumPage(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageAlbum(w, r, space.RoleViewer)
	if !ok {
		return
	}
	al, sp, m := access.Album, access.Space, access.Member
	items, err := s.media.ListMedia(r.Context(), al.ID)
	if err != nil {
		http.Error(w, "Could not load photos.", 500)
		return
	}
	s.renderPage(w, "album", map[string]any{
		"DisplayName": access.Account.DisplayName,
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
	access, ok := s.pageAlbum(w, r, space.RoleEditor)
	if !ok {
		return
	}
	_, err := s.uploadAlbumMedia(r, access)
	if errors.Is(err, errInvalidMultipart) {
		err = errors.New("invalid upload")
	}
	redirectAlbum(w, r, access.Album.ID, "Uploaded", err)
}

func (s *Server) handleAlbumDeleteMediaForm(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageAlbum(w, r, space.RoleEditor)
	if !ok {
		return
	}
	err := s.media.SoftDeleteMedia(r.Context(), access.Album.ID, chi.URLParam(r, "mediaID"))
	if errors.Is(err, media.ErrNotFound) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if err != nil && !errors.Is(err, media.ErrForbiddenEdit) {
		s.logger.Error("delete media", "err", err)
		err = errors.New("Could not delete this item.")
	}
	redirectAlbum(w, r, access.Album.ID, "Deleted", err)
}

func (s *Server) handleAlbumDeleteForm(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageAlbum(w, r, space.RoleEditor)
	if !ok {
		return
	}
	if err := s.media.DeleteAlbum(r.Context(), access.Album.ID); err != nil {
		redirectAlbum(w, r, access.Album.ID, "", err)
		return
	}
	http.Redirect(w, r, "/spaces/"+access.Space.Slug+"?flash="+url.QueryEscape("Album deleted"), http.StatusFound)
}
