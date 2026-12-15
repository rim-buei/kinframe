package httpapi

import (
	"encoding/base64"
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
		if !s.canCreateSpace(a) {
			s.pageError(w, r, space.ErrForbidden)
			return
		}
		name := strings.TrimSpace(r.FormValue("name"))
		sw, err := s.library.Spaces.CreateSpace(r.Context(), name, a.ID)
		if err != nil {
			s.renderSpacesHome(w, r, a, s.errorMessage(r, err))
			return
		}
		http.Redirect(w, r, "/spaces/"+sw.Space.Slug, http.StatusFound)
		return
	}
	s.renderSpacesHome(w, r, a, "")
}

func (s *Server) renderSpacesHome(w http.ResponseWriter, r *http.Request, a auth.Account, errMsg string) {
	list, err := s.library.Spaces.ListSpacesForAccount(r.Context(), a.ID)
	if err != nil {
		s.pageError(w, r, err)
		return
	}
	deleted, err := s.library.Spaces.DeletedSpaces(r.Context(), a.ID)
	if err != nil {
		s.pageError(w, r, err)
		return
	}
	s.renderPage(w, "spaces", map[string]any{
		"DisplayName":    a.DisplayName,
		"CanCreateSpace": s.canCreateSpace(a),
		"Spaces":         list, "Deleted": deleted,
		"Error": errMsg,
	})
}

func (s *Server) handleSpacePage(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageSpace(w, r, space.RoleViewer)
	if !ok {
		return
	}
	view, err := s.library.Overview(r.Context(), access)
	if err != nil {
		s.pageError(w, r, err)
		return
	}
	flash := r.URL.Query().Get("flash")
	newURL := r.URL.Query().Get("invite_url")
	token, local := strings.CutPrefix(newURL, s.inviteURL(""))
	if raw, err := base64.RawURLEncoding.DecodeString(token); !local || err != nil || len(raw) != 32 {
		newURL = ""
	}
	s.renderPage(w, "space", map[string]any{
		"DisplayName":  access.Account.DisplayName,
		"Space":        access.Space,
		"Role":         access.Member.Role,
		"Members":      view.Members,
		"Albums":       view.Albums,
		"CanEdit":      access.Member.Role.CanEditContent(),
		"CanInvite":    access.Member.Role.CanCreateInvite(),
		"Invites":      view.Invites,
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
	al, err := s.library.Media.CreateAlbum(r.Context(), access.Space.ID, r.FormValue("title"), r.FormValue("description"), access.Account.ID)
	if err != nil {
		http.Redirect(w, r, "/spaces/"+access.Space.Slug+"?error="+url.QueryEscape(s.errorMessage(r, err)), http.StatusFound)
		return
	}
	http.Redirect(w, r, "/albums/"+al.ID, http.StatusFound)
}

func (s *Server) handleSpaceCreateInviteForm(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageSpace(w, r, space.RoleAdmin)
	if !ok {
		return
	}
	created, err := s.library.CreateInvite(r.Context(), access, space.Role(r.FormValue("role")), nil, nil)
	if err != nil {
		http.Redirect(w, r, "/spaces/"+access.Space.Slug+"?error="+url.QueryEscape(s.errorMessage(r, err))+"#members", http.StatusFound)
		return
	}
	inviteURL := s.inviteURL(created.Token)
	http.Redirect(w, r, "/spaces/"+access.Space.Slug+"?flash="+url.QueryEscape("Invite created")+"&invite_url="+url.QueryEscape(inviteURL)+"#members", http.StatusFound)
}

func (s *Server) handleSpaceRevokeInviteForm(w http.ResponseWriter, r *http.Request) {
	access, ok := s.pageSpace(w, r, space.RoleAdmin)
	if !ok {
		return
	}
	if err := s.library.Spaces.RevokeInvite(r.Context(), access.Space.ID, chi.URLParam(r, "inviteID")); err != nil {
		http.Redirect(w, r, "/spaces/"+access.Space.Slug+"?error="+url.QueryEscape(s.errorMessage(r, err))+"#members", http.StatusFound)
		return
	}
	http.Redirect(w, r, "/spaces/"+access.Space.Slug+"?flash="+url.QueryEscape("Invite revoked")+"#members", http.StatusFound)
}

func (s *Server) handleInvitePage(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	inv, sp, err := s.library.Spaces.LookupInviteByToken(r.Context(), token)
	if err != nil {
		s.pageError(w, r, err)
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
	sp, _, err := s.library.Spaces.AcceptInvite(r.Context(), token, a.ID)
	if err != nil {
		http.Redirect(w, r, "/invite/"+token+"?error="+url.QueryEscape(s.errorMessage(r, err)), http.StatusFound)
		return
	}
	http.Redirect(w, r, "/spaces/"+sp.Slug, http.StatusFound)
}
