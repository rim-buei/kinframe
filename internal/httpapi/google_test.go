package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/rim-buei/kinframe/internal/auth"
	"github.com/rim-buei/kinframe/internal/config"
)

type googleDiscovery struct{}

func (googleDiscovery) RoundTrip(r *http.Request) (*http.Response, error) {
	const metadata = `{"issuer":"https://accounts.google.com","authorization_endpoint":"https://accounts.google.com/o/oauth2/v2/auth"}`
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(metadata)), Header: http.Header{"Content-Type": {"application/json"}}}, nil
}

func TestGoogleOnlyLogin(t *testing.T) {
	for _, prefix := range []string{"", "/photos"} {
		t.Run("mount"+prefix, func(t *testing.T) { testGoogleLogin(t, prefix) })
	}
}
func testGoogleLogin(t *testing.T, prefix string) {
	cfg := config.Config{PublicBaseURL: "https://family.test" + prefix, GoogleClientID: "test-client", GoogleClientSecret: "test-secret"}
	ctx := oidc.ClientContext(t.Context(), &http.Client{Transport: googleDiscovery{}})
	client, err := BuildOIDC(ctx, cfg, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	sealer, err := auth.NewSealer("test-secret")
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewServer(cfg, nil, slog.Default(), client, sealer, nil)
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	if prefix != "" {
		for _, path := range []string{"/login", "/photos2/login", "/api/v1/me"} {
			if get(path).Code != 404 {
				t.Fatal(path)
			}
		}
		if w := get(prefix + "?a=1"); w.Code != 308 || w.Header().Get("Location") != prefix+"/?a=1" {
			t.Fatal(w.Header())
		}
		if get(prefix+"/api/v1/me").Code != 401 {
			t.Fatal("API not mounted")
		}
	}
	page := get(prefix + "/login").Body.String()
	if !strings.Contains(page, `href="`+prefix+`/auth/login/google"`) || strings.Count(page, "/auth/login/") != 1 || strings.Contains(page, "/login/email") {
		t.Fatal(page)
	}
	start := get(prefix + "/auth/login/google")
	u, err := url.Parse(start.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if start.Code != 302 || u.Scheme != "https" || u.Host != "accounts.google.com" || q.Get("client_id") != cfg.GoogleClientID || q.Get("redirect_uri") != cfg.PublicBaseURL+"/auth/callback/google" || q.Get("state") == "" {
		t.Fatal("unexpected Google redirect")
	}
	for _, path := range []string{"/auth/login/apple", "/auth/callback/apple", "/auth/login/dev", "/login/confirm"} {
		if w := get(prefix + path); w.Code < 400 {
			t.Errorf("%s returned %d", path, w.Code)
		}
	}
}
