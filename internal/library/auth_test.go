package library

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
	"github.com/awslabs/aws-lambda-go-api-proxy/httpadapter"
	"github.com/rim-buei/kinframe/internal/auth"
)

type googleStub struct{}

func (googleStub) Configured(p auth.Provider) bool { return p == auth.ProviderGoogle }
func (googleStub) AuthCodeURL(_ auth.Provider, state string) (string, error) {
	return "https://accounts.example/?state=" + url.QueryEscape(state), nil
}

func (googleStub) Exchange(_ context.Context, _ auth.OIDCState, code string) (auth.Identity, error) {
	if code == "guest" {
		return auth.Identity{ProviderSubject: "guest", Email: "guest@example.org"}, nil
	}
	if code != "ok" {
		return auth.Identity{}, denied
	}
	return auth.Identity{ProviderSubject: "owner", GoogleHosted: true, Email: "owner@gmail.com"}, nil
}

func invoke(t *testing.T, a *app, method, path, query string, cookies ...string) events.APIGatewayV2HTTPResponse {
	t.Helper()
	event := events.APIGatewayV2HTTPRequest{Version: "2.0", RawPath: path, RawQueryString: query, Cookies: cookies, Headers: map[string]string{"host": "api.example"}}
	event.RequestContext.DomainName = "api.example"
	event.RequestContext.HTTP.Method = method
	event.RequestContext.HTTP.Path = path
	res, err := httpadapter.NewV2(a).ProxyWithContext(t.Context(), event)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestFormOrigin(t *testing.T) {
	a := &app{origin: "https://family.example"}
	page := httptest.NewRecorder()
	a.ServeHTTP(page, httptest.NewRequest("GET", "/", nil))
	if got := page.Header().Get("Referrer-Policy"); got != "same-origin" {
		t.Fatalf("unexpected form referrer policy %q", got)
	}
	// A POST to a nonexistent route reaches routing only after origin validation.
	for origin, want := range map[string]int{
		a.origin: http.StatusNotFound, "null": http.StatusForbidden,
		"": http.StatusForbidden, "https://other.example": http.StatusForbidden,
	} {
		req := httptest.NewRequest("POST", "/missing", nil)
		req.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("origin %q got %d, want %d", origin, w.Code, want)
		}
	}
}

func TestGateway(t *testing.T) {
	a := &app{origin: "https://family.example", oidc: googleStub{}}
	a.seal, _ = auth.NewSealer(strings.Repeat("x", 32))
	if got := invoke(t, a, "GET", "/", ""); got.StatusCode != 200 || !strings.Contains(got.Body, "Continue with Google") {
		t.Fatal(got.StatusCode)
	}
	if got := invoke(t, a, "POST", "/", ""); got.StatusCode != 403 {
		t.Fatal(got.StatusCode)
	}
	if got := invoke(t, a, "GET", "/auth/callback/google", "state=bad"); got.StatusCode != 403 {
		t.Fatal(got.StatusCode)
	}
	if got := invoke(t, a, "GET", "/login", "invite=bad"); got.StatusCode != 400 {
		t.Fatal(got.StatusCode)
	}
	if got := invoke(t, a, "GET", "/login", ""); got.StatusCode != 302 || len(got.Cookies) != 1 || !strings.Contains(got.Cookies[0], "HttpOnly") {
		t.Fatal(got.StatusCode)
	}
}

func googleLogin(t *testing.T, a *app, code, query string) string {
	t.Helper()
	a.admin = "owner@gmail.com"
	a.oidc = googleStub{}
	a.seal, _ = auth.NewSealer(strings.Repeat("x", 32))
	start := invoke(t, a, "GET", "/login", query)
	if start.StatusCode != 302 || len(start.Cookies) != 1 {
		t.Fatal(start.StatusCode)
	}
	state, err := http.ParseSetCookie(start.Cookies[0])
	if err != nil {
		t.Fatal(err)
	}
	res := invoke(t, a, "GET", "/auth/callback/google", "code="+code+"&state="+url.QueryEscape(state.Value), state.Name+"="+state.Value)
	want := "/?" + query
	if code, ok := strings.CutPrefix(query, "short="); ok {
		want = "/s/" + code
	}
	if res.StatusCode != 303 || (query != "" && res.Headers["Location"] != want) {
		t.Fatal(res.StatusCode)
	}
	for _, raw := range res.Cookies {
		c, err := http.ParseSetCookie(raw)
		if err == nil && c.Name == "__Host-session" && c.Secure && c.HttpOnly {
			return c.Value
		}
	}
	t.Fatal("missing session")
	return ""
}
