package httpapi

import (
	"net/http"
	"net/url"

	"github.com/go-chi/chi/v5"
	"github.com/rim-buei/kinframe/internal/library"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/space"
	"github.com/rim-buei/kinframe/internal/validation"
)

func (s *Server) apiAlbum(w http.ResponseWriter, r *http.Request, minRole space.Role) (library.AlbumAccess, bool) {
	a, ok := s.requireAccount(w, r)
	if !ok {
		return library.AlbumAccess{}, false
	}
	access, err := s.library.Album(r.Context(), chi.URLParam(r, "albumID"), a, minRole)
	if err != nil {
		s.apiError(w, r, err)
		return library.AlbumAccess{}, false
	}
	return access, true
}

func (s *Server) pageAlbum(w http.ResponseWriter, r *http.Request, minRole space.Role) (library.AlbumAccess, bool) {
	a, ok := pageAccount(w, r)
	if !ok {
		return library.AlbumAccess{}, false
	}
	access, err := s.library.Album(r.Context(), chi.URLParam(r, "albumID"), a, minRole)
	if err != nil {
		s.accessError(w, r, err, minRole)
		return library.AlbumAccess{}, false
	}
	return access, true
}

const errInvalidMultipart = validation.Error("invalid multipart form")

func (s *Server) uploadAlbumMedia(r *http.Request, access library.AlbumAccess) (media.MediaItem, error) {
	if err := r.ParseMultipartForm(s.cfg.MaxUploadBytes + (1 << 20)); err != nil {
		return media.MediaItem{}, errInvalidMultipart
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		return media.MediaItem{}, validation.Error("file required")
	}
	defer file.Close()
	ct := hdr.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/octet-stream"
	}
	return s.library.Media.UploadMedia(r.Context(), media.UploadOptions{
		AlbumID: access.Album.ID, UploadedBy: access.Account.ID, Filename: hdr.Filename,
		ContentType: ct, Size: hdr.Size, Body: file,
	})
}

func (s *Server) redirectAlbum(w http.ResponseWriter, r *http.Request, id, flash string, err error) {
	params := url.Values{}
	if err != nil {
		params.Set("error", s.errorMessage(r, err))
	} else {
		params.Set("flash", flash)
	}
	http.Redirect(w, r, "/albums/"+id+"?"+params.Encode(), http.StatusFound)
}
