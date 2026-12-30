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

func TestNamesKeepTheirOriginalLanguage(t *testing.T) {
	ui := screen{
		User:  session{User: "U-owner", Name: "Summer"},
		Space: membership{metadata: metadata{SK: "S-home"}, Name: "Family"},
		Album: album{task: task{metadata: metadata{SK: "A-trip"}, State: stateHot}, Name: "Holiday"},
		Media: []mediaItem{{task: task{metadata: metadata{SK: "M-photo"}, State: stateReady}, Name: "House.jpg"}},
	}
	for lang, share := range map[string]string{"en": "Share album", "ja": "アルバムを共有"} {
		var out strings.Builder
		if err := localizedTemplate(lang).Execute(&out, ui); err != nil {
			t.Fatal(err)
		}
		for _, token := range []string{`<span translate="no">Summer</span>`, `<h1 translate="no">Holiday</h1>`, `<a class="back" translate="no" data-back-space`, `Family</a>`, `<strong translate="no">House.jpg</strong>`, share} {
			if !strings.Contains(out.String(), token) {
				t.Errorf("%s missing %q", lang, token)
			}
		}
	}
}

func TestLinkAndArchiveLabels(t *testing.T) {
	ui := screen{
		User: session{User: "U-owner"}, LinksView: true, Link: "https://example.org/s/",
		Links: []sharingLink{{Code: "one", Items: []string{"M-one"}}, {Code: "two", Items: []string{"M-one", "M-two"}}},
	}
	for lang, labels := range map[string][]string{
		"en": {"View selection · 1 item at creation</a>", "View selection · 2 items at creation</a>", "30 days"},
		"ja": {"共有内容を表示 · 作成時1件</a>", "共有内容を表示 · 作成時2件</a>", "30日"},
	} {
		var out strings.Builder
		tmpl := localizedTemplate(lang)
		if err := tmpl.Execute(&out, ui); err != nil {
			t.Fatal(err)
		}
		if err := tmpl.ExecuteTemplate(&out, "days", 30); err != nil {
			t.Fatal(err)
		}
		for _, want := range append(labels, `data-subject="https://example.org/s/one"`, `data-subject="https://example.org/s/two"`) {
			if !strings.Contains(out.String(), want) {
				t.Errorf("%s missing %q", lang, want)
			}
		}
	}
}
