package httpapi

import (
	"bytes"
	"image/jpeg"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rim-buei/kinframe/internal/auth"
	"github.com/rim-buei/kinframe/internal/config"
	"github.com/rim-buei/kinframe/internal/storage"
	"github.com/rim-buei/kinframe/internal/testutil"
)

func albumServer(t *testing.T) *Server {
	t.Helper()
	database := testutil.Database(t, t.TempDir())
	_, err := database.Exec(`
 INSERT INTO accounts(id,provider,provider_subject,email) VALUES ('u','google','sub','u@example.org');
 INSERT INTO spaces(id,name,created_by_account_id) VALUES ('s','Family','u');
 INSERT INTO memberships(id,space_id,account_id,role) VALUES ('m','s','u','owner');
 INSERT INTO albums(id,space_id,title,created_by_account_id) VALUES ('a','s','Trip','u'),('b','s','Home','u');
 INSERT INTO media(id,album_id,space_id,kind,sha256_hex,object_key,byte_size,content_type,uploaded_by_account_id)
 VALUES ('p','a','s','photo',lower(hex(zeroblob(32))),'photo.jpg',100,'image/jpeg','u');`)
	if err != nil {
		t.Fatal(err)
	}
	objects, err := storage.NewFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewServer(config.Config{MaxUploadBytes: 1 << 20}, database, slog.Default(), nil, nil, objects)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func albumRequest(s *Server, method, path, user string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	if user != "" {
		r = r.WithContext(auth.ContextWithAccount(r.Context(), auth.Account{ID: user}))
	}
	w := httptest.NewRecorder()
	s.http.Handler.ServeHTTP(w, r)
	return w
}

func TestAlbumJobRoutes(t *testing.T) {
	for _, action := range []string{"archive", "restore"} {
		for _, prefix := range []string{"", "/api/v1"} {
			t.Run(prefix+"/"+action, func(t *testing.T) {
				s := albumServer(t)
				path := prefix + "/albums/a/" + action
				initial, next := "hot", "archiving"
				if action == "restore" {
					initial, next = "glacier", "restoring"
				}
				if _, err := s.db.Exec("UPDATE albums SET archive_state=?", initial); err != nil {
					t.Fatal(err)
				}
				w := albumRequest(s, "POST", path, "")
				if prefix == "" && w.Header().Get("Location") != "/login" || prefix != "" && w.Code != 401 {
					t.Fatal(w.Code, w.Header())
				}
				for _, role := range []string{"viewer", "editor", "admin", "owner"} {
					if _, err := s.db.Exec("UPDATE memberships SET role=?", role); err != nil {
						t.Fatal(err)
					}
					w = albumRequest(s, "POST", path, "u")
					allowed := role == "admin" || role == "owner"
					if !allowed && w.Code != 403 {
						t.Fatalf("%s: got %d", role, w.Code)
					}
					if allowed && prefix == "" && (w.Code != 302 || !strings.Contains(w.Header().Get("Location"), "flash=")) {
						t.Fatal(w.Header())
					}
					if allowed && prefix != "" && (w.Code != 202 || !strings.Contains(w.Body.String(), next)) {
						t.Fatal(w.Code, w.Body.String())
					}
					al, err := s.library.Media.GetAlbum(t.Context(), "a")
					if err != nil {
						t.Fatal(err)
					}
					if !allowed {
						if string(al.ArchiveState) != initial || al.ArchiveJobID != "" {
							t.Fatal(al)
						}
						continue
					}
					job, err := s.jobs.Get(t.Context(), al.ArchiveJobID)
					if err != nil || string(job.Type) != "album_"+action || string(al.ArchiveState) != next {
						t.Fatal(job, al, err)
					}
					if _, err = s.db.Exec("DELETE FROM jobs"); err != nil {
						t.Fatal(err)
					}
					if _, err = s.db.Exec("UPDATE albums SET archive_state=?, archive_job_id=NULL", initial); err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}
}

func TestAlbumDeletionScope(t *testing.T) {
	s := albumServer(t)
	post := func(album string) *httptest.ResponseRecorder {
		return albumRequest(s, "POST", "/albums/"+album+"/media/p/delete", "u")
	}
	if w := post("b"); w.Code != 404 {
		t.Errorf("wrong album: %d %s", w.Code, w.Header().Get("Location"))
	}
	if _, err := s.db.Exec("UPDATE albums SET archive_state='glacier'"); err != nil {
		t.Fatal(err)
	}
	if w := post("a"); !strings.Contains(w.Header().Get("Location"), "error=") {
		t.Errorf("archived: %v", w.Header())
	}
	item, err := s.library.Media.GetMedia(t.Context(), "p")
	if err != nil || item.DeletedAt != nil {
		t.Fatal("photo was not preserved", err)
	}
	if _, err = s.db.Exec("UPDATE albums SET archive_state='hot'"); err != nil {
		t.Fatal(err)
	}
	if w := post("a"); !strings.Contains(w.Header().Get("Location"), "flash=Deleted") {
		t.Fatal(w.Header())
	}
	if w := albumRequest(s, "DELETE", "/api/v1/media/p", "outsider"); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := albumRequest(s, "DELETE", "/api/v1/media/p", "u"); w.Code != 204 {
		t.Fatal(w.Code)
	}
}

func TestUploadAuthorizationBeforeParsing(t *testing.T) {
	s := albumServer(t)
	for _, path := range []string{"/albums/a/upload", "/api/v1/albums/a/media"} {
		if w := albumRequest(s, "POST", path, "outsider"); w.Code != 403 {
			t.Fatal(path, w.Code)
		}
		w := albumRequest(s, "POST", path, "u")
		if strings.HasPrefix(path, "/api/v1") {
			if w.Code != 400 || !strings.Contains(w.Body.String(), "invalid multipart form") {
				t.Fatal(w.Code, w.Body.String())
			}
		} else if !strings.Contains(w.Header().Get("Location"), "error=invalid+upload") {
			t.Fatal(w.Header())
		}
	}
}

func TestAlbumJPEGUpload(t *testing.T) {
	for _, path := range []string{"/albums/b/upload", "/api/v1/albums/b/media"} {
		t.Run(path, func(t *testing.T) {
			s := albumServer(t)
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			part, err := form.CreateFormFile("file", "trip.jpg")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = part.Write(testutil.JPEG(t)); err != nil {
				t.Fatal(err)
			}
			if err = form.Close(); err != nil {
				t.Fatal(err)
			}
			ctx := auth.ContextWithAccount(t.Context(), auth.Account{ID: "u"})
			r := httptest.NewRequestWithContext(ctx, http.MethodPost, path, &body)
			r.Header.Set("Content-Type", form.FormDataContentType())
			w := httptest.NewRecorder()
			s.http.Handler.ServeHTTP(w, r)
			if strings.HasPrefix(path, "/api/v1") {
				if w.Code != http.StatusCreated {
					t.Fatal(w.Code, w.Body.String())
				}
			} else if w.Header().Get("Location") != "/albums/b?flash=Uploaded" {
				t.Fatal(w.Header())
			}
			items, err := s.library.Media.ListMedia(ctx, "b")
			if err != nil || len(items) != 1 || items[0].UploadedByAccountID != "u" {
				t.Fatal(items, err)
			}
			preview := albumRequest(s, "GET", "/api/v1/media/"+items[0].ID+"/file?kind=preview", "u")
			if _, err = jpeg.Decode(preview.Body); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMountedAlbum(t *testing.T) {
	base := albumServer(t)
	s, err := NewServer(config.Config{PublicBaseURL: "https://example.com/photos", ThemesDir: "../../themes"}, base.db, base.logger, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/photos/albums/a":                        "data-endpoint=\"/photos/api/v1/albums/a/media\"",
		"/photos/api/v1/albums/a/media":           "/photos/api/v1/media/p/file?kind=thumb",
		"/photos/spaces/s/trash":                  "href=\"/photos/spaces/s\"",
		"/photos/themes/default/static/upload.js": "fetch(",
	} {
		w := albumRequest(s, "GET", path, "u")
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s returned %d, missing %s", path, w.Code, want)
		}
	}
	if w := albumRequest(s, "POST", "/photos/albums/a/archive", "u"); !strings.HasPrefix(w.Header().Get("Location"), "/photos/albums/a?") {
		t.Fatal(w.Header())
	}
}
