package library

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestBrowserLanguage(t *testing.T) {
	for header, want := range map[string]string{
		"": "en", "fr-FR": "en", "JA-jp,en;q=0.8": "ja", "ja;q=0.2,en-US;q=0.9": "en", "en,ja": "en", "de,ja;q=0.8": "ja", "ja;q=0": "en", "ja;q=bad": "en",
	} {
		if got := browserLanguage(header); got != want {
			t.Errorf("%q: got %s, want %s", header, got, want)
		}
	}
}

func TestJapaneseLanding(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Language", "ja-JP,en;q=0.8")
	w := httptest.NewRecorder()
	new(app).ServeHTTP(w, r)
	if w.Header().Get("Content-Language") != "ja" || !strings.Contains(w.Body.String(), `<html lang="ja">`) || !strings.Contains(w.Body.String(), "Google でログイン") {
		t.Fatal(w.Body.String())
	}
}

func TestJapaneseMessages(t *testing.T) {
	for _, match := range regexp.MustCompile(`{{t "([^"]+)"}}`).FindAllStringSubmatch(markup, -1) {
		if japanese[match[1]] == "" {
			t.Errorf("missing translation: %s", match[1])
		}
	}
}
