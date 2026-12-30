package library

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	av "github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
)

// Compare local camera clock values so a trip stays grouped by the day
// recorded on the device. Upload IDs encode UTC Unix milliseconds.
func (m mediaItem) captureClock() time.Time {
	var t time.Time
	for _, layout := range []string{time.RFC3339, time.DateTime} {
		if parsed, err := time.Parse(layout, m.DisplayCapture()); err == nil {
			t = parsed
			break
		}
	}
	if t.IsZero() {
		return m.UploadedAt()
	}
	return t
}

func (m mediaItem) UploadedAt() time.Time {
	stamp, _, _ := strings.Cut(strings.TrimPrefix(m.SK, "M-"), "-")
	if ms, err := strconv.ParseInt(stamp, 10, 64); err == nil && len(stamp) == 13 {
		return time.UnixMilli(ms).UTC()
	}
	return time.Time{}
}

func (m mediaItem) timelineKey() string {
	return m.timelineKeyAt(m.captureClock())
}

func (m mediaItem) timelineKeyAt(t time.Time) string {
	return t.Format("20060102150405") + "-" + m.SK
}

func timelineItem(key string) string {
	_, sk, _ := strings.Cut(key, "-")
	return sk
}

type timelineEntry struct {
	key  string
	item mediaItem
}

type mediaDay struct {
	time.Time
	Count int
}

type timeline struct {
	rows          []timelineEntry
	days          map[string]int
	total, offset int
}

func (tl *timeline) add(m mediaItem, k, after string) {
	skipped := after != "" && k >= after
	if m.State == stateReady {
		// Count ready items across the entire album, including both sides
		// of a cursor that splits a capture day.
		if tl.days == nil {
			tl.days = make(map[string]int)
		}
		tl.days[k[:8]]++
		tl.total++
		if skipped {
			tl.offset++
		}
	}
	if skipped {
		return
	}
	i, _ := slices.BinarySearchFunc(tl.rows, k, func(e timelineEntry, key string) int { return strings.Compare(key, e.key) })
	if i >= 49 {
		return
	}
	tl.rows = slices.Insert(tl.rows, i, timelineEntry{k, m})
	if len(tl.rows) > 49 {
		tl.rows = tl.rows[:49]
	}
}

func (tl *timeline) page(ui *screen) {
	if len(tl.rows) > 48 {
		ui.Next = tl.rows[47].key
		tl.rows = tl.rows[:48]
	}
	ui.MediaTotal, ui.MediaOffset = tl.total, tl.offset
	var prev string
	for _, e := range tl.rows {
		if len(tl.days) > 1 && e.item.State == stateReady && e.key[:8] != prev {
			prev = e.key[:8]
			if prev != "00010101" {
				if ui.MediaDays == nil {
					ui.MediaDays = make(map[string]mediaDay)
				}
				date, _ := time.Parse("20060102", prev)
				ui.MediaDays[e.item.SK] = mediaDay{date, tl.days[prev]}
			}
		}
		ui.Media = append(ui.Media, e.item)
	}
}

// Existing keys are in upload order. Query only this album, retaining just
// the best 48 matches plus a lookahead regardless of the number of pages.
func (a *app) timelinePage(ctx context.Context, ui *screen, after string) error {
	in := &dynamodb.QueryInput{TableName: &a.table, ConsistentRead: aws.Bool(true),
		KeyConditionExpression:    aws.String("PK = :p AND begins_with(SK,:s)"),
		ExpressionAttributeValues: attrs{":p": str(ui.Album.SK), ":s": str("M-")}}
	if strings.HasPrefix(after, "M-") {
		after = ""
	}
	var tl timeline
	var latestKey string
	cameras := make(cameraCounts)
	pages := dynamodb.NewQueryPaginator(a.db, in)
	for pages.HasMorePages() {
		out, err := pages.NextPage(ctx)
		if err != nil {
			return err
		}
		var rows []mediaItem
		if err = av.UnmarshalListOfMaps(out.Items, &rows); err != nil {
			return err
		}
		for _, m := range rows {
			// Count the entire album before filtering or slicing the timeline.
			ui.Usage.add(m)
			if ui.Edit && !ui.TimelineOnly && m.State == stateUploading {
				ui.PendingUploads = append(ui.PendingUploads, m.SK)
			}
			if !ui.visibleMedia(m) {
				continue
			}
			key := m.timelineKey()
			// Keep the automatic link preview consistent with the album cover.
			if m.State == stateReady {
				latestKey = max(latestKey, key)
				if !ui.TimelineOnly {
					cameras.add(m)
				}
			}
			if ui.Filter.matches(m) {
				tl.add(m, key, after)
			}
		}
	}
	ui.PreviewItem = timelineItem(latestKey)
	if !ui.TimelineOnly {
		ui.Cameras = cameras.options(ui.Filter.Camera)
	}
	tl.page(ui)
	return nil
}
