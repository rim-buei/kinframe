package httpapi

import (
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"time"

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

// Give slow uploads their own budget. Context cancellation alone cannot
// interrupt a blocked request body read.
func uploadTimeout(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		deadline := time.Now().Add(30 * time.Minute)
		ctx, cancel := context.WithDeadline(r.Context(), deadline)
		defer cancel()
		controller := http.NewResponseController(w)
		if controller.SetReadDeadline(deadline) == nil {
			defer controller.SetReadDeadline(time.Time{})
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

const errInvalidMultipart = validation.Error("invalid multipart form")

// Stream the form one part at a time. The media store limits each original
// independently, without buffering the whole selection in memory or on disk.
func nextFile(reader *multipart.Reader) (*multipart.Part, error) {
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			return nil, io.EOF
		}
		if err != nil {
			return nil, errInvalidMultipart
		}
		if part.FormName() == "file" && part.FileName() != "" {
			return part, nil
		}
	}
}

func (s *Server) uploadPart(r *http.Request, access library.AlbumAccess, part *multipart.Part) (media.MediaItem, error) {
	ct := part.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/octet-stream"
	}
	return s.library.Media.UploadMedia(r.Context(), media.UploadOptions{
		AlbumID: access.Album.ID, UploadedBy: access.Account.ID, Filename: part.FileName(),
		ContentType: ct, Body: part,
	})
}

// The JSON API accepts one file per request.
func (s *Server) uploadAlbumMedia(r *http.Request, access library.AlbumAccess) (media.MediaItem, error) {
	reader, err := r.MultipartReader()
	if err != nil {
		return media.MediaItem{}, errInvalidMultipart
	}
	part, err := nextFile(reader)
	if err == io.EOF {
		return media.MediaItem{}, validation.Error("file required")
	}
	if err != nil {
		return media.MediaItem{}, err
	}
	return s.uploadPart(r, access, part)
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
