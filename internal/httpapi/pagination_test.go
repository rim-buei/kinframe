package httpapi

import (
	"encoding/json"
	"testing"
)

func pagedAlbum(t *testing.T) *Server {
	t.Helper()
	s := albumServer(t)
	_, err := s.db.Exec(`WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n<50)
 INSERT INTO media(id,album_id,space_id,kind,sha256_hex,object_key,byte_size,content_type,uploaded_by_account_id,created_at)
 SELECT n,'b','s','photo',lower(hex(zeroblob(32))),'photo-'||n,1,'image/jpeg','u','2021-01-01 00:00:00' FROM seq`)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestMediaPagesAPI(t *testing.T) {
	s := pagedAlbum(t)
	for _, tc := range []struct {
		query                              string
		status, count, number, size, pages int
		first                              string
	}{
		{"", 200, 48, 1, 48, 2, "50"},
		{"?page=2&sort=oldest", 200, 2, 2, 48, 2, "49"},
		{"?page=5&per_page=10", 200, 10, 5, 10, 5, "10"},
		{"?page=6&per_page=10", 200, 0, 6, 10, 5, ""},
		{"?page=-1", 400, 0, 0, 0, 0, ""},
		{"?page=abc", 400, 0, 0, 0, 0, ""},
		{"?per_page=101", 400, 0, 0, 0, 0, ""},
	} {
		w := albumRequest(s, "GET", "/api/v1/albums/b/media"+tc.query, "u")
		if w.Code != tc.status {
			t.Fatal(tc.query, w.Code)
		}
		if tc.status != 200 {
			continue
		}
		var got struct {
			Page, Total int
			Size        int `json:"per_page"`
			Pages       int `json:"total_pages"`
			Media       []struct{ ID string }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Total != 50 || got.Page != tc.number || got.Size != tc.size || got.Pages != tc.pages || got.Media == nil || len(got.Media) != tc.count || tc.count > 0 && got.Media[0].ID != tc.first {
			t.Fatal(tc.query, got)
		}
	}
}
