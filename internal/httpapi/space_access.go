package httpapi

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/rim-buei/kinframe/internal/auth"
	"github.com/rim-buei/kinframe/internal/library"
	"github.com/rim-buei/kinframe/internal/space"
)

func (s *Server) apiSpace(w http.ResponseWriter, r *http.Request, min space.Role) (library.SpaceAccess, bool) {
	a, ok := s.requireAccount(w, r)
	if !ok {
		return library.SpaceAccess{}, false
	}
	access, err := s.library.Space(r.Context(), chi.URLParam(r, "spaceID"), a, min)
	if err != nil {
		s.apiError(w, r, err)
		return library.SpaceAccess{}, false
	}
	return access, true
}

func (s *Server) pageAccount(w http.ResponseWriter, r *http.Request) (auth.Account, bool) {
	a, ok := auth.AccountFromContext(r.Context())
	if !ok {
		s.redirect(w, r, "/login", http.StatusFound)
	}
	return a, ok
}

func (s *Server) pageSpace(w http.ResponseWriter, r *http.Request, min space.Role) (library.SpaceAccess, bool) {
	a, ok := s.pageAccount(w, r)
	if !ok {
		return library.SpaceAccess{}, false
	}
	access, err := s.library.Space(r.Context(), chi.URLParam(r, "spaceID"), a, min)
	if err != nil {
		s.accessError(w, r, err, min)
		return library.SpaceAccess{}, false
	}
	return access, true
}

type inviteOptions struct {
	Role       string `json:"role"`
	ExpiresInH *int   `json:"expires_in_hours"`
	MaxUses    *int   `json:"max_uses"`
}

func (s *Server) inviteURL(token string) string {
	return strings.TrimRight(s.cfg.PublicBaseURL, "/") + "/invite/" + token
}
