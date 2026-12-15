package httpapi

import (
	"context"
	"strings"

	"github.com/rim-buei/kinframe/internal/auth"
)

func (s *Server) adminEmail(email string) bool {
	return s.cfg.AdminEmail != "" && strings.EqualFold(email, s.cfg.AdminEmail)
}

func (s *Server) canCreateSpace(account auth.Account) bool {
	return s.cfg.SpaceCreationMode != "admin_only" || account.Provider == auth.ProviderGoogle && s.adminEmail(account.Email)
}

// Check the verified identity and the sealed return path before creating an
// account or issuing a session. Joining still requires explicit acceptance.
func (s *Server) allowLogin(ctx context.Context, id auth.Identity, returnTo string) bool {
	if s.adminEmail(id.Email) {
		return id.Provider == auth.ProviderGoogle && (id.GoogleHosted || s.cfg.DevFakeOIDC && id.Email == "dev@localhost")
	}
	if s.cfg.RegistrationMode != "invite_only" {
		return true
	}
	var member bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM accounts a JOIN memberships m ON m.account_id=a.id
 WHERE a.provider=? AND a.provider_subject=?)`, id.Provider, id.ProviderSubject).Scan(&member)
	if err != nil {
		return false
	}
	if member {
		return true
	}
	token, ok := strings.CutPrefix(returnTo, "/invite/")
	if !ok || token == "" || strings.ContainsAny(token, "/?#") {
		return false
	}
	_, _, err = s.library.Spaces.LookupInviteByToken(ctx, token)
	return err == nil
}
