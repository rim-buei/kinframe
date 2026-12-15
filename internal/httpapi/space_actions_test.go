package httpapi

import (
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/rim-buei/kinframe/internal/auth"
	"github.com/rim-buei/kinframe/internal/config"
	"github.com/rim-buei/kinframe/internal/space"
)

func TestSpaceAccessAndInvites(t *testing.T) {
	s := albumServer(t)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r = r.WithContext(auth.ContextWithAccount(t.Context(), auth.Account{ID: "u"}))
		w := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(w, r)
		return w
	}
	for _, role := range []string{"viewer", "editor", "admin", "owner"} {
		if _, err := s.db.Exec("UPDATE memberships SET role=?", role); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"/spaces/s", "/api/v1/spaces/s", "/api/v1/spaces/s/members"} {
			if w := request("GET", path, ""); w.Code != 200 {
				t.Fatalf("%s %s: %d", role, path, w.Code)
			}
		}
		allowed := role == "owner" || role == "admin"
		for _, path := range []string{"/spaces/s/invites", "/api/v1/spaces/s/invites"} {
			w := request("POST", path, "{}")
			if !allowed {
				if w.Code != 403 {
					t.Fatalf("%s %s: %d", role, path, w.Code)
				}
				continue
			}
			if strings.HasPrefix(path, "/api/v1") {
				var result struct{ Role, Token string }
				if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Role != "viewer" || result.Token == "" {
					t.Fatal(w.Body.String())
				}
			} else if !strings.Contains(w.Header().Get("Location"), "invite_url=") || !strings.HasSuffix(w.Header().Get("Location"), "#members") {
				t.Fatal(w.Header())
			}
		}
	}
	if w := request("POST", "/spaces/s/invites?role=owner", ""); !strings.Contains(w.Header().Get("Location"), "error=") {
		t.Fatal(w.Header())
	}
	if w := request("POST", "/api/v1/spaces/s/invites", `{"role":"owner"}`); w.Code != 400 {
		t.Fatal(w.Code)
	}
	if w := request("POST", "/spaces/s/invites/missing/revoke", ""); !strings.Contains(w.Header().Get("Location"), "error=") {
		t.Fatal(w.Header())
	}
	invites, err := s.library.Spaces.ListInvites(t.Context(), "s")
	if err != nil || len(invites) != 4 {
		t.Fatal(len(invites), err)
	}
}

func TestGuestLoginReturnsToInvite(t *testing.T) {
	for _, prefix := range []string{"", "/family/photos"} {
		t.Run("mount"+prefix, func(t *testing.T) { testGuestInvite(t, prefix) })
	}
}
func testGuestInvite(t *testing.T, prefix string) {
	base := albumServer(t)
	cfg := config.Config{DevFakeOIDC: true, PublicBaseURL: "http://family.test" + prefix, SessionTTL: time.Hour}
	oidc, err := BuildOIDC(t.Context(), cfg, base.logger)
	if err != nil {
		t.Fatal(err)
	}
	sealer, err := auth.NewSealer("test-sealer")
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewServer(cfg, base.db, base.logger, oidc, sealer, nil)
	if err != nil {
		t.Fatal(err)
	}
	one := 1
	inv, err := s.library.Spaces.CreateInvite(t.Context(), "s", "u", space.RoleEditor, nil, &one)
	if err != nil {
		t.Fatal(err)
	}
	path := prefix + "/invite/" + inv.Token
	if s.inviteURL(inv.Token) != "http://family.test"+path {
		t.Fatal("incorrect invitation URL")
	}
	cookies := map[string]*http.Cookie{}
	visit := func(method, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(w, r)
		for _, c := range w.Result().Cookies() {
			if c.Path != prefix+"/" {
				t.Fatal(c.Path)
			}
			cookies[c.Name] = c
		}
		return w
	}
	link := func(w *httptest.ResponseRecorder, prefix string) string {
		t.Helper()
		match := regexp.MustCompile(`href="(` + regexp.QuoteMeta(prefix) + `[^"]*)"`).FindStringSubmatch(w.Body.String())
		if len(match) != 2 {
			t.Fatalf("missing link %s: %s", prefix, w.Body.String())
		}
		return html.UnescapeString(match[1])
	}
	login := link(visit("GET", path), prefix+"/login?")
	guest := link(visit("GET", login), prefix+"/auth/login/dev?as=guest")
	callback := visit("GET", guest).Header().Get("Location")
	if w := visit("GET", callback); w.Header().Get("Location") != path {
		t.Fatal(w.Header())
	}
	if w := visit("POST", path+"/accept"); w.Header().Get("Location") != prefix+"/spaces/s" {
		t.Fatal(w.Header())
	}
	if w := visit("GET", path); w.Code != 400 {
		t.Fatal("exhausted link still visible")
	}
	var role string
	err = s.db.QueryRow(`SELECT role FROM memberships JOIN accounts ON accounts.id=account_id WHERE provider_subject='dev-fake-guest' AND space_id='s'`).Scan(&role)
	if err != nil || role != "editor" {
		t.Fatal(role, err)
	}
}

func TestCanonicalSpaceRoutes(t *testing.T) {
	s := albumServer(t)
	for _, path := range []string{"/api/spaces/s", "/api/v1/spaces/family", "/spaces/family"} {
		if w := albumRequest(s, "GET", path, "u"); w.Code != 404 {
			t.Fatal(path, w.Code)
		}
	}
}
