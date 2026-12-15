package httpapi

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rim-buei/kinframe/internal/auth"
)

func TestPrivateResponsesAndBrowserWrites(t *testing.T) {
	s := albumServer(t)
	ctx := auth.ContextWithAccount(t.Context(), auth.Account{ID: "u"})
	for _, path := range []string{"/", "/spaces/family", "/api/spaces/s", "/albums/a", "/login"} {
		w := albumRequest(s, "GET", path, "u")
		h := w.Header()
		if h.Get("Cache-Control") != "private, no-store" || h.Get("Referrer-Policy") != "no-referrer" || h.Get("X-Frame-Options") != "DENY" || h.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatal(path, h)
		}
	}
	for _, path := range []string{"/spaces/s/delete", "/spaces/family/trash/media/restore", "/auth/logout", "/api/spaces", "/albums/a/upload"} {
		r := httptest.NewRequestWithContext(ctx, "POST", path, nil)
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		w := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal(path, w.Code)
		}
	}
	if w := albumRequest(s, "GET", "/auth/logout", "u"); w.Code != 405 {
		t.Fatal(w.Code)
	}
	if w := albumRequest(s, "POST", "/auth/logout", "u"); w.Code != 302 {
		t.Fatal(w.Code)
	}
}

func TestJSONMetadataLimit(t *testing.T) {
	s := albumServer(t)
	ctx := auth.ContextWithAccount(t.Context(), auth.Account{ID: "u"})
	for body, status := range map[string]int{`{"name":"Example"}`: 201, `{"name":"Example"} {}`: 400, strings.Repeat(" ", 1<<20) + "{}": 413} {
		r := httptest.NewRequestWithContext(ctx, "POST", "/api/spaces", strings.NewReader(body))
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatal(status, w.Code)
		}
	}
}

func TestStaticAssetsConfined(t *testing.T) {
	s := albumServer(t)
	s.cfg.ThemesDir = t.TempDir()
	dir := filepath.Join(s.cfg.ThemesDir, "default", "static")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../private", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.cfg.ThemesDir, "private"), []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, code := range map[string]int{"": 404, "link": 404, "app.js": 200} {
		w := albumRequest(s, "GET", "/themes/default/static/"+name, "")
		if w.Code != code || !strings.Contains(w.Header().Get("Content-Security-Policy"), "script-src 'self'") {
			t.Fatal(w.Code, name)
		}
	}
}
