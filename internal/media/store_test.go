package media

import (
	"bytes"
	"context"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/rim-buei/kinframe/internal/storage"
	"github.com/rim-buei/kinframe/internal/testutil"
)

func setupMedia(t *testing.T) (*Store, string, string) {
	t.Helper()

	dir := t.TempDir()
	database := testutil.Family(t, dir)
	fs, err := storage.NewFSStore(filepath.Join(dir, "obj"))
	if err != nil {
		t.Fatal(err)
	}
	return NewStore(database, fs, 1024*1024), "sp1", "a1"
}

func TestAlbumUploadDelete(t *testing.T) {
	ctx := context.Background()
	st, spaceID, accountID := setupMedia(t)

	al, err := st.CreateAlbum(ctx, spaceID, "Trip", "desc", accountID)
	if err != nil {
		t.Fatal(err)
	}
	raw := testutil.JPEG(t)
	item, err := st.UploadMedia(ctx, UploadOptions{
		AlbumID:             al.ID,
		UploadedByAccountID: accountID,
		Filename:            "shot.jpg",
		ContentType:         "image/jpeg",
		Size:                int64(len(raw)),
		Body:                bytes.NewReader(raw),
	})
	if err != nil {
		t.Fatal(err)
	}
	if item.Kind != KindPhoto || item.ThumbKey == "" || item.PreviewKey == "" {
		t.Fatalf("item: %+v", item)
	}
	if item.Width == nil || *item.Width != 64 {
		t.Fatalf("width: %v", item.Width)
	}

	list, err := st.ListMedia(ctx, al.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %d", err, len(list))
	}

	rc, ct, err := st.OpenObject(ctx, item, "thumb")
	if err != nil {
		t.Fatal(err)
	}
	_ = rc.Close()
	if ct != "image/jpeg" {
		t.Fatalf("ct %s", ct)
	}

	checkCard := func(count int, cover string) {
		t.Helper()
		cards, err := st.ListAlbumCards(ctx, spaceID)
		if err != nil || len(cards) != 1 || cards[0].ID != al.ID || cards[0].Count != count || cards[0].CoverID != cover || cards[0].CreatedAt.IsZero() {
			t.Fatalf("cards: %+v, err: %v", cards, err)
		}
	}
	if list[0].CreatedAt.IsZero() {
		t.Fatal("missing upload date")
	}
	checkCard(1, item.ID)
	newer, err := st.UploadMedia(ctx, UploadOptions{
		AlbumID: al.ID, UploadedByAccountID: accountID, Filename: "newer.jpg", ContentType: "image/jpeg",
		Size: int64(len(raw)), Body: bytes.NewReader(raw),
	})
	if err != nil {
		t.Fatal(err)
	}
	checkCard(2, newer.ID)
	if err := st.SoftDeleteMedia(ctx, al.ID, newer.ID); err != nil {
		t.Fatal(err)
	}
	checkCard(1, item.ID)
	if err := st.SoftDeleteMedia(ctx, al.ID, item.ID); err != nil {
		t.Fatal(err)
	}
	checkCard(0, "")
	list, err = st.ListMedia(ctx, al.ID)
	if err != nil || len(list) != 0 {
		t.Fatalf("after delete: %v %d", err, len(list))
	}
}

func TestUploadRejectsOversize(t *testing.T) {
	ctx := context.Background()
	st, spaceID, accountID := setupMedia(t)
	st.maxUploadBytes = 100
	al, err := st.CreateAlbum(ctx, spaceID, "Tiny", "", accountID)
	if err != nil {
		t.Fatal(err)
	}
	raw := testutil.JPEG(t)
	_, err = st.UploadMedia(ctx, UploadOptions{
		AlbumID: al.ID, UploadedByAccountID: accountID, Filename: "x.jpg",
		ContentType: "image/jpeg", Size: int64(len(raw)), Body: bytes.NewReader(raw),
	})
	if err != ErrTooLarge {
		t.Fatalf("want ErrTooLarge, got %v", err)
	}
}

func TestBuildImageDerivatives(t *testing.T) {
	raw := testutil.JPEG(t)
	w, h, th, pr, err := BuildImageDerivatives(raw)
	if err != nil {
		t.Fatal(err)
	}
	if w != 64 || h != 48 || len(th.JPEG) == 0 || len(pr.JPEG) == 0 {
		t.Fatalf("%d %d thumb=%d preview=%d", w, h, len(th.JPEG), len(pr.JPEG))
	}
}

func TestUploadRollbackAndAlbumDeletion(t *testing.T) {
	ctx := t.Context()
	st, sp, owner := setupMedia(t)
	al, err := st.CreateAlbum(ctx, sp, "Trip", "", owner)
	if err != nil {
		t.Fatal(err)
	}
	upload := func(user string) (MediaItem, error) {
		return st.UploadMedia(ctx, UploadOptions{AlbumID: al.ID, UploadedByAccountID: user, Filename: "a.jpg", ContentType: "image/jpeg", Body: bytes.NewReader(testutil.JPEG(t))})
	}
	if _, err := upload("missing"); err == nil {
		t.Fatal("expected foreign key error")
	}
	root := st.objects.(*storage.FSStore).Root()
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			t.Errorf("orphan object %s", path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	item, err := upload(owner)
	if err != nil {
		t.Fatal(err)
	}
	if err = st.DeleteAlbum(ctx, al.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = st.GetAlbum(ctx, al.ID); err != ErrNotFound {
		t.Fatal(err)
	}
	if cards, err := st.ListAlbumCards(ctx, sp); err != nil || len(cards) > 0 {
		t.Fatal(cards, err)
	}
	if albums, err := st.ListAlbums(ctx, sp); err != nil || len(albums) > 0 {
		t.Fatal(albums, err)
	}
	if m, err := st.GetMedia(ctx, item.ID); err != nil || m.DeletedAt == nil {
		t.Fatal(m, err)
	}
}

func TestStableObjectLayout(t *testing.T) {
	st, sp, user := setupMedia(t)
	a, err := st.CreateAlbum(t.Context(), sp, "One", "", user)
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateAlbum(t.Context(), sp, "Two", "", user)
	if err != nil {
		t.Fatal(err)
	}
	item := uploadPhoto(t, st, a.ID, user, testutil.JPEG(t))
	base := "spaces/" + sp + "/media/" + item.ID + "/"
	if item.OriginalKey != base+"original" || item.ThumbKey != base+"thumbnail.jpg" || item.PreviewKey != base+"preview.jpg" {
		t.Fatal(item)
	}
	if _, err = st.db.Exec("UPDATE media SET album_id=? WHERE id=?", b.ID, item.ID); err != nil {
		t.Fatal(err)
	}
	if err = st.DeleteAlbum(t.Context(), a.ID); err != nil {
		t.Fatal(err)
	}
	if err = st.PurgeAlbum(t.Context(), sp, a.ID); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := st.db.QueryRow("SELECT count(*) FROM storage_objects WHERE media_id=?", item.ID).Scan(&count); err != nil || count != 3 {
		t.Fatal(count, err)
	}
}
