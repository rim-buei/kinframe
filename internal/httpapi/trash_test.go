package httpapi

import (
	"bytes"
	"net/url"
	"strings"
	"testing"

	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/testutil"
)

func TestTrashAccessAndRestore(t *testing.T) {
	s := albumServer(t)
	ctx := t.Context()
	st := s.library.Media
	item, err := st.UploadMedia(ctx, media.UploadOptions{AlbumID: "b", UploadedByAccountID: "u", Filename: "photo.jpg", ContentType: "image/jpeg", Body: bytes.NewReader(testutil.JPEG(t))})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SoftDeleteMedia(ctx, "b", item.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteAlbum(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	const base = "/spaces/family/trash"
	thumb := base + "/media/" + item.ID + "/thumb"
	file := "/api/media/" + item.ID + "/file?kind=original"
	forms := map[string]url.Values{base + "/albums/a/restore": {}, base + "/media/restore": {"media": {item.ID}}}
	role := func(role string) {
		if _, err := s.db.Exec("UPDATE memberships SET role=?", role); err != nil {
			t.Fatal(err)
		}
	}
	role("viewer")
	for _, path := range []string{base, thumb} {
		if w := albumRequest(s, "GET", path, "u"); w.Code != 403 {
			t.Fatal(path, w.Code)
		}
	}
	for path, fields := range forms {
		if w := albumForm(t, s, path, fields); w.Code != 403 {
			t.Fatal(path, w.Code)
		}
	}
	role("editor")
	w := albumRequest(s, "GET", base, "u")
	if w.Code != 200 || !strings.Contains(w.Body.String(), thumb) || !strings.Contains(w.Body.String(), "Restore album") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := albumRequest(s, "GET", thumb, "u"); w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatal(w.Code)
	}
	if w := albumRequest(s, "GET", file, "u"); w.Code != 404 {
		t.Fatal(w.Code)
	}
	for path, fields := range forms {
		if w := albumForm(t, s, path, fields); w.Code != 303 || !strings.Contains(w.Header().Get("Location"), "flash=") {
			t.Fatal(path, w.Code, w.Header())
		}
	}
	if w := albumRequest(s, "GET", thumb, "u"); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := albumRequest(s, "GET", file, "u"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w := albumRequest(s, "GET", base, "u"); !strings.Contains(w.Body.String(), "Trash is empty") {
		t.Fatal(w.Code)
	}
}

func TestTrashPurgeRequiresAdminAndConfirmation(t *testing.T) {
	s := albumServer(t)
	s.cfg.TrashRetentionDays = 30
	ctx := t.Context()
	st := s.library.Media
	if err := st.SoftDeleteMedia(ctx, "a", "p"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteAlbum(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	const base = "/spaces/family/trash"
	forms := map[string]url.Values{base + "/albums/b/purge": {"confirm": {"purge"}}, base + "/media/purge": {"media": {"p"}, "confirm": {"purge"}}}
	for _, role := range []string{"editor", "admin"} {
		if _, err := s.db.Exec("UPDATE memberships SET role=?", role); err != nil {
			t.Fatal(err)
		}
		page := albumRequest(s, "GET", base, "u").Body.String()
		if !strings.Contains(page, "30 days") {
			t.Fatal(page)
		}
		for path, fields := range forms {
			if role == "editor" {
				if strings.Contains(page, path) || albumForm(t, s, path, fields).Code != 403 {
					t.Fatal("editor can purge", path)
				}
				continue
			}
			if !strings.Contains(page, path) {
				t.Fatal("missing action", path)
			}
			if w := albumForm(t, s, path+"?confirm=purge", url.Values{"media": {"p"}}); w.Code != 400 {
				t.Fatal(path, w.Code)
			}
			if w := albumForm(t, s, path, fields); w.Code != 303 {
				t.Fatal(path, w.Code, w.Body.String())
			}
		}
	}
	if w := albumRequest(s, "GET", base, "u"); !strings.Contains(w.Body.String(), "Trash is empty") {
		t.Fatal(w.Body.String())
	}
}
