package httpapi

import (
	"strings"
	"testing"

	"github.com/rim-buei/kinframe/internal/auth"
	"github.com/rim-buei/kinframe/internal/space"
)

func TestInviteOnlyAdmission(t *testing.T) {
	s := albumServer(t)
	s.cfg.AdminEmail = "admin@gmail.com"
	s.cfg.RegistrationMode = "invite_only"
	s.cfg.SpaceCreationMode = "admin_only"
	ctx := t.Context()
	id := auth.Identity{Provider: auth.ProviderGoogle, ProviderSubject: "new", Email: "ADMIN@gmail.com"}
	if s.allowLogin(ctx, id, "") {
		t.Fatal("unverified admin")
	}
	id.GoogleHosted = true
	if !s.allowLogin(ctx, id, "") || !s.canCreateSpace(auth.Account{Provider: id.Provider, Email: id.Email}) {
		t.Fatal("admin blocked")
	}
	id.Email = "family@gmail.com"
	if s.allowLogin(ctx, id, "") || s.allowLogin(ctx, id, "/invite/invalid") {
		t.Fatal("outsider admitted")
	}
	inv, err := s.library.Spaces.CreateInvite(ctx, "s", "u", space.RoleViewer, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	path := "/invite/" + inv.Token
	if !s.allowLogin(ctx, id, path) {
		t.Fatal("invite blocked")
	}
	if err = s.library.Spaces.RevokeInvite(ctx, "s", inv.Invite.ID); err != nil {
		t.Fatal(err)
	}
	if s.allowLogin(ctx, id, path) {
		t.Fatal("revoked invite accepted")
	}
	id.ProviderSubject = "sub"
	if !s.allowLogin(ctx, id, "") {
		t.Fatal("member blocked")
	}
	for _, path := range []string{"/spaces", "/api/spaces"} {
		if w := albumRequest(s, "POST", path, "u"); w.Code != 403 {
			t.Fatal(path, w.Code)
		}
	}
	if w := albumRequest(s, "GET", "/", "u"); w.Code != 200 || strings.Contains(w.Body.String(), "New space") {
		t.Fatal("unexpected create control", w.Code)
	}
}
