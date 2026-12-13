package httpapi

import (
	"bytes"
	"image"
	"image/jpeg"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rim-buei/kinframe/internal/auth"
	"github.com/rim-buei/kinframe/internal/config"
	"github.com/rim-buei/kinframe/internal/db"
	"github.com/rim-buei/kinframe/internal/storage"
)

func albumServer(t *testing.T) *Server {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err = db.Migrate(t.Context(), database); err != nil {
		t.Fatal(err)
	}
	_, err = database.Exec(`
 INSERT INTO accounts(id,provider,provider_subject,email) VALUES ('u','google','sub','u@example.org');
 INSERT INTO spaces(id,name,slug,created_by_account_id) VALUES ('s','Family','family','u');
 INSERT INTO memberships(id,space_id,account_id,role) VALUES ('m','s','u','owner');
 INSERT INTO albums(id,space_id,title,created_by) VALUES ('a','s','Trip','u'),('b','s','Home','u');
 INSERT INTO media(id,album_id,space_id,kind,original_key,byte_size,content_type,uploaded_by)
 VALUES ('p','a','s','photo','photo.jpg',100,'image/jpeg','u');`)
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
		for _, prefix := range []string{"", "/api"} {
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
					al, err := s.media.GetAlbum(t.Context(), "a")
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
	item, err := s.media.GetMedia(t.Context(), "p")
	if err != nil || item.DeletedAt != nil {
		t.Fatal("photo was not preserved", err)
	}
	if _, err = s.db.Exec("UPDATE albums SET archive_state='hot'"); err != nil {
		t.Fatal(err)
	}
	if w := post("a"); !strings.Contains(w.Header().Get("Location"), "flash=Deleted") {
		t.Fatal(w.Header())
	}
	if w := albumRequest(s, "DELETE", "/api/media/p", "outsider"); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := albumRequest(s, "DELETE", "/api/media/p", "u"); w.Code != 204 {
		t.Fatal(w.Code)
	}
}

func TestUploadAuthorizationBeforeParsing(t *testing.T) {
	s := albumServer(t)
	for _, path := range []string{"/albums/a/upload", "/api/albums/a/media"} {
		if w := albumRequest(s, "POST", path, "outsider"); w.Code != 403 {
			t.Fatal(path, w.Code)
		}
		w := albumRequest(s, "POST", path, "u")
		if strings.HasPrefix(path, "/api") {
			if w.Code != 400 || !strings.Contains(w.Body.String(), "invalid multipart form") {
				t.Fatal(w.Code, w.Body.String())
			}
		} else if !strings.Contains(w.Header().Get("Location"), "error=invalid+upload") {
			t.Fatal(w.Header())
		}
	}
}

func TestAlbumJPEGUpload(t *testing.T) {
	for _, path := range []string{"/albums/b/upload", "/api/albums/b/media"} {
		t.Run(path, func(t *testing.T) {
			s := albumServer(t)
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			part, err := form.CreateFormFile("file", "trip.jpg")
			if err != nil {
				t.Fatal(err)
			}
			if err = jpeg.Encode(part, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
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
			if strings.HasPrefix(path, "/api") {
				if w.Code != http.StatusCreated {
					t.Fatal(w.Code, w.Body.String())
				}
			} else if w.Header().Get("Location") != "/albums/b?flash=Uploaded" {
				t.Fatal(w.Header())
			}
			items, err := s.media.ListMedia(ctx, "b")
			if err != nil || len(items) != 1 || items[0].UploadedBy != "u" {
				t.Fatal(items, err)
			}
			preview := albumRequest(s, "GET", "/api/media/"+items[0].ID+"/file?kind=preview", "u")
			if _, err = jpeg.Decode(preview.Body); err != nil {
				t.Fatal(err)
			}
		})
	}
}
