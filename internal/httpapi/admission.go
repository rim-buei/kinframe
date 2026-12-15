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
	return s.cfg.SpaceCreationMode != "admin_only" || account.IsInstanceAdmin
}

func (s *Server) bootstrapAdmin(id auth.Identity) bool {
	return s.adminEmail(id.Email) && id.Provider == auth.ProviderGoogle && (id.GoogleHosted || s.cfg.DevFakeOIDC && id.Email == "dev@localhost")
}

// Check the verified identity and the sealed return path before creating an
// account or issuing a session. Joining still requires explicit acceptance.
func (s *Server) allowLogin(ctx context.Context, id auth.Identity, returnTo string) bool {
	if s.cfg.RegistrationMode != "invite_only" {
		return true
	}
	var admitted bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM accounts a WHERE a.provider=? AND a.provider_subject=?
 AND (a.is_instance_admin=1 OR EXISTS(SELECT 1 FROM memberships m WHERE m.account_id=a.id)))
 OR (? AND NOT EXISTS(SELECT 1 FROM accounts WHERE is_instance_admin=1))`,
		id.Provider, id.ProviderSubject, s.bootstrapAdmin(id)).Scan(&admitted)
	if err != nil {
		return false
	}
	if admitted {
		return true
	}
	token, ok := strings.CutPrefix(returnTo, "/invite/")
	if !ok || token == "" || strings.ContainsAny(token, "/?#") {
		return false
	}
	_, _, err = s.library.Spaces.LookupInviteByToken(ctx, token)
	return err == nil
}
