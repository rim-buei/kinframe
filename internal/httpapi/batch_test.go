package httpapi

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/rim-buei/kinframe/internal/auth"
	"github.com/rim-buei/kinframe/internal/testutil"
)

func TestBatchUploadForm(t *testing.T) {
	photo := testutil.JPEG(t)
	for _, tc := range []struct {
		name    string
		files   [][]byte
		count   int
		message string
	}{
		{"two photos", [][]byte{photo, photo}, 2, "Uploaded 2 files"},
		{"invalid middle file", [][]byte{photo, []byte("bad"), photo}, 2, "2 uploaded, 1 failed. First error: invalid image"},
		{"per-file limit", [][]byte{make([]byte, 1<<20+1), photo}, 1, "1 uploaded, 1 failed. First error: file exceeds upload limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := albumServer(t)
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			for _, data := range tc.files {
				part, err := form.CreateFormFile("file", "photo.jpg")
				if err != nil {
					t.Fatal(err)
				}
				if _, err = part.Write(data); err != nil {
					t.Fatal(err)
				}
			}
			if err := form.Close(); err != nil {
				t.Fatal(err)
			}
			ctx := auth.ContextWithAccount(t.Context(), auth.Account{ID: "u"})
			req := httptest.NewRequestWithContext(ctx, "POST", "/albums/b/upload", &body)
			req.Header.Set("Content-Type", form.FormDataContentType())
			w := httptest.NewRecorder()
			s.http.Handler.ServeHTTP(w, req)
			loc, err := url.Parse(w.Header().Get("Location"))
			if err != nil || loc.Path != "/albums/b" || loc.Query().Get("flash")+loc.Query().Get("error") != tc.message {
				t.Fatal(w.Code, loc, err)
			}
			items, err := s.library.Media.ListMedia(ctx, "b")
			if err != nil || len(items) != tc.count {
				t.Fatal(len(items), err)
			}
		})
	}
}

func TestUploadKeyAPI(t *testing.T) {
	s := albumServer(t)
	ctx := auth.ContextWithAccount(t.Context(), auth.Account{ID: "u"})
	photo := testutil.JPEG(t)
	const key = "9b8109cb-76cd-4a25-8c60-cd8f9dbc8fe5"
	for _, tc := range []struct {
		key  string
		data []byte
		want int
	}{
		{"bad", photo, 400}, {key, photo, 201}, {key, photo, 201}, {key, append(photo, 1), 409}, {"", photo, 201},
	} {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, err := form.CreateFormFile("file", "a.jpg")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(tc.data); err != nil {
			t.Fatal(err)
		}
		if err = form.Close(); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequestWithContext(ctx, "POST", "/api/v1/albums/b/media", &body)
		r.Header.Set("Content-Type", form.FormDataContentType())
		r.Header.Set("Idempotency-Key", tc.key)
		w := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if items, err := s.library.Media.ListMedia(ctx, "b"); err != nil || len(items) != 2 {
		t.Fatal(items, err)
	}
}

func TestUploadCapacityRefusal(t *testing.T) {
	s := albumServer(t)
	s.library.Media.Disk.Minimum = 1 << 62
	ctx := auth.ContextWithAccount(t.Context(), auth.Account{ID: "u"})
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "photo.jpg")
	if err != nil {
		t.Fatal(err)
	}
	part.Write(testutil.JPEG(t))
	form.Close()
	post := httptest.NewRequestWithContext(ctx, "POST", "/api/v1/albums/b/media", &body)
	post.Header.Set("Content-Type", form.FormDataContentType())
	put := httptest.NewRequestWithContext(ctx, "PUT", "/api/v1/albums/b/media/chunks/11111111-2222-4333-8444-555555555555", nil)
	put.Header.Set("Content-Type", "image/jpeg")
	put.Header.Set("Upload-Length", "1234")
	put.Header.Set("Upload-Offset", "0")
	for _, r := range []*http.Request{post, put} {
		w := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(w, r)
		if w.Code != 507 || len(s.chunks.uploads) > 0 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
