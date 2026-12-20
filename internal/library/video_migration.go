package library

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	av "github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/storage"
)

const videoDates = "video-dates-v1"

type videoDateJob struct {
	task
	Album, Media string
}

// Checkpoint each scan page atomically with its jobs. DueWork handles
// interrupted jobs and missed notifications. Failed jobs stay visible.
func (a *app) queueVideoDates(ctx context.Context) error {

	p, err := get[migrationProgress](ctx, a, "migration", videoDates)
	if errors.Is(err, missing) {
		p = migrationProgress{metadata: metadata{PK: "migration", SK: videoDates}}
	} else if err != nil {
		return err
	}
	if p.Done {
		return nil
	}
	in := &dynamodb.ScanInput{TableName: &a.table, ConsistentRead: aws.Bool(true),
		FilterExpression:          aws.String("begins_with(PK,:album) AND begins_with(SK,:media) AND #kind = :video AND #state = :ready AND attribute_not_exists(VideoDateChecked)"),
		ExpressionAttributeNames:  map[string]string{"#state": "State", "#kind": "Kind"},
		ExpressionAttributeValues: attrs{":album": str("A-"), ":media": str("M-"), ":video": str("video"), ":ready": str(stateReady)},
		ProjectionExpression:      aws.String("PK, SK")}
	if p.LastPK != "" {
		in.ExclusiveStartKey = key(p.LastPK, p.LastSK)
	}
	out, err := a.db.Scan(ctx, in)
	if err != nil {
		return err
	}
	var rows []metadata
	if err = av.UnmarshalListOfMaps(out.Items, &rows); err != nil {
		return err
	}
	var last metadata
	if err = av.UnmarshalMap(out.LastEvaluatedKey, &last); err != nil {
		return err
	}
	p.LastPK, p.LastSK, p.Done = last.PK, last.SK, len(out.LastEvaluatedKey) == 0
	// Reserve one transaction item for the checkpoint. If the filtered
	// page is larger, resume after the last job actually persisted.
	if len(rows) > 99 {
		rows = rows[:99]
		p.LastPK, p.LastSK, p.Done = rows[98].PK, rows[98].SK, false
	}
	writes := []item{p}
	for _, r := range rows {
		job := videoDateJob{task: task{metadata: metadata{PK: videoDates, SK: r.PK + "_" + r.SK}, State: "probe"}, Album: r.PK, Media: r.SK}
		job.schedule(0)
		writes = append(writes, job)
	}
	if err = a.save(ctx, writes...); err != nil {
		return err
	}
	for _, job := range writes[1:] {
		a.notify(ctx, job)
	}
	return nil
}

func (a *app) videoDateStep(ctx context.Context, job *videoDateJob) error {
	if err := a.backfillVideoDate(ctx, job.Album, job.Media); err != nil {
		return err
	}
	job.finish("done")
	job.remove = true
	return nil
}

func (a *app) backfillVideoDate(ctx context.Context, al, sk string) error {
	m, err := get[mediaItem](ctx, a, al, sk)
	if errors.Is(err, missing) {
		return nil
	}
	if err != nil {
		return err
	}
	if m.Kind != "video" || m.State != stateReady || m.VideoDateChecked || m.Captured != "" {
		return nil
	}
	parent, err := get[album](ctx, a, m.Space, al)
	if errors.Is(err, missing) {
		return nil
	}
	if err != nil {
		return err
	}
	if parent.State != stateHot {
		return nil
	}
	src, err := a.objects.Get(ctx, storage.OriginalKey(m.Space, sk))
	if errors.Is(err, storage.ErrObjectArchived) {
		return nil
	}
	if err != nil {
		return err
	}
	defer src.Close()
	f, err := os.CreateTemp("", "video-date-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	n, err := io.Copy(f, io.LimitReader(src, 100<<20+1))
	if err != nil {
		return err
	}
	if n != m.Size || n > 100<<20 {
		return invalid
	}
	m.Captured, err = media.VideoTimestamp(ctx, f)
	if err != nil {
		return err
	}
	m.VideoDateChecked = true
	return a.save(ctx, m)
}
