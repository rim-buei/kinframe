// Package main runs the AWS HTTP and queue Lambda handlers.
package main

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

type record struct {
	Previous                     string
	PreviewBytes                 int64
	Accounted                    bool
	Items                        []string `dynamodbav:",omitempty"`
	PK, SK                       string
	Rev                          int64
	Name, Role, State            string
	Space, Album, User           string
	Kind, MIME, Captured, SHA256 string
	Waiting                      bool
	remove                       bool
	Size                         int64
	Expires                      int64  `dynamodbav:",omitempty"`
	Work                         string `dynamodbav:",omitempty"`
	Due                          int64  `dynamodbav:",omitempty"`
	Attempts                     int
	Cursor                       string
}

type attrs = map[string]d.AttributeValue

func str(s string) d.AttributeValue   { return &d.AttributeValueMemberS{Value: s} }
func number(n int64) d.AttributeValue { return &d.AttributeValueMemberN{Value: fmt.Sprint(n)} }
func key(pk, sk string) attrs         { return attrs{"PK": str(pk), "SK": str(sk)} }
func now() int64                      { return time.Now().Unix() }
func id() string                      { return uuid.NewString() }

var missing = errors.New("not found")
var denied = errors.New("permission denied")
var invalid = errors.New("invalid request")

func (a *app) get(ctx context.Context, pk, sk string) (record, error) {
	out, err := a.db.GetItem(ctx, &dynamodb.GetItemInput{TableName: &a.table, Key: key(pk, sk), ConsistentRead: aws.Bool(true)})
	if err != nil {
		return record{}, err
	}
	if len(out.Item) == 0 {
		return record{}, missing
	}
	var r record
	if err = av.UnmarshalMap(out.Item, &r); err != nil {
		return r, err
	}
	if r.Expires != 0 && r.Expires <= now() {
		return record{}, missing
	}
	return r, nil
}

// Each write checks the revision read by the caller. Related writes commit together.
func (a *app) save(ctx context.Context, rows ...record) error {
	return a.commit(ctx, 0, 0, rows...)
}

// Maintain a per-space total in the same transaction as the final media state.
// Moving files within a space never changes the total.
func (a *app) commit(ctx context.Context, originals, previews int64, rows ...record) error {
	var writes []d.TransactWriteItem
	if originals != 0 || previews != 0 {
		writes = append(writes, d.TransactWriteItem{Update: &d.Update{
			TableName: &a.table, Key: key(rows[0].Space, "usage"),
			UpdateExpression:          aws.String("ADD #size :o, #previews :p"),
			ExpressionAttributeNames:  map[string]string{"#size": "Size", "#previews": "PreviewBytes"},
			ExpressionAttributeValues: attrs{":o": number(originals), ":p": number(previews)},
		}})
	}
	for _, r := range rows {
		if r.remove {
			writes = append(writes, d.TransactWriteItem{Delete: &d.Delete{TableName: &a.table, Key: key(r.PK, r.SK), ConditionExpression: aws.String("Rev = :old"), ExpressionAttributeValues: attrs{":old": number(r.Rev)}}})
			continue
		}
		old := r.Rev
		r.Rev++
		item, err := av.MarshalMap(r)
		if err != nil {
			return err
		}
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

func (a *app) list(ctx context.Context, pk, prefix, after string) ([]record, string, error) {
	in := &dynamodb.QueryInput{TableName: &a.table, ConsistentRead: aws.Bool(true), KeyConditionExpression: aws.String("PK = :p AND begins_with(SK,:s)"), ExpressionAttributeValues: attrs{":p": str(pk), ":s": str(prefix)}, Limit: aws.Int32(48), ScanIndexForward: aws.Bool(false)}
	if after != "" {
		in.ExclusiveStartKey = key(pk, after)
	}
	out, err := a.db.Query(ctx, in)
	if err != nil {
		return nil, "", err
	}
	var rows []record
	if err = av.UnmarshalListOfMaps(out.Items, &rows); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out.LastEvaluatedKey) > 0 {
		next = out.LastEvaluatedKey["SK"].(*d.AttributeValueMemberS).Value
	}
	return rows, next, nil
}
func (r *record) schedule(delay int64) {
	r.Work = "pending"
	r.Due = now() + delay
}
func (r *record) finish(state string) {
	r.Waiting = false
	r.State = state
	r.Work = ""
	r.Due = 0
	r.Cursor = ""
	r.Attempts = 0
}
func (a *app) send(ctx context.Context, r record) error {
	_, err := a.queue.SendMessage(ctx, &sqs.SendMessageInput{QueueUrl: &a.queueURL, MessageBody: aws.String(r.PK + "/" + r.SK)})
	return err
}
