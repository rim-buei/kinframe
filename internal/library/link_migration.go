package library

import (
	"context"
	"errors"

	"github.com/aws/aws-sdk-go-v2/aws"
	av "github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
)

// Fixed deadline for pre-TTL selections: 2027-01-02 08:42:19 UTC.
// Redeploying the service must never extend an old link.
const legacySelectionDeadline int64 = 1798879339

type migrationProgress struct {
	metadata
	LastPK, LastSK string
	Done           bool
}

// After the deadline, drain one bounded page per sweep. Delete and advance
// atomically so a failed invocation can safely repeat the same page.
func (a *app) collectLegacyLinks(ctx context.Context, at int64) error {
	if at < legacySelectionDeadline {
		return nil
	}
	const name = "legacy-selections-20270102"
	progress, err := get[migrationProgress](ctx, a, "migration", name)
	if errors.Is(err, missing) {
		progress = migrationProgress{metadata: metadata{PK: "migration", SK: name}}
	} else if err != nil {
		return err
	}
	if progress.Done {
		return nil
	}
	in := &dynamodb.ScanInput{
		TableName: &a.table, ConsistentRead: aws.Bool(true), Limit: aws.Int32(99),
		FilterExpression:          aws.String("begins_with(PK,:album) AND begins_with(SK,:link) AND attribute_not_exists(#expires)"),
		ExpressionAttributeNames:  map[string]string{"#expires": "Expires"},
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
