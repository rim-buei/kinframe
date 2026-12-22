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

const detailMigration = "media-details-v1"

type detailJob struct {
	task
	Album, Media         string
	RevisionCheckEnabled bool
}

// Checkpoint each scan page atomically with its jobs. DueWork handles
// interrupted jobs and missed notifications. Failed jobs stay visible.
func (a *app) queueDetails(ctx context.Context) error {
	p, err := get[migrationProgress](ctx, a, "migration", detailMigration)
	if errors.Is(err, missing) {
		p = migrationProgress{metadata: metadata{PK: "migration", SK: detailMigration}}
	} else if err != nil {
		return err
	}
	if p.Done {
		return a.recoverDetailJobs(ctx, p)
	}
	in := &dynamodb.ScanInput{TableName: &a.table, ConsistentRead: aws.Bool(true),
		FilterExpression:          aws.String("begins_with(PK,:album) AND begins_with(SK,:media) AND #state = :ready AND attribute_not_exists(Details)"),
		ExpressionAttributeNames:  map[string]string{"#state": "State"},
		ExpressionAttributeValues: attrs{":album": str("A-"), ":media": str("M-"), ":ready": str(stateReady)},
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
		job := detailJob{task: task{metadata: metadata{PK: detailMigration, SK: r.PK + "_" + r.SK}, State: "probe"}, Album: r.PK, Media: r.SK, RevisionCheckEnabled: true}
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

// Only jobs created before the worker had ConditionCheckItem need recovery.
// Revisit pending jobs on later sweeps in case an old lease fails after deploy.
func (a *app) recoverDetailJobs(ctx context.Context, p migrationProgress) error {
	jobs, next, err := list[detailJob](ctx, a, detailMigration, "A-", p.LastSK)
	if err != nil {
		return err
	}
	var writes []item
	for _, job := range jobs {
		if job.RevisionCheckEnabled || job.State != stateFailed {
			continue
		}
		job.RevisionCheckEnabled = true
		job.State = "probe"
		job.Attempts = 0
		job.schedule(0)
		writes = append(writes, job)
	}
	if next != p.LastSK {
		p.LastSK = next
		writes = append(writes, p)
	}
	if len(writes) == 0 {
		return nil
	}
	if err := a.save(ctx, writes...); err != nil {
		return err
	}
	for _, row := range writes {
		if job, ok := row.(detailJob); ok {
			a.notify(ctx, job)
		}
	}
	return nil
}

func (a *app) detailStep(ctx context.Context, job *detailJob) error {
	if err := a.backfillDetails(ctx, job.Album, job.Media); err != nil {
		return err
	}
	job.finish("done")
	job.remove = true
	return nil
}

func (a *app) backfillDetails(ctx context.Context, al, sk string) error {
	m, err := get[mediaItem](ctx, a, al, sk)
	if errors.Is(err, missing) {
		return nil
	}
	if err != nil {
		return err
	}
	if m.State != stateReady || m.Details != nil {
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
	if !a.validUploadSize(m.Size) {
		return invalid
	}
	src, err := a.objects.Get(ctx, storage.OriginalKey(m.Space, sk))
	if errors.Is(err, storage.ErrObjectArchived) {
		return nil
	}
	if err != nil {
		return err
	}
	defer src.Close()
	f, err := os.CreateTemp("", "details-*")
	if err != nil {
		return err
	}
	if err = os.Remove(f.Name()); err != nil {
		f.Close()
		return err
	}
	defer f.Close()
	n, err := io.Copy(f, io.LimitReader(src, m.Size+1))
	if err != nil {
		return err
	}
	if n != m.Size {
		return invalid
	}
	info, err := media.ReadDetails(ctx, f, n, media.Kind(m.Kind))
	if err != nil {
		return err
	}
	m.Details = &info
	return a.save(ctx, checkRevision(parent), m)
}
