package httpapi

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/rim-buei/kinframe/internal/auth"
)

func albumForm(t *testing.T, s *Server, path string, fields url.Values) *httptest.ResponseRecorder {
	t.Helper()
	ctx := auth.ContextWithAccount(t.Context(), auth.Account{ID: "u"})
	r := httptest.NewRequestWithContext(ctx, "POST", path, strings.NewReader(fields.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	s.http.Handler.ServeHTTP(w, r)
	return w
}

func TestManageAlbum(t *testing.T) {
	s := albumServer(t)
	ctx := t.Context()
	if _, err := s.db.Exec(`UPDATE memberships SET role='editor';
 INSERT INTO media(id,album_id,space_id,kind,original_key,byte_size,content_type,uploaded_by)
 VALUES ('q','a','s','photo','q.jpg',10,'image/jpeg','u'), ('v','a','s','video','v.mp4',10,'video/mp4','u')`); err != nil {
		t.Fatal(err)
	}
	edit := url.Values{"title": {" New title "}, "description": {"Family"}}
	albumForm(t, s, "/albums/a/edit", edit)
	al, err := s.library.Media.GetAlbum(ctx, "a")
	if err != nil || al.Title != "New title" || al.Description != "Family" {
		t.Fatal(al, err)
	}
	for _, tc := range []struct{ key, want string }{{"p", "p"}, {"v", "p"}, {"invalid", "p"}, {"", "q"}} {
		albumForm(t, s, "/albums/a/cover", url.Values{"cover": {tc.key}})
		cards, err := s.library.Media.ListAlbumCards(ctx, "s")
		if err != nil {
			t.Fatal(err)
		}
		for _, card := range cards {
			if card.ID == "a" && card.CoverID != tc.want {
				t.Fatal(card)
			}
		}
	}
	if _, err = s.db.Exec("UPDATE albums SET archive_state='glacier'"); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"cover", "edit"} {
		edit.Set("cover", "p")
		w := albumForm(t, s, "/albums/a/"+action, edit)
		if !strings.Contains(w.Header().Get("Location"), "error=") {
			t.Fatal(w.Header())
		}
	}
	if _, err = s.db.Exec("UPDATE memberships SET role='viewer'"); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"cover", "edit"} {
		if w := albumForm(t, s, "/albums/a/"+action, edit); w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
}
