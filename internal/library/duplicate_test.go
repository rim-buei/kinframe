package library

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/rim-buei/kinframe/internal/storage"
)

func testDuplicateUploads(t *testing.T, a *app, data []byte) {
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const sp = "S-duplicates"
	for _, pk := range []string{"A-one", "A-two"} {
		check(a.save(ctx, album{task: task{metadata: metadata{PK: sp, SK: pk}, Space: sp, State: stateHot}, Album: pk}))
	}
	stage := func(pk, sk string) mediaItem {
		m := mediaItem{task: task{metadata: metadata{PK: pk, SK: sk}, Space: sp, State: stateUploading}, Album: pk, Name: sk + ".jpg", Size: int64(len(data)), Kind: "photo", MIME: "image/jpeg"}
		m.schedule(0)
		check(a.save(ctx, m))
		check(a.objects.Put(ctx, "incoming/"+pk+"/"+sk, bytes.NewReader(data), m.MIME))
		return m
	}
	read := func(m mediaItem) mediaItem {
		got, err := get[mediaItem](ctx, a, m.PK, m.SK)
		check(err)
		return got
	}
	run := func(m mediaItem) {
		check(runTask(ctx, a, m.PK, m.SK, true, a.mediaStep))
	}
	verifySkipped := func(m mediaItem) {
		t.Helper()
		if got := read(m); !got.Duplicate || got.Accounted || got.State != statePurging {
			t.Fatalf("expected cleanup, got %+v", got)
		}
		check(runTask(ctx, a, m.PK, m.SK, false, a.mediaStep))
		if got := read(m); got.State != stateDuplicate || got.Expires <= now() || got.Work != "" {
			t.Fatalf("unexpected result %+v", got)
		}
		for _, key := range []string{"incoming/" + m.PK + "/" + m.SK, storage.OriginalKey(sp, m.SK), storage.ThumbKey(sp, m.SK), storage.PreviewKey(sp, m.SK)} {
			body, err := a.objects.Get(ctx, key)
			if body != nil {
				body.Close()
			}
			var missingKey *types.NoSuchKey
			if !errors.As(err, &missingKey) {
				t.Fatalf("expected deleted %s, got %v", key, err)
			}
		}
	}
	// Both workers pass the lookup before either can publish.
	first, second := stage("A-one", "M-first"), stage("A-two", "M-second")
	check(runTask(ctx, a, second.PK, second.SK, true, func(ctx context.Context, m *mediaItem) error {
		if err := a.ingest(ctx, m); err != nil {
			return err
		}
		run(first)
		return nil
	}))
	verifySkipped(second)
	repeated := stage("A-one", "M-repeated")
	run(repeated)
	verifySkipped(repeated)
	first = read(first)
	if first.State != stateReady || first.SHA256 != digest(string(data)) {
		t.Fatal("missing winner")
	}
	// Simulate an existing upload from before claims were introduced.
	claim, err := get[importClaim](ctx, a, sp, "import-"+first.SHA256)
	check(err)
	claim.remove = true
	check(a.save(ctx, claim))
	third := stage("A-two", "M-third")
	run(third)
	verifySkipped(third)
	usage, err := get[spaceUsage](ctx, a, sp, "usage")
	check(err)
	if usage.Photos != 1 || usage.Total() != first.Size+first.PreviewBytes {
		t.Fatal(usage)
	}
	probe := func(space, hash string, want bool) {
		t.Helper()
		got, err := a.duplicate(ctx, &mediaItem{task: task{Space: space}, SHA256: hash, Size: first.Size})
		check(err)
		if got != want {
			t.Fatalf("space %s duplicate=%v want %v", space, got, want)
		}
	}
	probe("S-other", first.SHA256, false)
	probe(sp, digest("different"), false)
	al, err := get[album](ctx, a, sp, first.PK)
	check(err)
	al.State = stateAlbumTrash
	check(a.save(ctx, al))
	probe(sp, first.SHA256, false)
	al.Rev++
	al.State = stateGlacier
	check(a.save(ctx, al))
	probe(sp, first.SHA256, true)
	first.State = stateTrash
	check(a.save(ctx, first))
	run(stage("A-two", "M-reupload"))
	usage, err = get[spaceUsage](ctx, a, sp, "usage")
	check(err)
	if usage.Photos != 2 {
		t.Fatal("trash blocked reupload", usage)
	}
}
