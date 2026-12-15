package httpapi

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/rim-buei/kinframe/internal/auth"
)

type loginPageData struct {
	Google   bool
	Dev      bool
	Any      bool
	Error    string
	ReturnTo string
}

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	returnTo := sanitizeReturnTo(r.URL.Query().Get("return_to"))
	if _, ok := auth.AccountFromContext(r.Context()); ok {
		dest := returnTo
		if dest == "" {
			dest = "/"
		}
		s.redirect(w, r, dest, http.StatusFound)
		return
	}
	d := loginPageData{
		Google:   s.oidc != nil && s.oidc.Configured(auth.ProviderGoogle),
		Dev:      s.oidc != nil && s.oidc.Configured(auth.ProviderDev),
		Error:    r.URL.Query().Get("error"),
		ReturnTo: returnTo,
	}

	d.Any = d.Google || d.Dev
	s.renderPage(w, "login", d)
}

func (s *Server) handleAuthStart(w http.ResponseWriter, r *http.Request) {
	if s.oidc == nil || s.sessions == nil {
		http.Error(w, "auth not configured", http.StatusServiceUnavailable)
		return
	}
	provider, err := auth.ParseProvider(chi.URLParam(r, "provider"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if !s.oidc.Configured(provider) {
		http.Error(w, "provider not configured", http.StatusServiceUnavailable)
		return
	}
	returnTo := sanitizeReturnTo(r.URL.Query().Get("return_to"))
	st, err := auth.NewOIDCState(provider, returnTo)
	if err != nil {
		s.logger.Error("oidc state", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if provider == auth.ProviderDev {
		st.DevPersona = strings.TrimSpace(r.URL.Query().Get("as"))
		if st.DevPersona == "" {
			st.DevPersona = "dev"
		}
	}
	sealed, err := auth.SealState(s.sealer, st)
	if err != nil {
		s.logger.Error("seal state", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	s.sessions.SetStateCookie(w, sealed)
	urlStr, err := s.oidc.AuthCodeURL(provider, auth.StateParam(sealed))
	if err != nil {
		if errors.Is(err, auth.ErrNotConfigured) {
			http.Error(w, "provider not configured", http.StatusServiceUnavailable)
			return
		}
		s.logger.Error("auth url", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, urlStr, http.StatusFound)
}

func (s *Server) handleAuthCallback(w http.ResponseWriter, r *http.Request) {
	if s.oidc == nil || s.sessions == nil || s.sealer == nil {
		http.Error(w, "auth not configured", http.StatusServiceUnavailable)
		return
	}
	provider, err := auth.ParseProvider(chi.URLParam(r, "provider"))
	if err != nil {
		http.NotFound(w, r)
		return
	}

	if err := r.ParseForm(); err != nil {
		s.redirect(w, r, "/login?error="+url.QueryEscape("invalid callback"), http.StatusFound)
		return
	}
	if e := r.Form.Get("error"); e != "" {
		desc := r.Form.Get("error_description")
		msg := e
		if desc != "" {
			msg = desc
		}
		s.redirect(w, r, "/login?error="+url.QueryEscape(msg), http.StatusFound)
		return
	}

	stateParam := r.Form.Get("state")
	cookieState, err := auth.ReadStateCookie(r)
	if err != nil || stateParam == "" || !subtleConstantTimeEq(stateParam, cookieState) {
		s.redirect(w, r, "/login?error="+url.QueryEscape("invalid state"), http.StatusFound)
		return
	}
	st, err := auth.OpenState(s.sealer, cookieState, provider)
	if err != nil {
		s.redirect(w, r, "/login?error="+url.QueryEscape("expired or invalid state"), http.StatusFound)
		return
	}
	s.sessions.ClearStateCookie(w)

	code := r.Form.Get("code")
	ident, err := s.oidc.Exchange(r.Context(), st, code)
	if err != nil {
		s.logger.Warn("oidc exchange failed", "provider", provider)
		s.redirect(w, r, "/login?error="+url.QueryEscape("sign-in failed"), http.StatusFound)
		return
	}

	if !s.allowLogin(r.Context(), ident, st.ReturnTo) {
		s.redirect(w, r, "/login?error="+url.QueryEscape("Sign-in unavailable. Use an active invitation or contact the administrator."), http.StatusFound)
		return
	}
	account, err := auth.RecordLogin(r.Context(), s.db, ident, s.bootstrapAdmin(ident))
	if err != nil {
		s.logger.Error("upsert account", "err", err)
		s.redirect(w, r, "/login?error="+url.QueryEscape("account error"), http.StatusFound)
		return
	}
	if _, err := s.sessions.Create(r.Context(), w, account.ID); err != nil {
		s.logger.Error("create session", "err", err)
		s.redirect(w, r, "/login?error="+url.QueryEscape("session error"), http.StatusFound)
		return
	}

	dest := st.ReturnTo
	if dest == "" {
		dest = "/"
	}
	s.redirect(w, r, dest, http.StatusFound)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if s.sessions != nil {
		if err := s.sessions.Revoke(r.Context(), w, r); err != nil {
			s.pageError(w, r, err)
			return
		}
	}
	s.redirect(w, r, "/login", http.StatusFound)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	a, ok := auth.AccountFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":                a.ID,
		"is_instance_admin": a.IsInstanceAdmin,
		"provider":          a.Provider,
		"email":             a.Email,
		"display_name":      a.DisplayName,
		"avatar_url":        a.AvatarURL,
	})
}

func sanitizeReturnTo(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || !strings.HasPrefix(v, "/") || strings.HasPrefix(v, "//") || strings.ContainsAny(v, "\\\r\n\t") {
		return ""
	}
	u, err := url.Parse(v)
	if err != nil || strings.Contains(u.Path, "\\") {
		return ""
	}
	for _, part := range strings.Split(u.Path, "/") {
		if part == ".." || part == "." {
			return ""
		}
	}
	return v
}

func subtleConstantTimeEq(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
