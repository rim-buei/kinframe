package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rim-buei/kinframe/internal/auth"
	"github.com/rim-buei/kinframe/internal/space"
)

type spaceAccess struct {
	Space   space.Space
	Member  space.Membership
	Account auth.Account
}

func (s *Server) loadSpace(r *http.Request, a auth.Account, min space.Role) (spaceAccess, error) {
	sp, m, err := s.spaces.RequireMembership(r.Context(), chi.URLParam(r, "spaceID"), a.ID, min)
	if err != nil {
		return spaceAccess{}, err
	}
	return spaceAccess{Space: sp, Member: m, Account: a}, nil
}

func (s *Server) apiSpace(w http.ResponseWriter, r *http.Request, min space.Role) (spaceAccess, bool) {
	a, ok := s.requireAccount(w, r)
	if !ok {
		return spaceAccess{}, false
	}
	access, err := s.loadSpace(r, a, min)
	if err != nil {
		writeSpaceErr(w, err)
		return spaceAccess{}, false
	}
	return access, true
}

func pageAccount(w http.ResponseWriter, r *http.Request) (auth.Account, bool) {
	a, ok := auth.AccountFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusFound)
	}
	return a, ok
}

func (s *Server) pageSpace(w http.ResponseWriter, r *http.Request, min space.Role) (spaceAccess, bool) {
	a, ok := pageAccount(w, r)
	if !ok {
		return spaceAccess{}, false
	}
	access, err := s.loadSpace(r, a, min)
	if err != nil {
		if min == space.RoleViewer {
			http.Error(w, "not found", http.StatusNotFound)
		} else {
			http.Error(w, "forbidden", http.StatusForbidden)
		}
		return spaceAccess{}, false
	}
	return access, true
}

type inviteOptions struct {
	Role       string `json:"role"`
	ExpiresInH *int   `json:"expires_in_hours"`
	MaxUses    *int   `json:"max_uses"`
}

func (s *Server) createInvite(r *http.Request, access spaceAccess, body inviteOptions) (space.CreatedInvite, error) {
	role := space.Role(body.Role)
	if role == "" {
		role = space.RoleViewer
	}
	var exp *time.Time
	if body.ExpiresInH != nil && *body.ExpiresInH > 0 {
		t := time.Now().UTC().Add(time.Duration(*body.ExpiresInH) * time.Hour)
		exp = &t
	}
	return s.spaces.CreateInvite(r.Context(), access.Space.ID, access.Account.ID, role, exp, body.MaxUses)
}

func (s *Server) inviteURL(token string) string {
	return strings.TrimRight(s.cfg.PublicBaseURL, "/") + "/invite/" + token
}
