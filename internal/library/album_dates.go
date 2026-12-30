package library

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	av "github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	d "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// A nil range needs a refresh. An empty range is a known empty album.
// ISO calendar days preserve the local dates used by the album timeline.
type captureDates struct {
	First, Last    string
	LatestKey      string
	Photos, Videos int64 `dynamodbav:",omitempty"`
	CountsReady    bool  `dynamodbav:",omitempty"` // Older caches contain only dates and the cover key.
}

func (dates *captureDates) add(m mediaItem) {
	if m.State != stateReady {
		return
	}
	if m.Kind == "video" {
		dates.Videos++
	} else {
		dates.Photos++
	}
	t := m.captureClock()
	dates.LatestKey = max(dates.LatestKey, m.timelineKeyAt(t))
	if t.IsZero() {
		return
	}
	day := t.Format(time.DateOnly)
	if dates.First == "" || day < dates.First {
		dates.First = day
	}
	dates.Last = max(dates.Last, day)
}

func (dates *captureDates) Label(lang string) string {
	if dates == nil || dates.First == "" {
		return ""
	}
	first, _ := time.Parse(time.DateOnly, dates.First)
	last, _ := time.Parse(time.DateOnly, dates.Last)
	if lang == "ja" {
		const full = "2006年1月2日"
		switch {
		case dates.First == dates.Last:
			return first.Format(full)
		case first.Year() != last.Year():
			return first.Format(full) + "〜" + last.Format(full)
		case first.Month() != last.Month():
			return first.Format(full) + "〜" + last.Format("1月2日")
		default:
			return first.Format(full) + "〜" + last.Format("2日")
		}
	}
	const full = "Jan 2, 2006"
	switch {
	case dates.First == dates.Last:
		return first.Format(full)
	case first.Year() != last.Year():
		return first.Format(full) + " – " + last.Format(full)
	case first.Month() != last.Month():
		return first.Format("Jan 2") + " – " + last.Format(full)
	default:
		return first.Format("Jan 2") + "–" + last.Format("2, 2006")
	}
}

func (a *app) albumDates(ctx context.Context, al *album) error {
	dates := captureDates{CountsReady: true}
	in := &dynamodb.QueryInput{TableName: &a.table, ConsistentRead: aws.Bool(true),
		KeyConditionExpression:    aws.String("PK = :p AND begins_with(SK,:s)"),
		ExpressionAttributeValues: attrs{":p": str(al.SK), ":s": str("M-")},
		ProjectionExpression:      aws.String("SK, #state, #kind, Captured, CapturedOverride"),
		ExpressionAttributeNames:  map[string]string{"#state": "State", "#kind": "Kind"}}
	pages := dynamodb.NewQueryPaginator(a.db, in)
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
			dates.add(m)
		}
	}
	al.CaptureDates = &dates
	// Never store stale dates over a concurrent upload, move or date edit.
	// Filling the cache doesn't change the album revision or update order.
	value, err := av.Marshal(dates)
	if err != nil {
		return err
	}
	_, err = a.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: &a.table, Key: key(al.PK, al.SK),
		UpdateExpression:          aws.String("SET CaptureDates = :dates"),
		ConditionExpression:       aws.String("Rev = :rev AND attribute_not_exists(CaptureDates.CountsReady)"),
		ExpressionAttributeValues: attrs{":dates": value, ":rev": number(al.Rev)},
	})
	var conflict *d.ConditionalCheckFailedException
	if err != nil && !errors.As(err, &conflict) {
		log.Printf("album date cache write failed: %T", err)
	}
	return nil
}

// Bound concurrent queries on the first visit to an existing space.
func (a *app) loadAlbumDates(ctx context.Context, albums []album) error {
	var wg sync.WaitGroup
	var once sync.Once
	var firstErr error
	slots := make(chan struct{}, 6)
	for i := range albums {
		al := &albums[i]
		if al.hidden() || (al.CaptureDates != nil && al.CaptureDates.CountsReady) {
			continue
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			if err := a.albumDates(ctx, al); err != nil {
				once.Do(func() { firstErr = err })
			}
		})
	}
	wg.Wait()
	return firstErr
}
