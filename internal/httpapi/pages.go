package httpapi

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/rim-buei/kinframe/internal/auth"
	"github.com/rim-buei/kinframe/internal/space"
)

func (s *Server) handleSpacesHome(w http.ResponseWriter, r *http.Request) {
	a, ok := pageAccount(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodPost {
		name := strings.TrimSpace(r.FormValue("name"))
		sw, err := s.spaces.CreateSpace(r.Context(), name, a.ID)
		if err != nil {
			s.renderSpacesHome(w, a, nil, err.Error())
			return
		}
		http.Redirect(w, r, "/spaces/"+sw.Space.Slug, http.StatusFound)
		return
	}
	list, err := s.spaces.ListSpacesForAccount(r.Context(), a.ID)
	if err != nil {
		s.logger.Error("list spaces ui", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	s.renderSpacesHome(w, a, list, "")
}

func (s *Server) renderSpacesHome(w http.ResponseWriter, a auth.Account, list []space.SpaceWithRole, errMsg string) {
	s.renderPage(w, "spaces", map[string]any{
		"DisplayName": a.DisplayName,
		"Spaces":      list,
		"Error":       errMsg,
	})
}

func (s *Server) handleSpacePage(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageSpace(w, r, space.RoleViewer)
	if !ok {
		return
	}
	members, err := s.spaces.ListMembers(r.Context(), access.Space.ID)
	if err != nil {
		http.Error(w, "Could not load members.", 500)
		return
	}
	albums, err := s.media.ListAlbumCards(r.Context(), access.Space.ID)
	if err != nil {
		http.Error(w, "Could not load albums.", 500)
		return
	}
	var invites []space.InviteLink
	canInvite := access.Member.Role.CanCreateInvite()
	if canInvite {
		invites, err = s.spaces.ListInvites(r.Context(), access.Space.ID)
		if err != nil {
			http.Error(w, "Could not load invites.", 500)
			return
		}
	}
	flash := r.URL.Query().Get("flash")
	newURL := r.URL.Query().Get("invite_url")
	s.renderPage(w, "space", map[string]any{
		"DisplayName":  access.Account.DisplayName,
		"Space":        access.Space,
		"Role":         access.Member.Role,
		"Members":      members,
		"Albums":       albums,
		"CanEdit":      access.Member.Role.CanEditContent(),
		"CanInvite":    canInvite,
		"Invites":      invites,
		"NewInviteURL": newURL,
		"Flash":        flash,
		"Error":        r.URL.Query().Get("error"),
	})
}

func (s *Server) handleSpaceCreateAlbumForm(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageSpace(w, r, space.RoleEditor)
	if !ok {
		return
	}
	al, err := s.media.CreateAlbum(r.Context(), access.Space.ID, r.FormValue("title"), r.FormValue("description"), access.Account.ID)
	if err != nil {
		http.Redirect(w, r, "/spaces/"+access.Space.Slug+"?error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	http.Redirect(w, r, "/albums/"+al.ID, http.StatusFound)
}

func (s *Server) handleSpaceCreateInviteForm(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageSpace(w, r, space.RoleAdmin)
	if !ok {
		return
	}
	created, err := s.createInvite(r, access, inviteOptions{Role: r.FormValue("role")})
	if err != nil {
		http.Redirect(w, r, "/spaces/"+access.Space.Slug+"?error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	inviteURL := s.inviteURL(created.Token)
	http.Redirect(w, r, "/spaces/"+access.Space.Slug+"?flash="+url.QueryEscape("Invite created")+"&invite_url="+url.QueryEscape(inviteURL), http.StatusFound)
}

func (s *Server) handleSpaceRevokeInviteForm(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageSpace(w, r, space.RoleAdmin)
	if !ok {
		return
	}
	if err := s.spaces.RevokeInvite(r.Context(), access.Space.ID, chi.URLParam(r, "inviteID")); err != nil {
		http.Redirect(w, r, "/spaces/"+access.Space.Slug+"?error="+url.QueryEscape("Could not revoke this invite."), http.StatusFound)
		return
	}
	http.Redirect(w, r, "/spaces/"+access.Space.Slug+"?flash="+url.QueryEscape("Invite revoked"), http.StatusFound)
}

func (s *Server) handleInvitePage(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	inv, sp, err := s.spaces.LookupInviteByToken(r.Context(), token)
	if err != nil {
		http.Error(w, "invalid invite", http.StatusBadRequest)
		return
	}
	_, loggedIn := auth.AccountFromContext(r.Context())
	s.renderPage(w, "invite", map[string]any{
		"SpaceName": sp.Name,
		"Role":      inv.DefaultRole,
		"Token":     token,
		"LoggedIn":  loggedIn,
		"ReturnTo":  "/invite/" + token,
		"Error":     r.URL.Query().Get("error"),
	})
}

func (s *Server) handleInviteAcceptForm(w http.ResponseWriter, r *http.Request) {
	a, ok := auth.AccountFromContext(r.Context())
	if !ok {
		token := chi.URLParam(r, "token")
		http.Redirect(w, r, "/login?return_to="+url.QueryEscape("/invite/"+token), http.StatusFound)
		return
	}
	token := chi.URLParam(r, "token")
	sp, _, err := s.spaces.AcceptInvite(r.Context(), token, a.ID)
	if err != nil {
		http.Redirect(w, r, "/invite/"+token+"?error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	http.Redirect(w, r, "/spaces/"+sp.Slug, http.StatusFound)
}
