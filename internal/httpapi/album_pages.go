package httpapi

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/go-chi/chi/v5"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/space"
	"github.com/rim-buei/kinframe/internal/validation"
)

func (s *Server) handleAlbumPage(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageAlbum(w, r, space.RoleViewer)
	if !ok {
		return
	}
	al, sp, m := access.Album, access.Space, access.Member
	mode := r.URL.Query().Get("sort")
	if mode != "uploaded" && mode != "oldest" {
		mode = "newest"
	}
	number, err := pageNumber(r, "page", 1)
	if err != nil {
		s.pageError(w, r, err)
		return
	}
	page, err := s.library.Media.MediaPage(r.Context(), al.ID, mode, number, media.DefaultPageSize)
	if err != nil {
		s.pageError(w, r, err)
		return
	}
	if last := max(1, page.Pages); number > last {
		params := r.URL.Query()
		params.Set("page", fmt.Sprint(last))
		http.Redirect(w, r, "/albums/"+al.ID+"?"+params.Encode(), http.StatusFound)
		return
	}
	items := page.Items
	var targets []media.Album
	if m.Role.CanEditContent() && al.ArchiveState == media.ArchiveHot && len(items) > 0 {
		albums, err := s.library.Media.ListAlbums(r.Context(), sp.ID)
		if err != nil {
			s.pageError(w, r, err)
			return
		}
		for _, other := range albums {
			if other.ID != al.ID && other.ArchiveState == media.ArchiveHot {
				targets = append(targets, other)
			}
		}
	}
	var failure string
	if al.ArchiveJobID != "" && (al.ArchiveState == media.ArchiveHot || al.ArchiveState == media.ArchiveGlacier) && m.Role.CanArchive() {
		j, err := s.jobs.Get(r.Context(), al.ArchiveJobID)
		if err != nil {
			s.pageError(w, r, err)
			return
		}
		if j.Status == "failed" {
			failure = fmt.Sprintf("Storage job stopped. %d of %d originals processed before recovery, %d failed.", j.Completed, j.Total, j.Failed)
			if al.ArchiveState == media.ArchiveGlacier {
				failure += " Check storage access, then restore originals to reconcile the album."
			}
		}
	}
	s.renderPage(w, "album", map[string]any{
		"StorageFailure": failure,
		"S3":             s.usesS3,
		"DisplayName":    access.Account.DisplayName,
		"Album":          al,
		"UploadLimit":    s.library.Media.UploadLimit(al),
		"Media":          items,
		"Page":           page,
		"Prev":           number - 1,
		"Next":           number + 1,
		"FirstItem":      (number-1)*page.Size + 1,
		"LastItem":       (number-1)*page.Size + len(items),
		"Sort":           mode,
		"Targets":        targets,
		"SpaceID":        sp.ID,
		"SpaceName":      sp.Name,
		"CanEdit":        m.Role.CanEditContent(),
		"CanArchive":     m.Role.CanArchive(),
		"StateLabel":     archiveStateLabel(al.ArchiveState),
		"Flash":          r.URL.Query().Get("flash"),
		"Error":          r.URL.Query().Get("error"),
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
	reader, err := r.MultipartReader()
	if err != nil {
		s.redirectAlbum(w, r, access.Album.ID, "", validation.Error("invalid upload"))
		return
	}
	saved, failed := 0, 0
	var first error
	for {
		part, err := nextFile(reader)
		if err == io.EOF {
			break
		}
		if err != nil {
			failed++
			if first == nil {
				first = err
			}
			break
		}
		if _, err = s.uploadPart(r, access, part, ""); err != nil {
			failed++
			if first == nil {
				first = err
			}
		} else {
			saved++
		}
	}
	switch {
	case saved+failed == 0:
		s.redirectAlbum(w, r, access.Album.ID, "", validation.Error("file required"))
	case saved+failed == 1:
		s.redirectAlbum(w, r, access.Album.ID, "Uploaded", first)
	case failed > 0:
		message := fmt.Sprintf("%d uploaded, %d failed. First error: %s", saved, failed, s.errorMessage(r, first))
		s.redirectAlbum(w, r, access.Album.ID, "", validation.Error(message))
	default:
		s.redirectAlbum(w, r, access.Album.ID, fmt.Sprintf("Uploaded %d files", saved), nil)
	}
}

func (s *Server) handleAlbumDeleteMediaForm(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageAlbum(w, r, space.RoleEditor)
	if !ok {
		return
	}
	err := s.library.Media.SoftDeleteMedia(r.Context(), access.Album.ID, chi.URLParam(r, "mediaID"))
	if errors.Is(err, media.ErrNotFound) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	s.redirectAlbum(w, r, access.Album.ID, "Deleted", err)
}

func (s *Server) handleAlbumDeleteForm(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageAlbum(w, r, space.RoleEditor)
	if !ok {
		return
	}
	if err := s.library.Media.DeleteAlbum(r.Context(), access.Album.ID); err != nil {
		s.redirectAlbum(w, r, access.Album.ID, "", err)
		return
	}
	http.Redirect(w, r, "/spaces/"+access.Space.ID+"?flash="+url.QueryEscape("Album deleted"), http.StatusFound)
}

func (s *Server) handleAlbumEditForm(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageAlbum(w, r, space.RoleEditor)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", 400)
		return
	}
	_, err := s.library.Media.UpdateAlbum(r.Context(), access.Album.ID, r.PostForm.Get("title"), r.PostForm.Get("description"))
	s.redirectAlbum(w, r, access.Album.ID, "Album updated", err)
}

func (s *Server) handleCoverForm(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageAlbum(w, r, space.RoleEditor)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil || !r.PostForm.Has("cover") {
		http.Error(w, "invalid cover", 400)
		return
	}
	err := s.library.Media.SetCover(r.Context(), access.Album.ID, r.PostForm.Get("cover"))
	s.redirectAlbum(w, r, access.Album.ID, "Album cover updated", err)
}

func (s *Server) handleSelection(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageAlbum(w, r, space.RoleEditor)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid selection", http.StatusBadRequest)
		return
	}
	ids := r.PostForm["media"]
	action := r.PostForm.Get("action")
	err := s.library.Media.ChangeSelection(r.Context(), access.Album.ID, action, r.PostForm.Get("target"), ids)
	verb := "Moved"
	if action == "delete" {
		verb = "Deleted"
	}
	s.redirectAlbum(w, r, access.Album.ID, fmt.Sprintf("%s %d selected", verb, len(ids)), err)
}
