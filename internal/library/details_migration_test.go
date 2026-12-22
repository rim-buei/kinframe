package library

import (
	"bytes"
	"errors"
	"os/exec"
	"testing"

	"github.com/aws/aws-lambda-go/events"
	"github.com/rim-buei/kinframe/internal/storage"
	"github.com/rim-buei/kinframe/internal/testutil"
)

func testDetailMigration(t *testing.T, a *app) {
	t.Helper()
	ctx := t.Context()
	check := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	const sp = "S-migration"
	al := album{task: task{metadata: metadata{PK: sp, SK: "A-migration"}, State: stateGlacier, Space: sp}}
	m := mediaItem{task: task{metadata: metadata{PK: al.SK, SK: "M-legacy"}, State: stateReady, Space: sp}, Kind: "video"}
	// An archived album has no readable original in this fixture.
	check(a.save(ctx, al, m))
	items := []mediaItem{m}
	raw := testutil.JPEG(t)
	al.SK, al.State = "A-photo", stateHot
	photo := m
	photo.PK, photo.SK, photo.Kind, photo.Size = al.SK, "M-photo", "photo", int64(len(raw))
	photo.CapturedOverride = "2024-02-01 10:30:00"
	check(a.objects.Put(ctx, storage.OriginalKey(sp, photo.SK), bytes.NewReader(raw), "image/jpeg"))
	check(a.save(ctx, al, photo))
	items = append(items, photo)
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		raw, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=red:size=64x64:duration=1", "-c:v", "mpeg4", "-metadata", "creation_time=2024-04-01T15:00:00Z", "-movflags", "frag_keyframe+empty_moov", "-f", "mp4", "pipe:1").Output()
		check(err)
		al.SK = "A-active"
		al.State = stateHot
		m.PK, m.SK, m.Size = al.SK, "M-camera", int64(len(raw))
		check(a.objects.Put(ctx, storage.OriginalKey(sp, m.SK), bytes.NewReader(raw), "video/mp4"))
		check(a.save(ctx, al, m))
		items = append(items, m)
	}
	for range 6 {
		check(a.queueDetails(ctx))
	}
	progress, err := get[migrationProgress](ctx, a, "migration", detailMigration)
	check(err)
	if !progress.Done {
		t.Fatal("migration scan did not finish")
	}
	// Simulate a job exhausted before the IAM fix, then a second failure.
	key := photo.PK + "_" + photo.SK
	job, err := get[detailJob](ctx, a, detailMigration, key)
	check(err)
	job.RevisionCheckEnabled = false
	job.finish(stateFailed)
	check(a.save(ctx, job))
	check(a.queueDetails(ctx))
	job, err = get[detailJob](ctx, a, detailMigration, key)
	check(err)
	if !job.RevisionCheckEnabled || job.State != "probe" || job.Work != workPending {
		t.Fatal(job)
	}
	job.finish(stateFailed)
	check(a.save(ctx, job))
	check(a.queueDetails(ctx))
	job, err = get[detailJob](ctx, a, detailMigration, key)
	check(err)
	if job.State != stateFailed {
		t.Fatal("unexpected second retry")
	}
	job.State = "probe"
	job.schedule(0)
	check(a.save(ctx, job))
	for _, v := range items {
		sk := v.PK + "_" + v.SK
		_, err = get[detailJob](ctx, a, detailMigration, sk)
		check(err)
		event := events.SQSEvent{Records: []events.SQSMessage{{Body: detailMigration + "/" + sk}}}
		check(a.handleWork(ctx, event))
		check(a.handleWork(ctx, event))
		if _, err = get[detailJob](ctx, a, detailMigration, sk); !errors.Is(err, missing) {
			t.Fatal("job retained", err)
		}
		got, err := get[mediaItem](ctx, a, v.PK, v.SK)
		check(err)
		if v.SK == "M-photo" && (got.Details == nil || got.Details.Height != 48 || got.CapturedOverride != photo.CapturedOverride) {
			t.Fatal(got)
		}
		if v.SK == "M-camera" && (got.Details == nil || got.Details.Width != 64 || got.Captured != "") || v.SK == "M-legacy" && got.Details != nil {
			t.Fatal(got)
		}
	}
}
