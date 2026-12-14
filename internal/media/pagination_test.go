package media

import (
	"fmt"
	"math"
	"testing"
)

func TestMediaPage(t *testing.T) {
	ctx := t.Context()
	st, space, user := setupMedia(t)
	al, err := st.CreateAlbum(ctx, space, "Gallery", "", user)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := st.MediaPage(ctx, al.ID, "newest", 1, 48); err != nil || p.Total != 0 || p.Pages != 0 || len(p.Items) != 0 {
		t.Fatal(p, err)
	}
	_, err = st.db.Exec(`WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n<10001)
 INSERT INTO media(id,album_id,space_id,kind,sha256_hex,object_key,byte_size,content_type,uploaded_by_account_id,created_at)
 SELECT n,?,?,'photo',lower(hex(zeroblob(32))),'photo-'||n,10,'image/jpeg',?,'2020-01-01 00:00:00' FROM seq`, al.ID, space, user)
	if err != nil {
		t.Fatal(err)
	}
	if err = st.SoftDeleteMedia(ctx, al.ID, "10001"); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"oldest", "newest", "uploaded"} {
		for _, n := range []int{1, 2, 209, 210, math.MaxInt} {
			page, err := st.MediaPage(ctx, al.ID, mode, n, 48)
			if err != nil || page.Total != 10000 || page.Pages != 209 {
				t.Fatal(n, page.Total, page.Pages, err)
			}
			if n > 209 {
				if len(page.Items) != 0 {
					t.Fatal("unexpected items")
				}
				continue
			}
			if len(page.Items) != min(48, 10000-(n-1)*48) {
				t.Fatal(n, len(page.Items))
			}
			for i, m := range page.Items {
				pos := (n-1)*48 + i
				want := 10000 - pos
				if mode == "oldest" {
					want = pos + 1
				}
				if m.ID != fmt.Sprint(want) {
					t.Fatalf("%s page %d: got %s want %d", mode, n, m.ID, want)
				}
			}
		}
	}
	if err := st.CheckSelection(ctx, al.ID, []string{"1", "10000"}); err != nil {
		t.Fatal(err)
	}
}
