package library

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	av "github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	d "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/google/uuid"
)

type attrs = map[string]d.AttributeValue

func str(s string) d.AttributeValue   { return &d.AttributeValueMemberS{Value: s} }
func number(n int64) d.AttributeValue { return &d.AttributeValueMemberN{Value: fmt.Sprint(n)} }
func key(pk, sk string) attrs         { return attrs{"PK": str(pk), "SK": str(sk)} }
func now() int64                      { return time.Now().Unix() }
func id() string                      { return uuid.NewString() }

// guard validates the observed revision without rewriting a read-only dependency.
type guard struct{ metadata }

func checkRevision(row item) guard { return guard{row.meta()} }

func writeConflict(err error) bool {
	return transactionConflict(err, true)
}

// A failed condition requires fresh reads. Only pure transaction contention
// can be retried with the same revision and usage delta.
func transactionConflict(err error, includeConditions bool) bool {
	var cancelled *d.TransactionCanceledException
	if !errors.As(err, &cancelled) {
		return false
	}
	conflict := false
	for _, reason := range cancelled.CancellationReasons {
		switch aws.ToString(reason.Code) {
		case "ConditionalCheckFailed":
			if !includeConditions {
				return false
			}
			conflict = true
		case "TransactionConflict":
			conflict = true
		case "", "None":
		default:
			return false
		}
	}
	return conflict
}

var missing = errors.New("not found")
var denied = errors.New("permission denied")
var invalid = errors.New("invalid request")
var staleSelection = errors.New("media changed since selection")

func get[T item](ctx context.Context, a *app, pk, sk string) (T, error) {
	row, err := loadItem[T](ctx, a, pk, sk)
	if err == nil && row.meta().Expires != 0 && row.meta().Expires <= now() {
		var zero T
		return zero, missing
	}
	return row, err
}

// Only the worker may inspect expired rows to retire pending work.
func loadItem[T item](ctx context.Context, a *app, pk, sk string) (T, error) {
	var zero T
	out, err := a.db.GetItem(ctx, &dynamodb.GetItemInput{TableName: &a.table, Key: key(pk, sk), ConsistentRead: aws.Bool(true)})
	if err != nil {
		return zero, err
	}
	if len(out.Item) == 0 {
		return zero, missing
	}
	var r T
	if err = av.UnmarshalMap(out.Item, &r); err != nil {
		return r, err
	}
	return r, nil
}

// Each write checks the revision read by the caller. Related writes commit together.
func (a *app) save(ctx context.Context, rows ...item) error {
	return a.commit(ctx, "", spaceUsage{}, rows...)
}

// Maintain a per-space total in the same transaction as the final media state.
// Moving files within a space never changes the total.
func (a *app) commit(ctx context.Context, space string, delta spaceUsage, rows ...item) error {
	var writes []d.TransactWriteItem
	if space != "" {
		writes = append(writes, d.TransactWriteItem{Update: &d.Update{
			TableName: &a.table, Key: key(space, "usage"),
			UpdateExpression:          aws.String("ADD #size :o, #previews :p, #photos :photos, #videos :videos, Rev :one"),
			ExpressionAttributeNames:  map[string]string{"#size": "Size", "#previews": "PreviewBytes", "#photos": "Photos", "#videos": "Videos"},
			ExpressionAttributeValues: attrs{":o": number(delta.Size), ":p": number(delta.PreviewBytes), ":photos": number(delta.Photos), ":videos": number(delta.Videos), ":one": number(1)},
		}})
	}
	for _, row := range rows {
		r := row.meta()
		// Count a new upload only when its original and previews are ready.
		// Bump the album revision so a concurrent archive check cannot use
		// a media listing taken before this import completed.
		if m, ok := row.(mediaItem); ok && delta.Size > 0 && m.State == stateReady {
			update := &d.Update{
				TableName: &a.table, Key: key(m.Space, m.PK),
				ConditionExpression:       aws.String("attribute_exists(PK)"),
				UpdateExpression:          aws.String("SET LastMediaChangeAt = :at REMOVE CaptureDates ADD Rev :one"),
				ExpressionAttributeValues: attrs{":at": number(now()), ":one": number(1)},
			}
			// Copy destinations must still accept writes when the S3 copy finishes.
			if len(m.copyChecks) > 0 {
				update.ConditionExpression = aws.String("#state = :hot")
				update.ExpressionAttributeNames = map[string]string{"#state": "State"}
				update.ExpressionAttributeValues[":hot"] = str(stateHot)
			}
			writes = append(writes, d.TransactWriteItem{Update: update})
		}
		if _, ok := row.(guard); ok {
			writes = append(writes, d.TransactWriteItem{ConditionCheck: &d.ConditionCheck{
				TableName: &a.table, Key: key(r.PK, r.SK), ConditionExpression: aws.String("Rev = :old"),
				ExpressionAttributeValues: attrs{":old": number(r.Rev)},
			}})
			continue
		}
		if r.remove {
			writes = append(writes, d.TransactWriteItem{Delete: &d.Delete{TableName: &a.table, Key: key(r.PK, r.SK), ConditionExpression: aws.String("Rev = :old"), ExpressionAttributeValues: attrs{":old": number(r.Rev)}}})
			continue
		}
		old := r.Rev
		item, err := av.MarshalMap(row)
		if err != nil {
			return err
		}
		item["Rev"] = number(old + 1)
		put := &d.Put{TableName: &a.table, Item: item, ConditionExpression: aws.String("attribute_not_exists(PK)")}
		if old != 0 {
			put.ConditionExpression = aws.String("Rev = :old")
			put.ExpressionAttributeValues = attrs{":old": number(old)}
		}
		writes = append(writes, d.TransactWriteItem{Put: put})
	}
	_, err := a.db.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: writes})
	return err
}

func list[T item](ctx context.Context, a *app, pk, prefix, after string) ([]T, string, error) {
	in := &dynamodb.QueryInput{TableName: &a.table, ConsistentRead: aws.Bool(true), KeyConditionExpression: aws.String("PK = :p AND begins_with(SK,:s)"), ExpressionAttributeValues: attrs{":p": str(pk), ":s": str(prefix)}, Limit: aws.Int32(48), ScanIndexForward: aws.Bool(false)}
	if after != "" {
		in.ExclusiveStartKey = key(pk, after)
	}
	out, err := a.db.Query(ctx, in)
	if err != nil {
		return nil, "", err
	}
	var rows []T
	if err = av.UnmarshalListOfMaps(out.Items, &rows); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out.LastEvaluatedKey) > 0 {
		next = out.LastEvaluatedKey["SK"].(*d.AttributeValueMemberS).Value
	}
	return rows, next, nil
}

func (a *app) send(ctx context.Context, row item) error {
	r := row.meta()
	_, err := a.queue.SendMessage(ctx, &sqs.SendMessageInput{QueueUrl: &a.queueURL, MessageBody: aws.String(r.PK + "/" + r.SK)})
	return err
}
