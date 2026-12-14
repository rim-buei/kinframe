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
 INSERT INTO media(id,album_id,space_id,kind,sha256_hex,object_key,byte_size,content_type,uploaded_by_account_id)
 VALUES ('q','a','s','photo',lower(hex(zeroblob(32))),'q.jpg',10,'image/jpeg','u'), ('v','a','s','video',lower(hex(zeroblob(32))),'v.mp4',10,'video/mp4','u')`); err != nil {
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

func TestSelectionForm(t *testing.T) {
	s := albumServer(t)
	submit := func(action, target string, ids ...string) *httptest.ResponseRecorder {
		return albumForm(t, s, "/albums/a/selection", url.Values{"action": {action}, "target": {target}, "media": ids})
	}
	exec := func(sql string) {
		t.Helper()
		if _, err := s.db.Exec(sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO media(id,album_id,space_id,kind,sha256_hex,object_key,byte_size,content_type,uploaded_by_account_id)
 VALUES ('q','a','s','photo',lower(hex(zeroblob(32))),'q.jpg',10,'image/jpeg','u');
 UPDATE media SET is_cover=1,upload_key='key',upload_album_id='a' WHERE id='p';
 INSERT INTO spaces(id,name,slug,created_by_account_id) VALUES ('other','Other','other','u');
 INSERT INTO albums(id,space_id,title,created_by_account_id) VALUES ('c','other','Other','u');
 UPDATE memberships SET role='viewer';`)
	if w := submit("delete", "", "p"); w.Code != 403 {
		t.Fatal(w.Code)
	}
	exec("UPDATE memberships SET role='editor'")
	checkRejected := func(w *httptest.ResponseRecorder) {
		t.Helper()
		if !strings.Contains(w.Header().Get("Location"), "error=") {
			t.Fatal(w.Code, w.Header())
		}
		if items, err := s.library.Media.ListMedia(t.Context(), "a"); err != nil || len(items) != 2 {
			t.Fatal(items, err)
		}
	}
	checkRejected(submit("move", "c", "p"))
	checkRejected(submit("delete", "", "p", "missing"))
	checkRejected(submit("move", "", "p"))
	checkRejected(submit("delete", "", "q", "q"))
	exec("UPDATE albums SET max_items=1 WHERE id='b'")
	checkRejected(submit("move", "b", "p", "q"))
	exec("UPDATE albums SET max_items=NULL,max_upload_bytes=50 WHERE id='b'")
	checkRejected(submit("move", "b", "p", "q"))
	exec("UPDATE albums SET max_upload_bytes=NULL,archive_state='glacier' WHERE id='b'")
	checkRejected(submit("move", "b", "p", "q"))
	exec("UPDATE albums SET archive_state='hot'")
	if w := submit("move", "b", "p", "q"); !strings.Contains(w.Header().Get("Location"), "flash=") {
		t.Fatal(w.Header())
	}
	items, err := s.library.Media.ListMedia(t.Context(), "b")
	if err != nil || len(items) != 2 || items[0].IsCover || items[1].IsCover {
		t.Fatal(items, err)
	}
	var origin string
	if err := s.db.QueryRow("SELECT upload_album_id FROM media WHERE id='p'").Scan(&origin); err != nil || origin != "a" {
		t.Fatal(origin, err)
	}
	albumForm(t, s, "/albums/b/selection", url.Values{"action": {"delete"}, "media": {"p", "q"}})
	if items, err := s.library.Media.ListMedia(t.Context(), "b"); err != nil || len(items) != 0 {
		t.Fatal(items, err)
	}
}
