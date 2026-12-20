package library

import (
	"bytes"
	"errors"
	"os/exec"
	"testing"

	"github.com/aws/aws-lambda-go/events"
	"github.com/rim-buei/kinframe/internal/storage"
)

func testVideoMigration(t *testing.T, a *app) {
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
		check(a.queueVideoDates(ctx))
	}
	progress, err := get[migrationProgress](ctx, a, "migration", videoDates)
	check(err)
	if !progress.Done {
		t.Fatal("migration scan did not finish")
	}
	for _, v := range items {
		sk := v.PK + "_" + v.SK
		_, err = get[videoDateJob](ctx, a, videoDates, sk)
		check(err)
		event := events.SQSEvent{Records: []events.SQSMessage{{Body: videoDates + "/" + sk}}}
		check(a.handleWork(ctx, event))
		check(a.handleWork(ctx, event))
		if _, err = get[videoDateJob](ctx, a, videoDates, sk); !errors.Is(err, missing) {
			t.Fatal("job retained", err)
		}
		got, err := get[mediaItem](ctx, a, v.PK, v.SK)
		check(err)
		if v.SK == "M-camera" && got.Captured != "2024-04-01T15:00:00Z" || v.SK == "M-legacy" && got.VideoDateChecked {
			t.Fatal(got)
		}
	}
}
