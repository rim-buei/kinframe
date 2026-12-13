package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/go-chi/chi/v5"
	"github.com/rim-buei/kinframe/internal/auth"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/space"
)

type albumAccess struct {
	Album   media.Album
	Space   space.Space
	Member  space.Membership
	Account auth.Account
}

func (s *Server) loadAlbum(ctx context.Context, id string, a auth.Account, minRole space.Role) (albumAccess, error) {
	al, err := s.media.GetAlbum(ctx, id)
	if err != nil {
		return albumAccess{}, err
	}
	sp, m, err := s.spaces.RequireMembership(ctx, al.SpaceID, a.ID, minRole)
	if err != nil {
		return albumAccess{}, err
	}
	return albumAccess{Album: al, Space: sp, Member: m, Account: a}, nil
}

func (s *Server) apiAlbum(w http.ResponseWriter, r *http.Request, minRole space.Role) (albumAccess, bool) {
	a, ok := s.requireAccount(w, r)
	if !ok {
		return albumAccess{}, false
	}
	access, err := s.loadAlbum(r.Context(), chi.URLParam(r, "albumID"), a, minRole)
	if err != nil {
		writeMediaErr(w, err)
		return albumAccess{}, false
	}
	return access, true
}

func (s *Server) pageAlbum(w http.ResponseWriter, r *http.Request, minRole space.Role) (albumAccess, bool) {
	a, ok := auth.AccountFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusFound)
		return albumAccess{}, false
	}
	access, err := s.loadAlbum(r.Context(), chi.URLParam(r, "albumID"), a, minRole)
	if err != nil {
		// A read-only page must not disclose a private album's existence.
		switch {
		case errors.Is(err, space.ErrForbidden) && minRole != space.RoleViewer:
			http.Error(w, "forbidden", http.StatusForbidden)
		case errors.Is(err, space.ErrForbidden), errors.Is(err, space.ErrNotFound), errors.Is(err, media.ErrNotFound):
			http.Error(w, "not found", http.StatusNotFound)
		default:
			s.logger.Error("load album", "err", err)
			http.Error(w, "Could not load album.", http.StatusInternalServerError)
		}
		return albumAccess{}, false
	}
	return access, true
}

var errInvalidMultipart = errors.New("invalid multipart form")

func (s *Server) uploadAlbumMedia(r *http.Request, access albumAccess) (media.MediaItem, error) {
	if err := r.ParseMultipartForm(s.cfg.MaxUploadBytes + (1 << 20)); err != nil {
		return media.MediaItem{}, errInvalidMultipart
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		return media.MediaItem{}, errors.New("file required")
	}
	defer file.Close()
	ct := hdr.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/octet-stream"
	}
	return s.media.UploadMedia(r.Context(), media.UploadOptions{
		AlbumID: access.Album.ID, UploadedBy: access.Account.ID, Filename: hdr.Filename,
		ContentType: ct, Size: hdr.Size, Body: file,
	})
}

func redirectAlbum(w http.ResponseWriter, r *http.Request, id, flash string, err error) {
	params := url.Values{}
	if err != nil {
		params.Set("error", err.Error())
	} else {
		params.Set("flash", flash)
	}
	http.Redirect(w, r, "/albums/"+id+"?"+params.Encode(), http.StatusFound)
}
