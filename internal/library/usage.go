package library

import (
	"context"
	"errors"

	"github.com/aws/aws-sdk-go-v2/aws"
	av "github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	d "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// An original stays accounted for until the worker completes its purge.
// This includes trash, archived originals and pending deletion retries.
func (u *spaceUsage) add(m mediaItem) {
	if !m.Accounted {
		return
	}
	u.Size += m.Size
	u.PreviewBytes += m.PreviewBytes
	if m.Kind == "video" {
		u.Videos++
	} else {
		u.Photos++
	}
}

// Existing spaces only stored byte totals. Count their originals once,
// before filtering or paging the album list. Never overwrite newer totals.
func (a *app) initializeCounts(ctx context.Context, ui *screen) error {
	var counts spaceUsage
	for _, al := range ui.Albums {
		if al.State == stateDeleted {
			continue
		}
		pages := dynamodb.NewQueryPaginator(a.db, &dynamodb.QueryInput{
			TableName: &a.table, ConsistentRead: aws.Bool(true),
			KeyConditionExpression:    aws.String("PK = :p AND begins_with(SK,:s)"),
			ExpressionAttributeValues: attrs{":p": str(al.SK), ":s": str("M-")},
			ProjectionExpression:      aws.String("Kind, Accounted"),
		})
		for pages.HasMorePages() {
			out, err := pages.NextPage(ctx)
			if err != nil {
				return err
			}
			var rows []mediaItem
			if err := av.UnmarshalListOfMaps(out.Items, &rows); err != nil {
				return err
			}
			for _, m := range rows {
				counts.add(m)
			}
		}
	}
	u := &ui.Usage
	_, err := a.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: &a.table, Key: key(ui.Space.SK, "usage"),
		UpdateExpression:          aws.String("SET #photos = :photos, #videos = :videos, CountsReady = :yes ADD Rev :one"),
		ConditionExpression:       aws.String("attribute_not_exists(Rev) OR Rev = :rev"),
		ExpressionAttributeNames:  map[string]string{"#photos": "Photos", "#videos": "Videos"},
		ExpressionAttributeValues: attrs{":photos": number(counts.Photos), ":videos": number(counts.Videos), ":yes": &d.AttributeValueMemberBOOL{Value: true}, ":one": number(1), ":rev": number(u.Rev)},
	})
	var conflict *d.ConditionalCheckFailedException
	if errors.As(err, &conflict) {
		latest, err := get[spaceUsage](ctx, a, ui.Space.SK, "usage")
		if err != nil {
			return err
		}
		if !latest.CountsReady {
			return staleSelection
		}
		*u = latest
		return nil
	}
	if err != nil {
		return err
	}
	u.Photos, u.Videos, u.CountsReady = counts.Photos, counts.Videos, true
	return nil
}
