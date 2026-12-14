package httpapi

import (
	"net/url"
	"strings"
	"testing"

	"github.com/rim-buei/kinframe/internal/space"
)

func TestDeletedSpaceLifecycle(t *testing.T) {
	s := albumServer(t)
	ctx := t.Context()
	exec := func(q string) {
		t.Helper()
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	post := func(action string, fields url.Values, want int) {
		t.Helper()
		w := albumForm(t, s, "/spaces/s/"+action, fields)
		if w.Code != want {
			t.Fatalf("%s: got %d, want %d: %s", action, w.Code, want, w.Body.String())
		}
	}
	del := url.Values{"confirm": {"delete"}}
	purge := url.Values{"confirm": {"purge"}, "slug": {"family"}}
	inv, err := s.library.Spaces.CreateInvite(ctx, "s", "u", space.RoleViewer, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	exec("UPDATE memberships SET role='admin'")
	post("delete", del, 404)
	exec("UPDATE memberships SET role='owner'")
	post("purge", purge, 404)
	post("delete", nil, 400)
	post("delete", del, 303)
	if w := albumRequest(s, "GET", "/spaces/family", "u"); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := albumRequest(s, "GET", "/", "u"); !strings.Contains(w.Body.String(), "/spaces/s/restore") {
		t.Fatal(w.Body.String())
	}
	exec("UPDATE memberships SET role='admin'")
	post("restore", nil, 404)
	post("purge", purge, 404)
	if w := albumRequest(s, "GET", "/", "u"); strings.Contains(w.Body.String(), "Family") {
		t.Fatal("listed deleted space")
	}
	exec("UPDATE memberships SET role='owner'")
	post("restore", nil, 303)
	if _, _, err := s.library.Spaces.AcceptInvite(ctx, inv.Token, "u"); err != space.ErrInviteGone {
		t.Fatal(err)
	}
	if w := albumRequest(s, "GET", "/spaces/family", "u"); !strings.Contains(w.Body.String(), "/spaces/s/delete") {
		t.Fatal(w.Body.String())
	}
	post("delete", del, 303)
	post("purge", url.Values{"confirm": {"purge"}, "slug": {"wrong"}}, 404)
	exec(`INSERT INTO jobs(id,type,album_id,space_id) VALUES('j','album_archive','a','s');
 INSERT INTO space_settings(space_id) VALUES ('s');
 INSERT INTO media_derivatives(id,media_id,kind,sha256_hex,object_key,byte_size,width,height) VALUES('t','p','thumb',lower(hex(zeroblob(32))),'t.jpg',5,1,1)`)
	post("purge", purge, 400)
	exec("UPDATE jobs SET status='succeeded'")
	post("purge", purge, 303)
	post("restore", nil, 404)
	for table, want := range map[string]int{"spaces": 0, "memberships": 0, "space_settings": 0, "albums": 0, "jobs": 0, "invite_links": 0, "media": 0, "media_derivatives": 0, "object_cleanup": 2, "accounts": 1} {
		var n int
		if err := s.db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil || n != want {
			t.Fatal(table, n, err)
		}
	}
}
