package httpapi

import (
	"net/url"
	"strings"
	"testing"
)

func TestAlbumGalleryPages(t *testing.T) {
	s := pagedAlbum(t)
	w := albumRequest(s, "GET", "/albums/b?sort=oldest", "u")
	if w.Code != 200 || strings.Count(w.Body.String(), `class="media-item"`) != 48 || !strings.Contains(w.Body.String(), `?page=2&amp;sort=oldest#photos`) {
		t.Fatal(w.Code, "first page")
	}
	w = albumRequest(s, "GET", "/albums/b?page=2&sort=oldest", "u")
	body := w.Body.String()
	if strings.Count(body, `class="media-item"`) != 2 || strings.Contains(body, `rel="next"`) {
		t.Fatal("wrong last page")
	}
	for _, text := range []string{"49–50 of 50", "Select page", "/albums/b/selection?page=2&amp;sort=oldest", "/api/v1/media/49/file?kind=thumb"} {
		if !strings.Contains(body, text) {
			t.Fatalf("missing %s", text)
		}
	}
	w = albumForm(t, s, "/albums/b/selection?page=2&sort=oldest", url.Values{"action": {"delete"}, "media": {"49", "50"}})
	loc, err := url.Parse(w.Header().Get("Location"))
	if err != nil || loc.Query().Get("page") != "2" || loc.Query().Get("sort") != "oldest" {
		t.Fatal(loc, err)
	}
	w = albumRequest(s, "GET", loc.String(), "u")
	loc, err = url.Parse(w.Header().Get("Location"))
	if err != nil || loc.Query().Get("page") != "1" || loc.Query().Get("flash") == "" || loc.Query().Get("sort") != "oldest" {
		t.Fatal(loc, err)
	}
	w = albumRequest(s, "GET", loc.String(), "u")
	if strings.Contains(w.Body.String(), `class="pager"`) || strings.Count(w.Body.String(), `class="media-item"`) != 48 {
		t.Fatal("single page")
	}
}
