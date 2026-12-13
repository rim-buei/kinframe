package httpapi

import (
	"strings"
	"testing"
	"time"

	"github.com/rim-buei/kinframe/internal/space"
)

func TestInviteStatusMatchesAvailability(t *testing.T) {
	for _, state := range []string{"active", "expired", "revoked", "exhausted"} {
		t.Run(state, func(t *testing.T) {
			s := albumServer(t)
			ctx := t.Context()
			expiry := time.Now().Add(time.Hour)
			if state == "expired" {
				expiry = time.Now().Add(-time.Hour)
			}
			limit := 1
			inv, err := s.library.Spaces.CreateInvite(ctx, "s", "u", space.RoleViewer, &expiry, &limit)
			if err != nil {
				t.Fatal(err)
			}
			switch state {
			case "revoked":
				err = s.library.Spaces.RevokeInvite(ctx, "s", inv.Invite.ID)
			case "exhausted":
				_, _, err = s.library.Spaces.AcceptInvite(ctx, inv.Token, "u")
			}
			if err != nil {
				t.Fatal(err)
			}
			page := albumRequest(s, "GET", "/spaces/family", "u")
			if page.Code != 200 || !strings.Contains(page.Body.String(), "<td>"+state+"</td>") {
				t.Fatal("wrong page status", page.Code)
			}
			active := state == "active"
			if strings.Contains(page.Body.String(), inv.Invite.ID+"/revoke") != active {
				t.Fatal("wrong revoke control")
			}
			api := albumRequest(s, "GET", "/api/spaces/s/invites", "u")
			if api.Code != 200 || !strings.Contains(api.Body.String(), `"status":"`+state+`"`) {
				t.Fatal("wrong API status", api.Code)
			}
			if target := albumRequest(s, "GET", "/invite/"+inv.Token, ""); (target.Code == 200) != active {
				t.Fatal(target.Code)
			}
		})
	}
}
