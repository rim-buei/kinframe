package library

import (
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/rim-buei/kinframe/internal/storage"
)

func (a *app) file(w http.ResponseWriter, r *http.Request, ui screen, sk string) error {
	if !strings.HasPrefix(sk, "M-") {
		return invalid
	}
	m, err := get[mediaItem](r.Context(), a, ui.Album.SK, sk)
	if err != nil {
		return err
	}
	view := r.URL.Query().Get("view")
	if m.State != stateReady && !(ui.Edit && m.State == stateTrash && view == "thumb") {
		return denied
	}
	var key string
	switch view {
	case "thumb":
		key = storage.ThumbKey(m.Space, m.SK)
	case "preview":
		key = storage.PreviewKey(m.Space, m.SK)
	case "original", "download":
		if !ui.Album.OriginalsAvailable() {
			return denied
		}
		key = storage.OriginalKey(m.Space, m.SK)
		if view == "download" {
			// Sign the attachment header so large videos stream directly from S3.
			name := path.Base(strings.ReplaceAll(m.Name, "\\", "/"))
			disposition := mime.FormatMediaType("attachment", map[string]string{"filename": name})
			out, err := a.signer.PresignGetObject(r.Context(), &s3.GetObjectInput{
				Bucket: &a.bucket, Key: &key, ResponseContentDisposition: &disposition,
			}, s3.WithPresignExpires(10*time.Minute))
			if err != nil {
				return err
			}
			http.Redirect(w, r, out.URL, http.StatusFound)
			return nil
		}
	default:
		return invalid
	}
	return a.redirectObject(w, r, key)
}

