package httpapi

import (
	"io"
	"net/http"
	"net/url"

	"github.com/go-chi/chi/v5"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/space"
)

func (s *Server) handleTrash(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageSpace(w, r, space.RoleEditor)
	if !ok {
		return
	}
	page, err := pageNumber(r, "page", 1)
	if err != nil {
		s.pageError(w, r, err)
		return
	}
	entries, more, err := s.library.Media.ListTrash(r.Context(), access.Space.ID, page)
	if err != nil {
		s.pageError(w, r, err)
		return
	}
	selectable := false
	for _, e := range entries {
		if e.Kind != "album" && e.State == media.ArchiveHot {
			selectable = true
			break
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	s.renderPage(w, "trash", map[string]any{
		"Space": access.Space, "DisplayName": access.Account.DisplayName,
		"CanPurge": access.Member.Role.AtLeast(space.RoleAdmin), "RetentionDays": s.cfg.TrashRetentionDays,
		"Entries": entries, "Selectable": selectable, "Page": page, "Prev": page - 1, "Next": page + 1, "More": more,
		"Flash": r.URL.Query().Get("flash"), "Error": r.URL.Query().Get("error"),
	})
}

func (s *Server) handleTrashRestore(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageSpace(w, r, space.RoleEditor)
	if !ok {
		return
	}
	var err error
	if id := chi.URLParam(r, "albumID"); id != "" {
		err = s.library.Media.RestoreAlbum(r.Context(), access.Space.ID, id)
	} else {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Invalid selection", http.StatusBadRequest)
			return
		}
		err = s.library.Media.RestoreMedia(r.Context(), access.Space.ID, r.PostForm["media"])
	}
	q := url.Values{"flash": {"Restored to the original location."}}
	if err != nil {
		q = url.Values{"error": {s.errorMessage(r, err)}}
	}
	http.Redirect(w, r, "/spaces/"+access.Space.Slug+"/trash?"+q.Encode(), http.StatusSeeOther)
}

// Deleted originals and previews remain inaccessible through the gallery.
func (s *Server) handleTrashThumb(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageSpace(w, r, space.RoleEditor)
	if !ok {
		return
	}
	ctx := r.Context()
	item, err := s.library.Media.GetMedia(ctx, chi.URLParam(r, "mediaID"))
	if err != nil {
		s.pageError(w, r, err)
		return
	}
	if item.SpaceID != access.Space.ID || item.DeletedAt == nil {
		http.NotFound(w, r)
		return
	}
	if _, err := s.library.Media.GetAlbum(ctx, item.AlbumID); err != nil {
		s.pageError(w, r, err)
		return
	}
	rc, ct, err := s.library.Media.OpenObject(ctx, item, "thumb")
	if err != nil {
		s.pageError(w, r, err)
		return
	}
	defer rc.Close()
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", ct)
	_, _ = io.Copy(w, rc)
}

func (s *Server) handleTrashPurge(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageSpace(w, r, space.RoleAdmin)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil || r.PostForm.Get("confirm") != "purge" {
		http.Error(w, "Confirm permanent deletion.", http.StatusBadRequest)
		return
	}
	var err error
	if id := chi.URLParam(r, "albumID"); id != "" {
		err = s.library.Media.PurgeAlbum(r.Context(), access.Space.ID, id)
	} else {
		err = s.library.Media.PurgeMedia(r.Context(), access.Space.ID, r.PostForm["media"])
	}
	if err != nil {
		s.pageError(w, r, err)
		return
	}
	http.Redirect(w, r, "/spaces/"+access.Space.Slug+"/trash?flash="+url.QueryEscape("Permanently deleted. File cleanup is queued."), http.StatusSeeOther)
}
