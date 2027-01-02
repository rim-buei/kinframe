package library

import (
	"context"
	"errors"

	"github.com/aws/aws-sdk-go-v2/aws"
	av "github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
)

// The size index covers existing originals without rereading S3. It is
// eventually consistent, so publish a short-lived, strongly consistent
// pointer in the same transaction as each successful import. The pointer's
// revision also serializes simultaneous imports of identical bytes.
type importClaim struct {
	metadata
	AlbumID, MediaID string
}

func (a *app) duplicate(ctx context.Context, m *mediaItem) (bool, error) {
	pk, sk := m.Space, "import-"+m.SHA256
	prev, err := loadItem[importClaim](ctx, a, pk, sk) // include expired rows pending TTL deletion
	if err != nil && !errors.Is(err, missing) {
		return false, err
	}
	m.claim = importClaim{metadata: metadata{PK: pk, SK: sk, Rev: prev.Rev, Expires: now() + 86400}, AlbumID: m.PK, MediaID: m.SK}
	if prev.MediaID != "" {
		if found, err := a.matchesOriginal(ctx, m, prev.AlbumID, prev.MediaID); err != nil || found {
			return found, err
		}
	}
	pages := dynamodb.NewQueryPaginator(a.db, &dynamodb.QueryInput{
		TableName: &a.table, IndexName: aws.String("OriginalSize"),
		KeyConditionExpression:    aws.String("#size = :size"),
		FilterExpression:          aws.String("#space = :space AND SHA256 = :hash"),
		ExpressionAttributeNames:  map[string]string{"#size": "Size", "#space": "Space"},
		ExpressionAttributeValues: attrs{":size": number(m.Size), ":space": str(m.Space), ":hash": str(m.SHA256)},
	})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return false, err
		}
		var rows []metadata
		if err = av.UnmarshalListOfMaps(page.Items, &rows); err != nil {
			return false, err
		}
		for _, ref := range rows {
			if ref.SK == m.SK || (ref.SK == prev.MediaID && ref.PK == prev.AlbumID) {
				continue
			}
			if found, err := a.matchesOriginal(ctx, m, ref.PK, ref.SK); err != nil || found {
				return found, err
			}
		}
	}
	return false, nil
}

func (a *app) matchesOriginal(ctx context.Context, m *mediaItem, pk, sk string) (bool, error) {
	other, err := get[mediaItem](ctx, a, pk, sk)
	if errors.Is(err, missing) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if other.Space != m.Space || other.State != stateReady || other.SHA256 != m.SHA256 {
		return false, nil
	}
	al, err := get[album](ctx, a, m.Space, pk)
	if errors.Is(err, missing) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return !al.hidden(), nil
}

func (m *mediaItem) skipDuplicate() {
	m.SHA256 = ""
	m.Details = nil
	m.Accounted = false
	m.PreviewBytes = 0
	m.Duplicate = true
	m.FailedImport = true
	m.finish(statePurging)
	m.schedule(0)
}

// A concurrent winner can appear while we are creating previews. Only
// discard our objects after recording the cleanup job against our lease.
func (a *app) publishImport(ctx context.Context, m *mediaItem, delta spaceUsage) error {
	commit := func() error {
		return a.commit(ctx, m.Space, delta, append([]item{*m, m.claim}, m.copyChecks...)...)
	}
	return retryUsageCommit(ctx, m.SK, func() error {
		if m.Duplicate {
			return a.save(ctx, *m)
		}
		err := commit()
		if !writeConflict(err) || transactionConflict(err, false) {
			return err
		}
		old := m.claim
		found, readErr := a.duplicate(ctx, m)
		if readErr != nil {
			return readErr
		}
		if old.Rev == m.claim.Rev {
			return err
		}
		if found {
			m.skipDuplicate()
			return a.save(ctx, *m)
		}
		return commit()
	})
}