func (a *app) cover(w http.ResponseWriter, r *http.Request, al album) error {
	if al.Cover != "" {
		return a.redirectObject(w, r, storage.ThumbKey(al.Space, al.Cover))
	}
	// Older nonempty date caches lack a cover. Upgrade them on first use.
	if al.CaptureDates == nil || (al.CaptureDates.Last != "" && al.CaptureDates.LatestKey == "") {
		if err := a.albumDates(r.Context(), &al); err != nil {
			return err
		}
	}
	if sk := timelineItem(al.CaptureDates.LatestKey); sk != "" {
		return a.redirectObject(w, r, storage.ThumbKey(al.Space, sk))
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	_, err := w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 160 100"><path fill="none" stroke="#989ba0" d="M70 43h20v14H70z M70 54l7-7 10 10"/></svg>`))
	return err
}

func (a *app) redirectObject(w http.ResponseWriter, r *http.Request, key string) error {
	dest, err := a.objects.PresignGet(r.Context(), key, 10*time.Minute)
	if err != nil {
		return err
	}
	http.Redirect(w, r, dest, 302)
	return nil
}

const uploadValidity = 15 * time.Minute
const uploadCheckDelay = uploadValidity + time.Minute

func (a *app) upload(w http.ResponseWriter, r *http.Request, ui screen, name string) error {
	ctx := r.Context()
	al := ui.Album
	if al.State != stateHot || name == "" {
		return invalid
	}
	n, err := strconv.ParseInt(r.PostFormValue("size"), 10, 64)
	if err != nil || !a.validUploadSize(n) {
		return invalid
	}
	mime := r.PostFormValue("mime")
	kind := "photo"
	if strings.HasPrefix(mime, "video/") {
		kind = "video"
	} else if !strings.HasPrefix(mime, "image/") {
		return invalid
	}
	m := mediaItem{task: task{metadata: metadata{PK: al.SK, SK: fmt.Sprintf("M-%013d-%s", time.Now().UnixMilli(), id())}, Space: al.Space, State: stateUploading}, Album: al.SK, User: ui.User.User, Name: name, Kind: kind, MIME: mime, Size: n}
	m.schedule(int64(uploadCheckDelay / time.Second))
	signed, err := a.signer.PresignPostObject(ctx, &s3.PutObjectInput{Bucket: &a.bucket, Key: aws.String("incoming/" + m.PK + "/" + m.SK)}, func(o *s3.PresignPostOptions) {
		o.Expires = uploadValidity
		o.Conditions = []any{[]any{"content-length-range", n, n}}
	})
	if err != nil {
		return err
	}
	// A rejected transaction wrote nothing. Retry only after rechecking access
	// and album state, keeping the same upload key and signed form.
	for attempt := 0; ; attempt++ {
		al.touch()
		err = a.save(ctx, checkRevision(ui.Space), al, m)
		if !writeConflict(err) || attempt >= 2 {
			break
		}
		ui.Space, err = get[membership](ctx, a, ui.Space.PK, ui.Space.SK)
		if err != nil {
			return err
		}
		if !ui.Space.canEdit() {
			return denied
		}
		al, err = get[album](ctx, a, al.PK, al.SK)
		if err != nil {
			return err
		}
		if al.State != stateHot {
			return invalid
		}
	}
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(map[string]any{"url": signed.URL, "fields": signed.Values, "id": m.SK})
}

func (a *app) changeMedia(w http.ResponseWriter, r *http.Request, ui screen, action string) error {
	ctx := r.Context()
	al := ui.Album
	sk := r.PostFormValue("item")
	if !strings.HasPrefix(sk, "M-") {
		return invalid
	}
	m, err := get[mediaItem](ctx, a, al.SK, sk)
	if err != nil {
		return err
	}
	switch action {
	case "cleanup":
		if !ui.Manage || (m.State != stateFailed && m.State != statePurgeFailed) {
			return denied
		}
		m.State = statePurging
		m.schedule(0)
	case "undo", "purge":
		al.LastMediaChangeAt = now()
		if al.State != stateHot || m.State != stateTrash || m.Due <= now() {
			return denied
		}
		if action == "purge" {
			if !ui.Manage {
				return denied
			}
			m.State = statePurging
			m.schedule(0)
		} else {
			m.finish(stateReady)
			al.CaptureDates = nil
		}
	default:
		return invalid
	}
	al.touch()
	if err = a.save(ctx, checkRevision(ui.Space), al, m); err != nil {
		return err
	}
	if m.State == statePurging {
		a.notify(ctx, m)
	}
	if r.URL.Query().Get("view") == "trash" {
		return a.redirect(w, r, ui.listPage("trash"))
	}
	return a.redirect(w, r, ui.GalleryReturn())
}

// Both the uploader and the album poll a bounded range instead of rebuilding
// the timeline. Only the uploader gets individual results. Other editors can
// distinguish pending items from finished ones, as in the gallery.
func (a *app) uploadStatus(w http.ResponseWriter, r *http.Request, ui screen) error {
	if !ui.Edit || r.URL.Query().Has("set") {
		return denied
	}
	q := r.URL.Query()
	ids := q["watch"]
	if len(ids) > 48 {
		return invalid
	}
	newest := q.Get("from")
	for _, sk := range ids {
		if !strings.HasPrefix(sk, "M-") || len(sk) > 100 {
			return invalid
		}
		newest = max(newest, sk)
	}
	if !strings.HasPrefix(newest, "M-") || len(newest) > 100 {
		return invalid
	}
	// DynamoDB uses an exclusive cursor. Media keys are ASCII and fixed-length.
	rows, next, err := list[mediaItem](r.Context(), a, ui.Album.SK, "M-", newest+"~")
	if err != nil {
		return err
	}
	states := make(map[string]string)
	for _, sk := range ids {
		// A watched item may have moved since the page opened.
		if sk >= next && sk <= newest {
			states[sk] = "finished"
		}
	}
	for _, m := range rows {
		if _, watched := states[m.SK]; len(ids) > 0 && !watched {
			continue
		}
		if m.User == ui.User.User {
			states[m.SK] = m.State
			if m.Duplicate {
				states[m.SK] = stateDuplicate
			}
		} else if len(ids) > 0 && m.State == stateUploading {
			states[m.SK] = stateUploading
		}
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(states)
}
