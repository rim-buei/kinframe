package httpapi

import (
	"strings"
	"testing"

	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/space"
)

func TestAlbumControls(t *testing.T) {
	for _, tc := range []struct {
		role                   space.Role
		state                  media.ArchiveState
		edit, archive, restore bool
	}{
		{space.RoleViewer, media.ArchiveArchiving, false, false, false},
		{space.RoleOwner, media.ArchiveRestoring, true, false, false},
		{space.RoleViewer, media.ArchiveHot, false, false, false},
		{space.RoleEditor, media.ArchiveHot, true, false, false},
		{space.RoleAdmin, media.ArchiveHot, true, true, false},
		{space.RoleOwner, media.ArchiveGlacier, true, false, true},
	} {
		var out strings.Builder
		err := parsePages("").ExecuteTemplate(&out, "album.html", map[string]any{
			"UploadLimit": int64(100 << 20),
			"Album":       media.Album{ID: "a", ArchiveState: tc.state, ArchiveJobID: "j"},
			"Media":       []media.MediaItem{{ID: "p", Kind: media.KindPhoto}, {ID: "v", Kind: media.KindVideo}},
			"CanEdit":     tc.role.CanEditContent(), "CanArchive": tc.role.CanArchive(),
		})
		if err != nil {
			t.Fatal(err)
		}
		for fragment, want := range map[string]bool{
			"/api/v1/media/p/file?kind=preview":  true,
			"/api/v1/media/p/file?kind=original": tc.state == media.ArchiveHot,
			"data-download":                      tc.state == media.ArchiveHot,
			"/api/v1/media/v/file?kind=original": tc.state == media.ArchiveHot,
			"/a/media/p/delete":                  tc.edit && tc.state == media.ArchiveHot,
			"/a/delete":                          tc.edit && tc.state == media.ArchiveHot,
			"/a/upload":                          tc.edit && tc.state == media.ArchiveHot,
			"multiple required":                  tc.edit && tc.state == media.ArchiveHot,
			"100 MiB each":                       tc.edit && tc.state == media.ArchiveHot,
			"/a/archive":                         tc.archive,
			"/api/v1/jobs/j":                     tc.state == media.ArchiveArchiving || tc.state == media.ArchiveRestoring,
			"/a/restore":                         tc.restore,
		} {
			if strings.Contains(out.String(), fragment) != want {
				t.Errorf("%s %s: want %q present = %t", tc.role, tc.state, fragment, want)
			}
		}
	}
}

func TestAlbumCovers(t *testing.T) {
	var out strings.Builder
	err := parsePages("").ExecuteTemplate(&out, "space.html", map[string]any{
		"Space": space.Space{Name: "Family"},
		"Albums": []media.AlbumCard{
			{Title: "Summer", CoverID: "p", Count: 1, ArchiveState: media.ArchiveGlacier},
			{Title: "Winter", Count: 2, ArchiveState: media.ArchiveHot},
			{Title: "Spring", ArchiveState: media.ArchiveHot},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{"1 item ·", "2 items ·", "Videos only", "Empty album", "/api/v1/media/p/file?kind=thumb", "archived"} {
		if !strings.Contains(out.String(), fragment) {
			t.Errorf("missing %q", fragment)
		}
	}
}

func TestAlbumCaptureDate(t *testing.T) {
	s := albumServer(t)
	if _, err := s.db.Exec("UPDATE media SET capture_offset_known=1,capture_sort_at='2021-01-01 15:15:00',captured_at='2021-01-02T00:15:00+09:00' WHERE id='p'"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, want string }{
		{"/albums/a?sort=oldest", `?sort=oldest#photos" aria-current="page"`},
		{"/albums/a", "Jan 2, 2021"},
		{"/api/v1/albums/a/media", `"captured_at":"2021-01-02T00:15:00+09:00"`},
	} {
		w := albumRequest(s, "GET", tc.path, "u")
		if w.Code != 200 || !strings.Contains(w.Body.String(), tc.want) {
			t.Errorf("%s: missing %q (status %d)", tc.path, tc.want, w.Code)
		}
	}
}

func TestGalleryNavigationByRole(t *testing.T) {
	s := albumServer(t)
	for _, role := range []string{"owner", "viewer"} {
		if _, err := s.db.Exec("UPDATE memberships SET role=?", role); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"/", "/spaces/s", "/albums/a"} {
			w := albumRequest(s, "GET", path, "u")
			page := w.Body.String()
			if w.Code != 200 || !strings.Contains(page, `action="/auth/logout" method="post"`) {
				t.Fatal(role, path, w.Code)
			}
			if path == "/spaces/s" {
				for _, id := range []string{"albums", "members"} {
					if !strings.Contains(page, `href="#`+id+`"`) || !strings.Contains(page, `id="`+id+`"`) {
						t.Fatal("missing section", id)
					}
				}
			}
			if path == "/albums/a" {
				if !strings.Contains(page, `class="select-mode"`) {
					t.Fatal("selection unavailable", role)
				}
				for _, control := range []string{"Add media", "Edit album", "Album storage", "Set cover"} {
					if strings.Contains(page, control) != (role == "owner") {
						t.Fatal(role, control)
					}
				}
			}
		}
	}
}
