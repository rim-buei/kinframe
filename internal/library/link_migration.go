package library

import (
	"context"
	"errors"

	"github.com/aws/aws-sdk-go-v2/aws"
	av "github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
)

type linkMigration struct {
	metadata
	LastPK, LastSK string
	Done           bool
}

// Drain obsolete L- records once, including unexpired selections. The web
// handler reads only H- records, so access stops before this sweep finishes.
func (a *app) collectLegacyLinks(ctx context.Context) error {
	const name = "retire-long-links"
	progress, err := get[linkMigration](ctx, a, "migration", name)
	if errors.Is(err, missing) {
		progress = linkMigration{metadata: metadata{PK: "migration", SK: name}}
	} else if err != nil {
		return err
	}
	if progress.Done {
		return nil
	}
	in := &dynamodb.ScanInput{
		TableName: &a.table, ConsistentRead: aws.Bool(true), Limit: aws.Int32(99),
		FilterExpression:          aws.String("begins_with(PK,:album) AND begins_with(SK,:link)"),
		ExpressionAttributeValues: attrs{":album": str("A-"), ":link": str("L-")},
		ProjectionExpression:      aws.String("PK, SK, Rev"),
	}
	if progress.LastPK != "" {
		in.ExclusiveStartKey = key(progress.LastPK, progress.LastSK)
	}
	out, err := a.db.Scan(ctx, in)
	if err != nil {
		return err
	}
	var links []metadata
	if err := av.UnmarshalListOfMaps(out.Items, &links); err != nil {
		return err
	}
	var last metadata
	if err := av.UnmarshalMap(out.LastEvaluatedKey, &last); err != nil {
		return err
	}
	progress.LastPK, progress.LastSK = last.PK, last.SK
	progress.Done = len(out.LastEvaluatedKey) == 0
	writes := []item{progress}
	for _, link := range links {
		link.remove = true
		writes = append(writes, link)
	}
	return a.save(ctx, writes...)
}
