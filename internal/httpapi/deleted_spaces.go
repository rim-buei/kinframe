package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handleSpaceDelete(w http.ResponseWriter, r *http.Request) {
	a, ok := s.pageAccount(w, r)
	if !ok {
		return
	}
	if r.PostFormValue("confirm") != "delete" {
		http.Error(w, "Confirm deletion.", 400)
		return
	}
	s.finishSpaceChange(w, r, s.library.Spaces.SoftDeleteSpace(r.Context(), chi.URLParam(r, "spaceID"), a.ID))
}

func (s *Server) handleSpaceRestore(w http.ResponseWriter, r *http.Request) {
	a, ok := s.pageAccount(w, r)
	if !ok {
		return
	}
	s.finishSpaceChange(w, r, s.library.Spaces.RestoreSpace(r.Context(), chi.URLParam(r, "spaceID"), a.ID))
}

func (s *Server) handleSpacePurge(w http.ResponseWriter, r *http.Request) {
	a, ok := s.pageAccount(w, r)
	if !ok {
		return
	}
	if r.PostFormValue("confirm") != "purge" {
		http.Error(w, "Confirm permanent deletion.", 400)
		return
	}
	s.finishSpaceChange(w, r, s.library.Media.PurgeSpace(r.Context(), chi.URLParam(r, "spaceID"), a.ID, r.PostFormValue("name")))
}

func (s *Server) finishSpaceChange(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		s.pageError(w, r, err)
		return
	}
	s.redirect(w, r, "/", http.StatusSeeOther)
}
