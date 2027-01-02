package library

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sqs"

	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/storage"
	"github.com/rim-buei/kinframe/internal/testutil"
)

func TestCloudWorkflow(t *testing.T) {
	endpoint := os.Getenv("MOTO_URL")
	if !strings.HasPrefix(endpoint, "http://127.0.0.1:") {
		t.Skip("run scripts/test_cloud.sh")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	cfg := aws.Config{Region: "us-east-1", BaseEndpoint: &endpoint, Credentials: credentials.NewStaticCredentialsProvider("test", "test", "")}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) { o.UsePathStyle = true })
	obj := storage.NewS3Store(client, "family")
	a := app{db: dynamodb.NewFromConfig(cfg), objects: obj, signer: s3.NewPresignClient(client), queue: sqs.NewFromConfig(cfg), queueURL: os.Getenv("MOTO_QUEUE"), table: "library", bucket: "family", origin: "https://family.example"}
	owner := googleLogin(t, &a, "ok", "")
	check(a.save(ctx, session{metadata: metadata{PK: "session", SK: digest("guest")}, User: "U-guest"}))
	request := func(path, body, who string, status int, extra ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Origin", a.origin)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if who == "owner" {
			who = owner
		}
		r.AddCookie(&http.Cookie{Name: "__Host-session", Value: who})
		for _, c := range extra {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s got %d: %.200s", path, w.Code, w.Body.String())
		}
		return w
	}
	space := request("/", "action=space&name=Family", "owner", 303).Header().Get("Location")
	albumURL := request(space, "action=album&name=Summer", "owner", 303).Header().Get("Location")
	request(albumURL, "", "guest", 404)
	request(albumURL+"&view=timeline&after=20250101000000-M-first", "", "guest", 404)
	request(albumURL+"&view=timeline", "", "owner", 400)
	request(albumURL+"&view=timeline&after=20250101000000-M-first&set="+newCode(), "", "owner", 400)
	request(albumURL+"&view=cover", "", "guest", 404)
	request(albumURL+"&view=cover", "", "owner", 200)
	invitation := request(space, "action=invite&role=viewer", "owner", 200)
	token := regexp.MustCompile("invite=([0-9a-f-]{72})").FindStringSubmatch(invitation.Body.String())
	if len(token) != 2 {
		t.Fatal("missing invitation")
	}
	request(space, "action=rename-space&name=+", "owner", 400)
	request(space, "action=rename-space&name=Family2026&inline=1", "owner", 204)
	request(albumURL, "action=rename&name=Summer&inline=1", "owner", 204)
	guest := googleLogin(t, &a, "guest", "invite="+token[1])
	request("/?invite="+token[1], "action=accept", guest, 303)
	request(space+"&view=trash", "", "guest", 403)
	request(space+"&view=trash&part=grid", "", "guest", 403)
	request(albumURL+"&view=trash-cover", "", "guest", 404)
	request("/?invite="+token[1], "action=accept", "guest", 404)
	googleLogin(t, &a, "guest", strings.TrimPrefix(albumURL, "/?"))
	seen := request(albumURL, "", "guest", 200).Result().Cookies()[0]
	if got := request("/", "", "guest", 303, seen).Header().Get("Location"); got != space {
		t.Fatal(got)
	}
	request("/?spaces=1", "", "guest", 200, seen)
	request("/", "", "owner", 200, seen)
	request(albumURL, "action=language&language=fr", "guest", 400)
	if got := request(albumURL, "action=language&language=ja", "guest", 303).Header().Get("Location"); got != albumURL {
		t.Fatal(got)
	}
	// The second session for the same user inherits the preference.
	if !strings.Contains(request(albumURL+"&view=trash", "", "guest", 403).Body.String(), "権限がありません") {
		t.Fatal("error page ignored language")
	}
	localized := request(albumURL, "", guest, 200).Body.String()
	fragment := request(albumURL+"&view=timeline&after=20250101000000-M-first", "", guest, 200).Body.String()
	if !strings.Contains(fragment, `class="media-grid"`) || !strings.Contains(fragment, "表示できる写真や動画はありません。") || strings.Contains(fragment, "<html") {
		t.Fatal("expected a localized grid fragment")
	}
	for _, label := range []string{`<html lang="ja">`, `lang="ja" selected`, "アルバムを共有", "言語", "Summer"} {
		if !strings.Contains(localized, label) {
			t.Fatalf("missing %q", label)
		}
	}
	if request(albumURL, "", "owner", 200).Header().Get("Content-Language") != "en" {
		t.Fatal("language leaked between users")
	}
	request(albumURL, "action=preferences&language=ja&theme=invalid", guest, 400)
	request(albumURL, "action=preferences&language=ja&theme=dark", guest, 303)
	dark := request(albumURL, "", "guest", 200).Body.String()
	if !strings.Contains(dark, `href="/dark.css">`) || !strings.Contains(dark, `value="dark" selected`) || !strings.Contains(dark, "端末に合わせる") {
		t.Fatal("dark appearance not restored across sessions")
	}
	if !strings.Contains(request(albumURL, "", "owner", 200).Body.String(), `media="(prefers-color-scheme: dark)"`) {
		t.Fatal("appearance leaked to another user")
	}
	request(albumURL, "action=language&language=auto", guest, 303)
	if !strings.Contains(request(albumURL, "", guest, 200).Body.String(), `value="dark" selected`) {
		t.Fatal("language-only form cleared appearance")
	}
	request(albumURL, "action=preferences&language=auto&theme=light", guest, 303)
	if strings.Contains(request(albumURL, "", "guest", 200).Body.String(), "dark.css") {
		t.Fatal("light appearance must ignore system dark mode")
	}
	request(albumURL, "action=preferences&language=auto&theme=auto", guest, 303)
	if !strings.Contains(request(albumURL, "", "guest", 200).Body.String(), `media="(prefers-color-scheme: dark)"`) {
		t.Fatal("system appearance not restored")
	}
	if request(albumURL, "", "guest", 200).Header().Get("Content-Language") != "en" {
		t.Fatal("browser default not restored")
	}
	request(albumURL+"&view=trash", "", "guest", 403)
	request(albumURL+"&view=trash", "action=empty-trash&confirm=1", "guest", 403)
	request(albumURL+"&view=links", "", "guest", 403)
	request(albumURL, "action=revoke-link&code="+newCode(), "guest", 403)
	request(albumURL, "action=set-cover&item=M-test", "guest", 403)
	request(albumURL, "action=unset-cover&item=M-test", "guest", 403)
	request(albumURL, "action=edit-date&mode=reset&item=M-test&rev=1", "guest", 403)
	request(albumURL, "action=archive", "guest", 403)
	request(albumURL, "action=auto-archive&mode=off", "guest", 403)
	request(albumURL, "action=pin", guest, 403)
	request(space, "action=pin&item=usage", "owner", 400)
	request(albumURL, "action=pin&inline=1", "owner", 204)
	request(albumURL+"&set="+newCode(), "action=unpin", "owner", 403)
	if pinnedURL := request(albumURL, "action=pin", "owner", 303).Header().Get("Location"); pinnedURL != albumURL {
		t.Fatal(pinnedURL)
	}
	viewerGrid := request(space+"&view=albums", "", guest, 200).Body.String()
	if !strings.Contains(viewerGrid, `aria-label="Pinned"`) || strings.Contains(viewerGrid, `value="unpin"`) {
		t.Fatal("expected read-only pin for viewer")
	}
	request(albumURL, "action=unpin", guest, 403)
	request(space, "action=membership&user=U-guest&role=editor", "owner", 303)
	request(albumURL, "action=unpin", guest, 403)
	request(space, "action=membership&user=U-guest&role=admin", "owner", 303)
	request(albumURL, "action=unpin", guest, 303)
	if strings.Contains(request(space+"&view=albums", "", "owner", 200).Body.String(), `class="album-pin"`) {
		t.Fatal("admin unpin was not reflected for owner")
	}
	request(space, "action=rename-space&name=Denied", guest, 403)
	request(space, "action=auto-archive&mode=off", guest, 403)
	request(albumURL, "action=auto-archive&mode=off", guest, 303)
	request(albumURL, "action=auto-archive&mode=inherit", guest, 303)
	request(space, "action=rename-space&name=Family2027", "owner", 303)
	for _, p := range []string{"/?spaces=1", space, albumURL} {
		for _, who := range []string{"owner", guest} {
			body := request(p, "", who, 200).Body.String()
			if !strings.Contains(body, "Family2027") || strings.Contains(body, "Family2026") {
				t.Fatal("stale space name", p)
			}
			if strings.Contains(body, "rename-space") != (p == space && who == "owner") {
				t.Fatal("incorrect visibility of space settings")
			}
			if strings.Contains(body, "Storage usage") != (p == albumURL || (p == space && who == "owner")) {
				t.Fatal("incorrect visibility of storage usage")
			}
		}
	}
	delegated := request(space, "action=invite&role=editor", guest, 200)
	link := regexp.MustCompile("invite=([0-9a-f-]{72})").FindString(delegated.Body.String())
	if link == "" {
		t.Fatal("missing delegated link")
	}
	check(a.save(ctx, session{metadata: metadata{PK: "session", SK: digest("visitor")}, User: "U-visitor"}))
	request(space, "action=membership&user=U-guest&role=viewer", "owner", 303)
	request("/?"+link, "action=accept", "visitor", 403)
	request(space, "action=membership&user=U-guest&role=remove", "owner", 303)
	request("/", "", "guest", 200, seen)
	request("/?"+link, "action=accept", "visitor", 404)
	request(albumURL, "", "visitor", 404)
	request(albumURL, "", "guest", 404)
	data := testutil.JPEG(t)
	out := request(albumURL, fmt.Sprintf("action=upload&name=trip.jpg&mime=image/jpeg&size=%d", len(data)), "owner", 200)
	var signed struct {
		URL, ID string
		Fields  map[string]string
	}
	check(json.Unmarshal(out.Body.Bytes(), &signed))
	statusURL := albumURL + "&view=upload-status&from=" + signed.ID
	request(statusURL, "", "guest", 404)
	checkStatus := func(state string) {
		t.Helper()
		var states map[string]string
		check(json.Unmarshal(request(statusURL, "", "owner", 200).Body.Bytes(), &states))
		if states[signed.ID] != state {
			t.Fatalf("expected %s, got %v", state, states)
		}
	}
	checkStatus(stateUploading)
	watch := albumURL + "&part=status&watch=" + signed.ID
	request(watch, "", "guest", 404)
	checkJob := func(path, job, state string) {
		t.Helper()
		if !strings.Contains(request(path, "", "owner", 200).Body.String(), `data-job="`+job+`"`) {
			t.Fatal("missing progress", job)
		}
		if got := strings.TrimSpace(request(path+"&part=status", "", "owner", 200).Body.String()); got != `"`+state+`"` {
			t.Fatal("unexpected status", got)
		}
	}
	if !strings.Contains(request(albumURL+"&kind=video", "", "owner", 200).Body.String(), `data-job="previews"`) ||
		!strings.Contains(request(watch, "", "owner", 200).Body.String(), `"uploading"`) {
		t.Fatal("missing filtered upload progress")
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for k, v := range signed.Fields {
		check(form.WriteField(k, v))
	}
	file, err := form.CreateFormFile("file", "trip.jpg")
	check(err)
	_, err = file.Write(data)
	check(err)
	check(form.Close())
	if !strings.HasPrefix(signed.URL, endpoint) {
		t.Fatal("unexpected upload host")
	}
	resp, err := http.Post(signed.URL, form.FormDataContentType(), &body)
	check(err)
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		t.Fatal(resp.Status)
	}

	check(a.sweep(ctx))
	u, err := url.Parse(albumURL)
	check(err)
	// SQS-triggered work must never need a queue client, even for child jobs.
	worker := a
	worker.queue = nil
	run := func(pk, sk string) {
		event := events.SQSEvent{Records: []events.SQSMessage{{Body: pk + "/" + sk}}}
		check(worker.handleWork(ctx, event))
		check(worker.handleWork(ctx, event))
	}
	t.Run("bounded page recovery", func(t *testing.T) {
		job := trashJob{task: task{metadata: metadata{PK: "A-budget", SK: emptyTrashKey}, State: emptyTrashKey}}
		job.schedule(0)
		check(a.save(ctx, job))
		pages := 0
		page := func(_ context.Context, j *trashJob) error {
			pages++
			if pages > maxWorkerSteps {
				t.Fatal("exceeded step budget")
			}
			j.Cursor = fmt.Sprintf("M-%03d", pages)
			j.schedule(0)
			return nil
		}
		check(runTask(ctx, &worker, job.PK, job.SK, false, page))
		saved, err := get[trashJob](ctx, &a, job.PK, job.SK)
		check(err)
		if pages != maxWorkerSteps || saved.Cursor != fmt.Sprintf("M-%03d", pages) || saved.Work != workPending || saved.Due > now() || saved.Attempts != 0 {
			t.Fatal(saved)
		}
		// A new delivery can resume and finish without a stale lease.
		run(job.PK, job.SK)
		done, err := get[trashJob](ctx, &a, job.PK, job.SK)
		check(err)
		if done.State != stateDeleted || done.Work != "" {
			t.Fatal(done)
		}
	})
	al := u.Query().Get("album")
	upload := events.SQSEvent{Records: []events.SQSMessage{{Body: fmt.Sprintf("%q", signed.Fields["key"])}}}
	check(worker.handleWork(ctx, upload))
	check(worker.handleWork(ctx, upload))
	m, err := get[mediaItem](ctx, &a, al, signed.ID)
	check(err)
	usage, err := get[spaceUsage](ctx, &a, u.Query().Get("space"), "usage")
	check(err)
	if usage.Size != int64(len(data)) || usage.PreviewBytes == 0 {
		t.Fatal("usage after duplicate import", usage)
	}
	checkStatus(stateReady)
	if !strings.Contains(request(watch, "", "owner", 200).Body.String(), `"ready"`) {
		t.Fatal("missing upload completion")
	}
	t.Run("automatic cover follows capture time", func(t *testing.T) {
		const pk = "A-auto-cover"
		row := album{task: task{metadata: metadata{PK: m.Space, SK: pk}, Space: m.Space, State: stateHot}, Album: pk}
		early := mediaItem{task: task{metadata: metadata{PK: pk, SK: "M-1704067200000-a"}, Space: m.Space, State: stateReady}, Captured: "2023-12-31 18:04:00", Kind: "video"}
		late := early
		late.SK, late.Captured, late.Kind = "M-1704067201000-b", "2023-12-31 18:03:00", "photo"
		trashed := late
		trashed.SK, trashed.State, trashed.Captured = "M-1704067202000-c", stateTrash, "2024-01-01 00:00:00"
		// A pre-count cache already has a valid date range and cover.
		row.CaptureDates = &captureDates{First: "2023-12-31", Last: "2023-12-31", LatestKey: early.timelineKeyAt(early.captureClock())}
		check(a.save(ctx, row, early, late, trashed))
		grid := request(space+"&view=albums", "", "owner", 200).Body.String()
		if !strings.Contains(grid, `aria-label="Videos 1"`) {
			t.Fatal("missing video count in the album grid")
		}
		path := space + "&album=" + pk
		assertCover := func(want string) {
			t.Helper()
			res := request(path+"&view=cover", "", "owner", 302)
			u, err := res.Result().Location()
			check(err)
			if !strings.HasSuffix(u.Path, storage.ThumbKey(m.Space, want)) {
				t.Fatalf("expected cover %s, got %s", want, u.Path)
			}
		}
		assertCover(early.SK)
		cached, err := get[album](ctx, &a, m.Space, pk)
		check(err)
		if cached.CaptureDates == nil || timelineItem(cached.CaptureDates.LatestKey) != early.SK {
			t.Fatal("automatic cover not cached")
		}
		if !cached.CaptureDates.CountsReady || cached.CaptureDates.Photos != 1 || cached.CaptureDates.Videos != 1 || cached.Rev != 1 {
			t.Fatal("unexpected refreshed cache", cached.CaptureDates, cached.Rev)
		}
		request(path, "action=set-cover&item="+late.SK, "owner", 303)
		assertCover(late.SK)
		request(path, "action=unset-cover&item="+late.SK, "owner", 303)
		assertCover(early.SK)
		request(path, "action=edit-date&mode=set&dateTime=2023-12-31+18:05:00&item="+late.SK+"&rev=1", "owner", 303)
		assertCover(late.SK)
		// Keep the synthetic album out of subsequent space-wide assertions.
		cached, err = get[album](ctx, &a, m.Space, pk)
		check(err)
		cached.remove = true
		early.remove, late.remove, trashed.remove = true, true, true
		early.Rev, late.Rev, trashed.Rev = 1, 2, 1
		check(a.save(ctx, cached, early, late, trashed))
	})
	t.Run("interrupted upload", func(t *testing.T) {
		const pk, sp = "A-interrupted", "S-interrupted"
		check(a.save(ctx, album{task: task{metadata: metadata{PK: sp, SK: pk}, Space: sp, State: stateHot}, Album: pk}))
		stage := func(age int64) mediaItem {
			sk := fmt.Sprintf("M-%013d-%s", (now()-age)*1000, id())
			row := mediaItem{task: task{metadata: metadata{PK: pk, SK: sk}, Space: sp, State: stateUploading}, Album: pk, Size: int64(len(data)), Kind: "photo", MIME: "image/jpeg"}
			row.schedule(0)
			check(a.save(ctx, row))
			return row
		}
		early := stage(60)
		run(pk, early.SK)
		waiting, err := get[mediaItem](ctx, &a, pk, early.SK)
		check(err)
		if waiting.State != stateUploading || waiting.Work != workPending || waiting.Attempts != 1 {
			t.Fatal(waiting)
		}

		late := stage(960)
		run(pk, late.SK)
		stopped, err := get[mediaItem](ctx, &a, pk, late.SK)
		check(err)
		if stopped.State != stateInterrupted || stopped.Work != "" || stopped.Expires <= now() || stopped.Accounted || (screen{Edit: true}).visibleMedia(stopped) {
			t.Fatal(stopped)
		}
		if _, err := get[spaceUsage](ctx, &a, sp, "usage"); err != missing {
			t.Fatalf("unexpected usage: %v", err)
		}

		// A transfer started with a valid signature can finish after the sweep.
		key := "incoming/" + pk + "/" + late.SK
		check(obj.Put(ctx, key, bytes.NewReader(data), "image/jpeg"))
		event := events.SQSEvent{Records: []events.SQSMessage{{Body: key}}}
		check(worker.handleWork(ctx, event))
		check(worker.handleWork(ctx, event))
		done, err := get[mediaItem](ctx, &a, pk, late.SK)
		check(err)
		if done.State != stateReady || done.Expires != 0 || !done.Accounted {
			t.Fatal(done)
		}
	})
	t.Run("duplicate uploads", func(t *testing.T) {
		testDuplicateUploads(t, &a, data)
	})
	t.Run("cross-space copy", func(t *testing.T) {
		testCopy(t, &a, m)
	})
	checkUsage := func(path string, photos, videos int, size int64) {
		t.Helper()
		body := request(path, "", "owner", 200).Body.String()
		for _, want := range []string{fmt.Sprintf("Photos</dt><dd>%d</dd>", photos), fmt.Sprintf("Videos</dt><dd>%d</dd>", videos), "Total</dt><dd>" + formatSize(size) + "</dd>"} {
			if !strings.Contains(body, want) {
				t.Fatalf("missing %q in %s", want, path)
			}
		}
	}
	checkUsage(space, 1, 0, usage.Total())
	checkUsage(albumURL, 1, 0, usage.Total())
	albumDates := func(sk string) captureDates {
		t.Helper()
		body := request(space+"&sort=captured", "", "owner", 200).Body.String()
		row, err := get[album](ctx, &a, m.Space, sk)
		check(err)
		if row.CaptureDates == nil || !strings.Contains(body, row.CaptureDates.Label("en")) {
			t.Fatalf("missing album dates for %s", sk)
		}
		return *row.CaptureDates
	}
	originalDates := captureDates{CountsReady: true}
	originalDates.add(m)
	if got := albumDates(al); got != originalDates || got.First == "" {
		t.Fatal("dates after upload", got)
	}
	if m.State != "ready" || len(m.SHA256) != 64 {
		t.Fatal(m)
	}
	if !strings.Contains(request(albumURL, "", "owner", 200).Body.String(), signed.ID) {
		t.Fatal("missing thumbnail")
	}
	public := func(path string, status int) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		a.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != status {
			t.Fatalf("public response: %d", w.Code)
		}
		return w
	}
	if strings.Contains(public(albumURL, 200).Body.String(), "og:image") {
		t.Fatal("private cover published")
	}
	proof := func(body string) string {
		t.Helper()
		match := regexp.MustCompile(`data-proof="([a-zA-Z0-9_-]+)"`).FindStringSubmatch(body)
		if len(match) != 2 || strings.Contains(body, "&amp;preview=") {
			t.Fatal("missing private panel proof")
		}
		return match[1]
	}
	// Old long URLs must stay inaccessible even if the selection row still exists.
	oldSet := id()
	check(a.save(ctx, metadata{PK: al, SK: "L-" + oldSet, Expires: now() + 86400}))
	for _, path := range []string{albumURL + "&set=" + oldSet, albumURL + "&preview=" + id(), albumURL + "&view=shared-cover"} {
		public(path, 404)
		request(path, "", "owner", 404)
	}
	prepare := func(path string) string {
		t.Helper()
		body := request(path, "", "owner", 200).Body.String()
		res := request(path, "action=prepare-link&proof="+proof(body), "owner", 200)
		p, ok := strings.CutPrefix(res.Body.String(), a.origin+a.prefix)
		if !ok || !regexp.MustCompile(`^/s/[A-Za-z0-9_-]{16}$`).MatchString(p) {
			t.Fatal("unexpected sharing URL", res.Body.String())
		}
		return p
	}
	request(albumURL, "action=prepare-link&proof=bad", "owner", 409)
	panelProof := proof(request(albumURL, "", "owner", 200).Body.String())
	public(albumURL+"&preview="+panelProof+"&view=shared-cover", 404)
	if !strings.Contains(request(albumURL+"&view=links", "", "owner", 200).Body.String(), "No active sharing links.") {
		t.Fatal("opening the album or link manager issued a link")
	}
	full := prepare(albumURL)
	if prepare(albumURL) != full {
		t.Fatal("full album link not reused")
	}
	code := strings.TrimPrefix(full, "/s/")
	targetRow, err := get[shortTarget](ctx, &a, "short", code)
	check(err)
	if targetRow.Expires != 0 {
		t.Fatal("full album link should not expire")
	}
	public(full+"?view=shared-cover", 200)
	request(full, "", "guest", 404)
	if dest := request(full+"?space=other&set=bad", "", "owner", 303).Header().Get("Location"); dest != albumURL {
		t.Fatal(dest)
	}
	a.prefix = "/photos"
	page := public(full, 200).Body.String()
	a.prefix = ""
	if !strings.Contains(page, a.origin+"/photos"+full+"?view=shared-cover") || !strings.Contains(page, "/photos/login?short="+code) || strings.Contains(page, al) {
		t.Fatal("unexpected public short link page")
	}
	googleLogin(t, &a, "ok", "short="+code)
	public("/s/invalid", 404)
	first := mediaItem{task: task{metadata: metadata{PK: al, SK: "M-first"}, State: stateReady, Space: m.Space}, Name: "first.jpg"}
	first.Details = &media.Details{Camera: "Apple iPhone 15 Pro"}
	second := first
	second.Details = &media.Details{Camera: "APPLE  iPhone 15 PRO"}
	second.SK = "M-second"
	second.Name = "second.jpg"
	check(a.save(ctx, first, second))
	const setDate = "action=edit-date&mode=set&dateTime=2020-01-02+13:00:05"
	request(albumURL, setDate+"&item=M-first&rev=1&item=M-first&rev=1", "owner", 400)
	request(albumURL, setDate+"&item=M-first&rev=1&item=M-second&rev=1", "owner", 303)
	if got := albumDates(al); got.First != min("2020-01-02", originalDates.First) || got.Last != max("2020-01-02", originalDates.Last) {
		t.Fatal("dates after correction", got)
	}
	const dayFilter = "&kind=photo&start=2020-01-02&end=2020-01-02"
	filteredAlbum := request(albumURL+dayFilter, "", "owner", 200).Body.String()
	if !strings.Contains(filteredAlbum, "2 matches") || strings.Count(filteredAlbum, `class="media-item"`) != 2 ||
		!strings.Contains(filteredAlbum, `data-share="`+strings.ReplaceAll(albumURL, "&", "&amp;")+`"`) {
		t.Fatal("expected only the two corrected photos and a full album share")
	}
	const cameraFilter = "&camera=model%3Aapple+iphone+15+pro"
	// Gallery filters and its cursor survive both sublists, but neither
	// affects their results or becomes part of a public link.
	const galleryCursor = "20200102130005-M-second"
	filterPath := albumURL + cameraFilter + "&end=2020-01-02&kind=photo&start=2020-01-02"
	gallery := filterPath + "&after=" + galleryCursor
	filteredPage := request(gallery, "", "owner", 200).Body.String()
	for _, view := range []string{"trash", "links"} {
		path := filterPath + "&view=" + view + "&galleryAfter=" + galleryCursor
		if !strings.Contains(html.UnescapeString(filteredPage), `href="`+path+`"`) {
			t.Fatal("missing filtered navigation", view)
		}
		sub := request(path, "", "owner", 200).Body.String()
		if !strings.Contains(html.UnescapeString(sub), `href="`+gallery+`"`) {
			t.Fatal("lost gallery context returning from", view)
		}
	}
	if !strings.Contains(filteredPage, `data-share="`+strings.ReplaceAll(albumURL, "&", "&amp;")+`"`) {
		t.Fatal("gallery context leaked into sharing")
	}
	byCamera := request(albumURL+dayFilter+cameraFilter, "", "owner", 200).Body.String()
	if !strings.Contains(byCamera, "Apple iPhone 15 Pro (2)") || !strings.Contains(byCamera, "Unknown (1)") || !strings.Contains(byCamera, "2 matches") {
		t.Fatal("camera counts must cover the entire album")
	}
	unknown := request(albumURL+"&camera=unknown", "", "owner", 200).Body.String()
	if !strings.Contains(unknown, "1 match") || !strings.Contains(unknown, `data-key="`+signed.ID+`"`) || strings.Contains(unknown, `data-key="M-first"`) {
		t.Fatal("incorrect unknown camera filter")
	}
	noCameraMatches := request(albumURL+dayFilter+"&camera=unknown&view=timeline&after=20200102130005-M-second", "", "owner", 200).Body.String()
	if strings.Contains(noCameraMatches, `class="media-item"`) {
		t.Fatal("camera filter lost in timeline fragment")
	}
	filteredBatch := request(albumURL+dayFilter+cameraFilter+"&view=timeline&after=20200102130005-M-second", "", "owner", 200).Body.String()
	if strings.Count(filteredBatch, `class="media-item"`) != 1 || !strings.Contains(filteredBatch, `data-key="M-first"`) {
		t.Fatal("filter or cursor lost in timeline fragment")
	}
	emptyGallery := request(albumURL+"&kind=video", "", "owner", 200).Body.String()
	if !strings.Contains(emptyGallery, "No matching photos or videos.") || !strings.Contains(emptyGallery, "Clear filters") || strings.Contains(emptyGallery, `class="media-item"`) {
		t.Fatal("expected empty filtered album with clear action")
	}
	request(albumURL+"&start=2026-02-30", "", "owner", 400)
	request(albumURL, "action=edit-date&mode=reset&item=M-first&rev=2&item=M-second&rev=1", "owner", 409)
	gotDate, err := get[mediaItem](ctx, &a, al, first.SK)
	check(err)
	if gotDate.Captured != "" || gotDate.DisplayCapture() != "2020-01-02T13:00:05Z" {
		t.Fatal("partial date update", gotDate)
	}

	request(albumURL, "action=share-selection&item=M-first&item=M-first", "owner", 400)
	request(albumURL, "action=share-selection&item=M-first", "guest", 404)
	location := request(albumURL, "action=share-selection&item=M-second&item=M-first", "owner", 303).Header().Get("Location")
	subset, ok := strings.CutSuffix(location, "#share")
	if !ok || !strings.HasPrefix(subset, albumURL+"&set=") {
		t.Fatal("selection redirect")
	}
	googleLogin(t, &a, "ok", strings.TrimPrefix(subset, "/?"))
	request(subset, "", "guest", 404)
	// With no manual cover, the first selected image wins over gallery order.
	_, autoCode, _ := strings.Cut(subset, "&set=")
	autoSelection, err := get[sharingLink](ctx, &a, al, "H-"+autoCode)
	check(err)
	if autoSelection.CreatedAt != autoSelection.Expires-selectionLifetime {
		t.Fatal("missing selection creation time")
	}
	if autoSelection.Cover != second.SK {
		t.Fatal("wrong selection preview")
	}
	beforeCover := request(albumURL+"&view=links", "", "owner", 200).Body.String()
	if !strings.Contains(beforeCover, full+"?view=shared-cover") || strings.Contains(beforeCover, "Creation time unknown") {
		t.Fatal("missing full link preview or creation time")
	}
	public(full+"?view=shared-cover", 200)
	request(albumURL, "action=set-cover&item="+signed.ID, "owner", 303)
	public(full+"?view=shared-cover", 404)
	afterCover := request(albumURL+"&view=links", "", "owner", 200).Body.String()
	if strings.Contains(afterCover, full+"?view=shared-cover") || !strings.Contains(afterCover, "Public cover disabled") {
		t.Fatal("old public cover still shown in sharing links")
	}
	request(full, "", "owner", 303)
	if strings.Contains(public(full, 200).Body.String(), "og:image") {
		t.Fatal("old cover still published")
	}
	if prepare(albumURL) == full {
		t.Fatal("changed cover reused old link")
	}
	revokeFull := "action=revoke-link&code=" + code
	request(albumURL, revokeFull, "owner", 303)
	public(full, 404)
	request(full, "", "owner", 404)
	manual := prepare(albumURL)
	request(albumURL, "action=unset-cover&item=M-second", "owner", 409)
	public(manual+"?view=shared-cover", 200)
	request(albumURL, "action=unset-cover&inline=1&item="+signed.ID, "owner", 204)
	public(manual+"?view=shared-cover", 404)
	resetHTML := request(albumURL, "", "owner", 200).Body.String()
	if strings.Contains(resetHTML, `value="unset-cover"`) || strings.Contains(resetHTML, "<strong>Cover</strong>") {
		t.Fatal("manual cover still present")
	}
	payload, err := a.seal.Open(proof(resetHTML))
	check(err)
	if !strings.HasSuffix(string(payload), ":"+signed.ID) {
		t.Fatal("wrong automatic cover after reset")
	}
	if strings.Contains(request(subset, "", "owner", 200).Body.String(), "Public link preview") {
		t.Fatal("selection exposed a different cover")
	}
	request(albumURL, "action=set-cover&item="+signed.ID, "owner", 303)
	shared := prepare(albumURL)
	location = request(albumURL, "action=share-selection&item=M-second&item=M-first", "owner", 303).Header().Get("Location")
	subset = strings.TrimSuffix(location, "#share")
	selectedHTML := request(subset, "", "owner", 200).Body.String()
	fullAlbum := `class="back" href="` + strings.ReplaceAll(albumURL, "&", "&amp;") + `"`
	if !strings.Contains(selectedHTML, "This cover is outside the selection.") ||
		!strings.Contains(selectedHTML, "Showing only the 2 items shared from this album.") ||
		!strings.Contains(selectedHTML, fullAlbum) || strings.Count(selectedHTML, "View full album") != 1 {
		t.Fatal("missing selection context or original album link")
	}
	if strings.Contains(selectedHTML, "trip.jpg") || !strings.Contains(selectedHTML, "second.jpg") || strings.Index(selectedHTML, "first.jpg") < strings.Index(selectedHTML, "second.jpg") {
		t.Fatal("unexpected shared selection")
	}
	_, selectionToken, _ := strings.Cut(subset, "&set=")
	shortSelection := "/s/" + selectionToken
	zipSelection := request(subset+"&from=links", "action=zip&item=M-second&item=M-first", "owner", 303).Header().Get("Location")
	if !strings.HasPrefix(zipSelection, subset+"&from=links&export=Z-") || !strings.Contains(request(zipSelection, "", "owner", 200).Body.String(), "data-back-links") {
		t.Fatal("ZIP export lost the shared selection")
	}
	if !strings.Contains(selectedHTML, `data-share="`+shortSelection+`"`) {
		t.Fatal("missing selection short URL")
	}
	a.prefix = "/photos"
	landing := public(shortSelection, 200).Body.String()
	a.prefix = ""
	if strings.Contains(landing, "first.jpg") || strings.Contains(landing, "second.jpg") || !strings.Contains(landing, `property="og:image" content="https://family.example/photos/s/`) || !strings.Contains(landing, "Shared selection") {
		t.Fatal("invalid shared landing page")
	}
	public(shortSelection+"?view=shared-cover", 200)
	if dest := request(shortSelection, "", "owner", 303).Header().Get("Location"); dest != subset {
		t.Fatal(dest)
	}
	savedLink, err := get[sharingLink](ctx, &a, al, "H-"+selectionToken)
	check(err)
	if delta := savedLink.Expires - now(); delta < 14*86400-30 || delta > 14*86400 {
		t.Fatal("selection lifetime", delta)
	}
	linksHTML := request(albumURL+"&view=links", "", "owner", 200).Body.String()
	if !strings.Contains(linksHTML, strings.ReplaceAll(albumURL, "&", "&amp;")+"&amp;from=links") {
		t.Fatal("missing album preview from management")
	}
	previewHTML := request(albumURL+"&from=links", "", "owner", 200).Body.String()
	if !strings.Contains(previewHTML, "data-back-links") || strings.Contains(previewHTML, "Manage sharing links") ||
		!strings.Contains(previewHTML, `data-share="`+strings.ReplaceAll(albumURL, "&", "&amp;")+`"`) {
		t.Fatal("incorrect management return path or shared URL")
	}
	expiryMarkup := `This view expires on <time data-expiry datetime="` + savedLink.Expiry().Format("2006-01-02T15:04:05Z") + `">`
	if !strings.Contains(selectedHTML, expiryMarkup) || !strings.Contains(linksHTML, expiryMarkup) || strings.Contains(landing, "data-expiry") {
		t.Fatal("incorrect selection expiry display")
	}
	if !strings.Contains(linksHTML, a.origin+shortSelection) || !strings.Contains(linksHTML, "No expiry") || !strings.Contains(linksHTML, selectionToken) {
		t.Fatal("missing link")
	}
	autoSelection.Expires = now() - 1
	check(a.save(ctx, autoSelection))
	request(albumURL+"&set="+autoCode, "", "owner", 404)
	public("/s/"+autoCode, 404)
	public("/s/"+autoCode+"?view=shared-cover", 404)
	first, err = get[mediaItem](ctx, &a, al, first.SK)
	check(err)
	second, err = get[mediaItem](ctx, &a, al, second.SK)
	check(err)
	first.State = stateTrash
	second.remove = true
	check(a.save(ctx, first, second))
	if strings.Contains(request(subset, "", "owner", 200).Body.String(), "data-photo") {
		t.Fatal("removed items in selection")
	}
	if !strings.Contains(request(albumURL+"&view=links", "", "owner", 200).Body.String(), "2 items at creation") {
		t.Fatal("link management must report the original count after items disappear")
	}
	first, err = get[mediaItem](ctx, &a, al, first.SK)
	check(err)
	first.remove = true
	check(a.save(ctx, first))
	request(albumURL, "action=revoke-link&code="+selectionToken, "owner", 303)
	request(subset, "", "owner", 404)
	public(shortSelection, 404)
	public(shortSelection+"?view=shared-cover", 404)
	html := public(shared, 200).Body.String()
	if !strings.Contains(html, "og:image") || strings.Contains(html, "trip.jpg") || strings.Contains(html, "Summer") {
		t.Fatal("invalid public metadata")
	}
	imageURL := shared + "?view=shared-cover"
	if !bytes.HasPrefix(public(imageURL, 200).Body.Bytes(), []byte{0xff, 0xd8}) {
		t.Fatal("expected JPEG thumbnail")
	}
	request(albumURL, "action=set-cover&item="+signed.ID, "owner", 303)
	shared = prepare(albumURL)
	public(imageURL, 404)
	if !strings.Contains(request(albumURL, "", "owner", 200).Body.String(), "<strong>Cover</strong>") {
		t.Fatal("cover not marked")
	}
	request(albumURL+"&file="+signed.ID+"&view=original", "", "owner", 302)
	download := albumURL + "&file=" + signed.ID + "&view=download"
	request(download, "", "guest", 404)
	dest, err := request(download, "", "owner", 302).Result().Location()
	check(err)
	if dest.Query().Get("response-content-disposition") != "attachment; filename=trip.jpg" || dest.Query().Get("X-Amz-Signature") == "" {
		t.Fatal("expected signed original attachment")
	}
	request(albumURL+"&view=cover", "", "owner", 302)
	export := request(albumURL, "action=zip&item="+signed.ID, "owner", 303).Header().Get("Location")
	parsed, err := url.Parse(export)
	check(err)
	job := parsed.Query().Get("export")
	checkJob(export, "export", stateExport)
	run(al, job)
	if !strings.Contains(request(export+"&part=status", "", "owner", 200).Body.String(), `"available"`) {
		t.Fatal("ZIP did not finish")
	}
	if !strings.Contains(request(export, "", "owner", 200).Body.String(), "exports/") {
		t.Fatal("missing archive link")
	}
	src, err := obj.Get(ctx, "exports/"+job+".zip")
	check(err)
	zipBytes, err := io.ReadAll(src)
	src.Close()
	check(err)
	z, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	check(err)
	if len(z.File) != 1 || z.File[0].Name != "trip.jpg" {
		t.Fatal("unexpected ZIP contents")
	}
	testAutoArchive(t, &a, request, run, space, albumURL, m.Space, al)
	request(albumURL, "action=archive&archive-class=STANDARD", "owner", 400)
	for _, tc := range []struct{ param, class string }{
		{"&archive-class=GLACIER_IR", storage.ClassInstant},
		{"&archive-class=DEEP_ARCHIVE", storage.ClassDeepArchive},
		{"", storage.ClassGlacier},
	} {
		request(albumURL, "action=archive"+tc.param, "owner", 303)
		checkJob(albumURL, "archiving", stateArchiving)
		request(albumURL, "action=pin&inline=1", "owner", 403)
		request(albumURL, "action=set-cover&item="+signed.ID, "owner", 403)
		request(albumURL, "action=share-selection&item="+signed.ID, "owner", 403)
		request(export, "", "owner", 403)
		request(download, "", "owner", 403)
		run(u.Query().Get("space"), al)
		albumRow, err := get[album](ctx, &a, u.Query().Get("space"), al)
		check(err)
		archived, err := get[mediaItem](ctx, &a, al, signed.ID)
		check(err)
		request(albumURL, fmt.Sprintf("%s&item=%s&rev=%d", setDate, signed.ID, archived.Rev), "owner", 303)
		changed, err := get[mediaItem](ctx, &a, al, signed.ID)
		check(err)
		if changed.Captured != archived.Captured || changed.DateInput() != "2020-01-02 13:00:05" {
			t.Fatal(changed)
		}
		request(albumURL, fmt.Sprintf("action=edit-date&mode=reset&item=%s&rev=%d", signed.ID, changed.Rev), "owner", 303)
		unchangedAlbum, err := get[album](ctx, &a, m.Space, al)
		check(err)
		if unchangedAlbum.Rev != albumRow.Rev+2 || unchangedAlbum.UpdatedAt != albumRow.UpdatedAt || unchangedAlbum.LastMediaChangeAt != albumRow.LastMediaChangeAt {
			t.Fatal("changed album activity")
		}
		request(albumURL, "action=pin&inline=1", "owner", 204)
		if !strings.Contains(request(albumURL, "", "owner", 200).Body.String(), `value="unpin" role="switch" aria-checked="true"`) {
			t.Fatal("missing checked pin switch for archived album")
		}
		request(albumURL, "action=unpin&inline=1", "owner", 204)
		if albumRow.State != stateGlacier || albumRow.ArchiveClass != tc.class {
			t.Fatal(albumRow)
		}
		request(albumURL+"&view=trash", "action=empty-trash&confirm=1", "owner", 403)
		head, err := client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: &a.bucket, Key: aws.String(storage.OriginalKey(albumRow.Space, signed.ID))})
		check(err)
		if string(head.StorageClass) != tc.class {
			t.Fatalf("S3 class %s, want %s", head.StorageClass, tc.class)
		}
		request(albumURL+"&file="+signed.ID+"&view=preview", "", "owner", 302)
		request(albumURL+"&view=cover", "", "owner", 302)
		request(albumURL, "action=rename&name="+url.QueryEscape(albumRow.Name), "owner", 303)
		request(albumURL, "action=unset-cover&item="+signed.ID, "owner", 303)
		request(albumURL, "action=set-cover&item="+signed.ID, "owner", 303)
		shared := strings.TrimSuffix(request(albumURL, "action=share-selection&item="+signed.ID, "owner", 303).Header().Get("Location"), "#share")
		selection := request(shared, "", "owner", 200).Body.String()
		if !strings.Contains(selection, "Shared selection") || strings.Contains(selection, "data-save-current") != (tc.class == storage.ClassInstant) {
			t.Fatal("wrong access for archived selection", tc.class)
		}
		request(shared, "action=share-selection&item="+signed.ID, "owner", 403)
		request(shared, "action=unset-cover&item="+signed.ID, "owner", 403)
		status := 403
		if tc.class == storage.ClassInstant {
			status = 302
			request(albumURL, "action=trash&item="+signed.ID, "owner", 403)
			request(albumURL, "action=move&item="+signed.ID, "owner", 403)
			request(albumURL, "action=upload&name=blocked.jpg", "owner", 400)
			request(export, "", "owner", 200)
			zipURL := request(albumURL, "action=zip&item="+signed.ID, "owner", 303).Header().Get("Location")
			zipQuery, err := url.Parse(zipURL)
			check(err)
			run(al, zipQuery.Query().Get("export"))
			if !strings.Contains(request(zipURL, "", "owner", 200).Body.String(), "exports/") {
				t.Fatal("missing Instant export")
			}
		} else {
			request(albumURL, "action=zip&item="+signed.ID, "owner", 400)
		}
		request(albumURL+"&file="+signed.ID+"&view=original", "", "owner", status)
		request(download, "", "owner", status)
		request(albumURL, "action=restore", "owner", 303)
		checkJob(albumURL, "restoring", stateRestoring)
		request(albumURL, "action=pin&inline=1", "owner", 403)
		run(u.Query().Get("space"), al)
		albumRow, err = get[album](ctx, &a, u.Query().Get("space"), al)
		check(err)
		if albumRow.State == "restoring" {
			albumRow.Due = now() - 1
			check(a.save(ctx, albumRow))
			run(albumRow.PK, al)
		}
		albumRow, err = get[album](ctx, &a, u.Query().Get("space"), al)
		check(err)
		if albumRow.State != "hot" || albumRow.ArchiveClass != "" {
			t.Fatal(albumRow)
		}
	}
	target := request(space, "action=album&name=Winter", "owner", 303).Header().Get("Location")
	checkFirst := func(query, title string) {
		t.Helper()
		body := request(space+query, "", "owner", 200).Body.String()
		_, grid, ok := strings.Cut(body, `class="album-grid"`)
		first, _, _ := strings.Cut(grid, "</a>")
		if !ok || !strings.Contains(first, `<strong translate="no">`+title+"</strong>") {
			t.Errorf("expected %s first for %s", title, query)
		}
	}
	checkFirst("", "Summer")
	checkFirst("&sort=unknown", "Summer")
	checkFirst("&sort=updated", "Winter")
	checkFirst("&sort=captured", "Summer")
	checkFirst("&sort=captured-asc", "Summer")
	checkFirst("&sort=name", "Summer")
	request(albumURL, "action=rename&name=Summer2", "owner", 303)
	checkFirst("&sort=updated", "Summer2")
	checkFirst("&sort=oldest", "Winter")
	targetURL, err := url.Parse(target)
	check(err)
	to := targetURL.Query().Get("album")
	var many []item
	for i := range 49 {
		many = append(many, album{task: task{metadata: metadata{PK: m.Space, SK: fmt.Sprintf("A-zz%03d", i)}, State: stateHot, Space: m.Space}, Name: fmt.Sprintf("Extra %d", i)})
	}
	check(a.save(ctx, many...))
	request(target, "action=pin", "owner", 303)
	checkFirst("&sort=name", "Winter")
	checkFirst("&sort=captured", "Winter")
	request(target, "action=unpin", "owner", 303)
	checkFirst("&sort=updated", "Summer2")
	matches := request(space+"&view=albums&sort=name&q=WiNT", "", "owner", 200).Body.String()
	if strings.Count(matches, `class="album-card"`) != 1 || !strings.Contains(matches, ">Winter</strong>") || strings.Contains(matches, "<main") {
		t.Fatal("expected a matching album beyond the first page")
	}
	filtered := request(space+"&view=albums&sort=name&q=Extra", "", "owner", 200).Body.String()
	if !strings.Contains(filtered, `&amp;q=Extra&amp;after=`) || strings.Count(filtered, `class="album-card"`) != 48 {
		t.Fatal("missing search term in album pagination")
	}
	updatedPage := request(space+"&sort=updated", "", "owner", 200).Body.String()
	if !strings.Contains(updatedPage, `value="updated" selected`) || !strings.Contains(updatedPage, `&amp;sort=updated&amp;after=`) {
		t.Fatal("update order missing from sort menu or next page")
	}
	_, tail, ok := strings.Cut(updatedPage, `data-after="`)
	cursor, _, _ := strings.Cut(tail, `"`)
	if !ok || !strings.HasPrefix(cursor, "A-") || strings.Count(updatedPage, `class="album-card"`) != 48 {
		t.Fatal("missing first album batch")
	}
	more := request(space+"&sort=updated&view=albums&after="+cursor, "", "owner", 200).Body.String()
	if strings.Count(more, `class="album-card"`) != 3 || !strings.Contains(more, `data-after=""`) || strings.Contains(more, "<main") {
		t.Fatal("expected only the remaining three album cards")
	}
	if !strings.Contains(request(albumURL, "", "owner", 200).Body.String(), `value="`+to+`"`) {
		t.Fatal("missing move destination beyond page one")
	}
	request(albumURL, "action=move&item="+signed.ID+"&target="+to, "owner", 303)
	// An empty source has no move dialog. Keep another item available while
	// checking that the destination's invalidated date cache is refreshed.
	sourceItem := mediaItem{task: task{metadata: metadata{PK: al, SK: "M-sourceItem"}, State: stateReady, Space: m.Space}, Name: "sourceItem.jpg"}
	check(a.save(ctx, sourceItem))
	if !strings.Contains(request(albumURL, "", "owner", 200).Body.String(), `<span translate="no">Winter</span><span class="album-info">`+originalDates.Label("en")+`</span>`) {
		t.Fatal("move destination missing refreshed capture dates")
	}
	sourceItem, err = get[mediaItem](ctx, &a, al, sourceItem.SK)
	check(err)
	sourceItem.remove = true
	check(a.save(ctx, sourceItem))
	checkUsage(albumURL, 0, 0, 0)
	checkUsage(target, 1, 0, usage.Total())
	checkUsage(space+"&sort=name", 1, 0, usage.Total())
	// Moving an album to its own trash view does not change storage usage.
	request(target, "action=album-trash", "owner", 303)
	checkUsage(space+"&sort=name", 1, 0, usage.Total())
	bin := space + "&view=trash"
	if body := request(space+"&q=Winter", "", "owner", 200).Body.String(); strings.Contains(body, `data-key="`+to+`"`) || !strings.Contains(body, "data-space-trash") {
		t.Fatal("deleted album in search or missing trash shortcut")
	}
	for _, suffix := range []string{"", "&part=grid"} {
		body := request(bin+suffix, "", "owner", 200).Body.String()
		for _, marker := range []string{`data-key="` + to + `"`, "30 days left", "view=trash-cover", `value="album-undo"`, `data-title="Winter"`} {
			if !strings.Contains(body, marker) {
				t.Fatal("missing album trash marker", marker)
			}
		}
		if strings.Contains(body, `id="album-search"`) || strings.Contains(body, `value="empty-trash"`) {
			t.Fatal("unexpected album trash controls")
		}
	}
	request(target+"&view=cover", "", "owner", 404)
	request(target+"&view=trash-cover", "", "owner", 302)
	if got := request(target, "action=album-undo", "owner", 303).Header().Get("Location"); got != bin {
		t.Fatal("restore left trash", got)
	}
	request(target+"&view=trash-cover", "", "owner", 404)
	if !strings.Contains(request(bin, "", "owner", 200).Body.String(), "No deleted albums.") {
		t.Fatal("restored album still in trash")
	}
	checkFirst("", "Winter")
	if albumDates(al) != (captureDates{CountsReady: true}) || albumDates(to) != originalDates {
		t.Fatal("dates after move")
	}
	public(shared+"?view=shared-cover", 404)
	request(albumURL+"&file="+signed.ID+"&view=original", "", "owner", 404)
	request(target+"&file="+signed.ID+"&view=original", "", "owner", 302)
	request(albumURL+"&view=cover", "", "owner", 200)
	request(target, "action=set-cover&item="+signed.ID, "owner", 303)
	for _, action := range []string{"trash", "undo", "trash", "purge"} {
		request(target, "action="+action+"&item="+signed.ID, "owner", 303)
		checkUsage(target, 1, 0, usage.Total())
		checkUsage(space, 1, 0, usage.Total())
		if action == "undo" && albumDates(to) != originalDates {
			t.Fatal("dates after restore")
		}
		if action == "trash" {
			if albumDates(to) != (captureDates{CountsReady: true}) {
				t.Fatal("trashed media still contributes to album dates")
			}
			request(target+"&file="+signed.ID+"&view=thumb", "", "owner", 302)
			request(target+"&file="+signed.ID+"&view=preview", "", "owner", 403)
			request(target+"&file="+signed.ID+"&view=download", "", "owner", 403)
			request(target+"&view=cover", "", "owner", 200)
			if strings.Contains(request(target, "", "owner", 200).Body.String(), "trip.jpg") {
				t.Fatal("deleted photo in gallery")
			}
			trash := request(target+"&view=trash", "", "owner", 200).Body.String()
			if !strings.Contains(trash, "trip.jpg") || !strings.Contains(trash, `value="undo"`) {
				t.Fatal("missing recovery action")
			}
		}
	}
	run(to, signed.ID)
	checkUsage(target, 0, 0, 0)
	checkUsage(space, 0, 0, 0)
	m, err = get[mediaItem](ctx, &a, to, signed.ID)
	check(err)
	remaining, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: &a.bucket, Prefix: aws.String("spaces/" + m.Space + "/media/" + m.SK + "/")})
	check(err)
	if len(remaining.Contents) != 0 {
		t.Fatal("purge left media objects in S3")
	}
	if m.State != "deleted" {
		t.Fatal(m.State)
	}

	usage, err = get[spaceUsage](ctx, &a, u.Query().Get("space"), "usage")
	check(err)
	if usage.Size != 0 || usage.PreviewBytes != 0 {
		t.Fatal("usage after purge", usage)
	}
	// A full first page of links and lookups requires 96 deletes.
	var batch []item
	for range 49 {
		code := newCode()
		link := sharingLink{metadata: metadata{PK: to, SK: "H-" + code, Expires: now() + selectionLifetime}, Code: code}
		batch = append(batch, link, link.target(u.Query().Get("space")))
	}
	check(a.save(ctx, batch...))
	purgedShort := prepare(target)
	public(purgedShort+"?view=shared-cover", 404)
	request(target, "action=album-trash", "owner", 303)
	request(target, "", "owner", 404)
	request(target, "action=album-undo", "owner", 303)
	request(target, "", "owner", 200)
	request(target, "action=album-trash", "owner", 303)
	request(target, "action=album-purge&confirm=wrong", "owner", 403)
	request(target, "action=album-purge&confirm=Winter", "owner", 303)
	run(u.Query().Get("space"), to)
	gone, err := get[album](ctx, &a, u.Query().Get("space"), to)
	check(err)
	links, _, err := list[sharingLink](ctx, &a, to, "H-", "")
	check(err)
	if len(links) != 0 {
		t.Fatal("orphaned sharing links")
	}
	if _, err := loadItem[shortTarget](ctx, &a, "short", strings.TrimPrefix(purgedShort, "/s/")); err != missing {
		t.Fatal("orphaned short link", err)
	}
	if gone.State != "deleted" {
		t.Fatal(gone)
	}
	expired := exportJob{task: task{metadata: metadata{PK: al, SK: "Z-" + id(), Expires: now() - 1}, State: stateExport}}
	expired.schedule(0)
	check(a.save(ctx, expired))
	run(al, expired.SK)
	if _, err := get[exportJob](ctx, &a, al, expired.SK); err != missing {
		t.Fatal("expired export accessible")
	}
	retired, err := loadItem[exportJob](ctx, &a, al, expired.SK)
	check(err)
	if retired.Work != "" || retired.Due != 0 {
		t.Fatal("expired export still scheduled")
	}
	// Reuse an outdated album snapshot while a different client renames it.
	who, err := get[session](ctx, &a, "session", digest(owner))
	check(err)
	member, err := get[membership](ctx, &a, who.User, m.Space)
	check(err)
	stale, err := get[album](ctx, &a, m.Space, al)
	check(err)
	request(albumURL, "action=rename&name=Concurrent", "owner", 303)
	if err := a.save(ctx, checkRevision(stale), checkRevision(member)); !writeConflict(err) {
		t.Fatalf("expected revision conflict: %v", err)
	}
	req := httptest.NewRequest("POST", albumURL, strings.NewReader("size=32&mime=image/jpeg"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	check(a.upload(httptest.NewRecorder(), req, screen{Album: stale, Space: member, User: who}, "retry.jpg"))
	latest, err := get[album](ctx, &a, m.Space, al)
	check(err)
	unchanged, err := get[membership](ctx, &a, who.User, m.Space)
	check(err)
	if latest.Name != "Concurrent" || unchanged.Rev != member.Rev {
		t.Fatal("upload overwrote a concurrent change")
	}
	// Simulate a partial import and lost final commit. Replaying the cleanup
	// must be safe even if an object was never written.
	for _, attempts := range []int{0, maxAttempts - 1, maxAttempts} {
		bad := mediaItem{task: task{metadata: metadata{PK: al, SK: "M-" + id()}, Space: m.Space, State: stateUploading, Attempts: attempts}}
		bad.schedule(0)
		check(a.save(ctx, bad))
		keys := []string{"incoming/" + al + "/" + bad.SK, storage.OriginalKey(m.Space, bad.SK), storage.ThumbKey(m.Space, bad.SK)}
		for _, key := range keys {
			check(obj.Put(ctx, key, bytes.NewReader(data), "image/jpeg"))
		}
		more, err := runStep(ctx, &a, al, bad.SK, false, func(context.Context, *mediaItem) error {
			if attempts == 0 {
				return invalid
			}
			return context.DeadlineExceeded
		})
		check(err)
		if !more {
			t.Fatal("missing immediate cleanup")
		}
		pending, err := get[mediaItem](ctx, &a, al, bad.SK)
		check(err)
		if pending.State != statePurging || !pending.FailedImport || pending.Attempts != 0 || pending.Due > now() {
			t.Fatal(pending)
		}
		run(al, bad.SK)
		cleaned, err := get[mediaItem](ctx, &a, al, bad.SK)
		check(err)
		if cleaned.State != stateFailed || cleaned.Work != "" || cleaned.Accounted {
			t.Fatal(cleaned)
		}
		for _, key := range keys {
			out, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: &a.bucket, Prefix: &key})
			check(err)
			if len(out.Contents) != 0 {
				t.Fatal("failed import left", key)
			}
		}
	}
	// Simulate repeated hard timeouts and a final failed side effect.
	for _, attempts := range []int{maxAttempts, maxAttempts - 1} {
		stuck := mediaItem{task: task{metadata: metadata{PK: al, SK: "M-" + id()}, Space: u.Query().Get("space"), State: statePurging, Attempts: attempts}, Accounted: true, Size: 10}
		stuck.schedule(0)
		check(a.save(ctx, stuck))
		calls := 0
		step := func(_ context.Context, row *mediaItem) error {
			calls++
			row.Accounted = false
			return context.DeadlineExceeded
		}
		for range 2 {
			check(runTask(ctx, &a, al, stuck.SK, false, step))
		}
		failed, err := get[mediaItem](ctx, &a, al, stuck.SK)
		check(err)
		if calls != maxAttempts-attempts || failed.State != statePurgeFailed || failed.Work != "" || !failed.Accounted {
			t.Fatalf("failed lease: %+v calls=%d", failed, calls)
		}
	}

	// Exercise 64-bit POST policy bounds without sending a multi-GiB fixture.
	const startVideo = "action=upload&name=large.mp4&mime=video/mp4&size="
	request(albumURL, startVideo+"104857601", "owner", 400)
	a.maxUploadMiB = 4096
	if !strings.Contains(request(albumURL, "", "owner", 200).Body.String(), `data-limit-mib="4096"`) {
		t.Fatal("missing configured upload limit")
	}
	request(albumURL, startVideo+"4294967297", "owner", 400)
	out = request(albumURL, startVideo+"4294967296", "owner", 200)
	check(json.Unmarshal(out.Body.Bytes(), &signed))
	policy, err := base64.StdEncoding.DecodeString(signed.Fields["policy"])
	check(err)
	if !bytes.Contains(policy, []byte(`"content-length-range",4294967296,4294967296`)) {
		t.Fatal("missing 4 GiB POST bounds")
	}

	testLargeSelection(t, &a, request)
	t.Run("empty album trash", func(t *testing.T) {
		path := request(space, "action=album&name=Cleanup", "owner", 303).Header().Get("Location")
		cleanupURL, err := url.Parse(path)
		check(err)
		pk := cleanupURL.Query().Get("album")
		trash := path + "&view=trash"
		var rows []item
		for i := range 52 {
			m := mediaItem{task: task{metadata: metadata{PK: pk, SK: fmt.Sprintf("M-%02d", i)}, Space: u.Query().Get("space"), State: stateTrash}}
			if i < 2 {
				m.State = stateReady
			} else {
				m.schedule(86400)
			}
			rows = append(rows, m)
		}
		check(a.save(ctx, rows...))
		body := request(trash, "", "owner", 200).Body.String()
		rev := regexp.MustCompile(`name="confirm" value="([0-9]+)"`).FindStringSubmatch(body)
		if len(rev) != 2 || !strings.Contains(body, `rel="next"`) || !strings.Contains(body, "1 day left") {
			t.Fatal("expected confirmation for a paginated trash list")
		}
		if strings.Count(body, `class="media-item"`) != 48 || !strings.Contains(body, `data-after="M-04"`) {
			t.Fatal("expected 48 trash items and a cursor")
		}
		last := request(trash+"&after=M-04&part=grid", "", "owner", 200).Body.String()
		if strings.Count(last, `class="media-item"`) != 2 || !strings.Contains(last, `data-after=""`) || strings.Contains(last, "<main") {
			t.Fatal("expected only the last two trash items")
		}
		confirm := "action=empty-trash&confirm=" + rev[1]
		request(trash, "action=empty-trash", "owner", 409)
		request(trash, confirm, "owner", 303)
		request(trash+"&part=status", "", "owner", 202)
		request(trash, confirm, "owner", 409)
		if !strings.Contains(request(trash, "", "owner", 200).Body.String(), "Emptying trash") {
			t.Fatal("missing progress message")
		}
		request(path, "action=trash&item=M-01", "owner", 303)
		request(trash, "action=undo&item=M-02", "owner", 303)
		request(path, "action=trash&item=M-02", "owner", 303)
		run(pk, emptyTrashKey)
		job, err := get[trashJob](ctx, &a, pk, emptyTrashKey)
		check(err)
		if job.Work != "" || job.State != stateDeleted {
			t.Fatal(job)
		}
		for i := range 52 {
			m, err := get[mediaItem](ctx, &a, pk, fmt.Sprintf("M-%02d", i))
			check(err)
			want := stateDeleted
			if i == 0 {
				want = stateReady
			} else if i < 3 {
				want = stateTrash
			}
			if m.State != want || (want == stateDeleted && m.Work != "") {
				t.Fatalf("unexpected state for %s: %s", m.SK, m.State)
			}
		}
		run(pk, "M-03")
		deleted, err := get[mediaItem](ctx, &a, pk, "M-03")
		check(err)
		if deleted.State != stateDeleted {
			t.Fatal("replayed purge changed deleted item")
		}
		request(trash+"&part=status", "", "owner", 204)
		// More than eight old query pages of non-trash rows must not hide
		// the last two recoverable items or create a phantom next page.
		for batch := range 4 {
			var extra []item
			for i := range 96 {
				extra = append(extra, mediaItem{task: task{metadata: metadata{PK: pk, SK: fmt.Sprintf("M-z%d-%02d", batch, i)}, Space: m.Space, State: stateDeleted}})
			}
			check(a.save(ctx, extra...))
		}
		body = request(trash, "", "owner", 200).Body.String()
		if strings.Count(body, `class="media-item"`) != 2 || strings.Contains(body, `rel="next"`) {
			t.Fatal("incorrect trash page after cleanup")
		}
		for _, sk := range []string{"M-01", "M-02"} {
			request(trash, "action=undo&item="+sk, "owner", 303)
		}
		body = request(trash, "", "owner", 200).Body.String()
		if strings.Contains(body, `rel="next"`) || !strings.Contains(body, "No deleted items.") {
			t.Fatal("empty trash should not have a next page")
		}

		// Replay a page after one child scheduled a retry and another
		// exhausted its budget on a different query page.
		pending := mediaItem{task: task{metadata: metadata{PK: pk, SK: "M-zz"}, Space: m.Space, State: stateTrash}}
		failed := mediaItem{task: task{metadata: metadata{PK: pk, SK: "M-early"}, Space: m.Space, State: stateTrash}}
		check(a.save(ctx, pending, failed))
		start := func() trashJob {
			al, err := get[album](ctx, &a, m.Space, pk)
			check(err)
			request(trash, fmt.Sprintf("action=empty-trash&confirm=%d", al.Rev), "owner", 303)
			j, err := get[trashJob](ctx, &a, pk, emptyTrashKey)
			check(err)
			return j
		}
		job = start()
		pending.Rev++
		failed.Rev++
		pending.PurgeBatch, failed.PurgeBatch = job.ThroughRev, job.ThroughRev
		pending.State, failed.State = statePurging, statePurgeFailed
		pending.schedule(3600)
		check(a.save(ctx, pending, failed))
		run(pk, emptyTrashKey)
		if request(trash+"&part=status", "", "owner", 202).Header().Get("X-Job-State") != "retrying" {
			t.Fatal("reported completion before child retry")
		}
		pending.Rev++
		pending.schedule(0)
		check(a.save(ctx, pending))
		run(pk, pending.SK)
		job, err = get[trashJob](ctx, &a, pk, emptyTrashKey)
		check(err)
		job.schedule(0)
		check(a.save(ctx, job))
		run(pk, emptyTrashKey)
		if request(trash+"&part=status", "", "owner", 204).Header().Get("X-Job-State") != "partial" {
			t.Fatal("missed child failure")
		}
		start()
		run(pk, emptyTrashKey)
		if request(trash+"&part=status", "", "owner", 204).Header().Get("X-Job-State") != stateDeleted {
			t.Fatal("retry did not complete")
		}
	})
}

func TestUploadLimit(t *testing.T) {
	for _, raw := range []string{"-1", "0", "1.5", "4097", "invalid"} {
		if _, err := parseUploadLimit(raw); err == nil {
			t.Fatal(raw)
		}
	}
	for raw, want := range map[string]int64{"": 100, "1": 1, "4096": 4096} {
		n, err := parseUploadLimit(raw)
		if err != nil || n != want {
			t.Fatal(raw, n, err)
		}
		a := app{maxUploadMiB: n}
		size := want << 20
		if !a.validUploadSize(size) || a.validUploadSize(size+1) || a.validUploadSize(0) {
			t.Fatal(raw)
		}
		if err := a.ingest(t.Context(), &mediaItem{Size: size + 1}); err != invalid {
			t.Fatal(err)
		}
	}
}

func TestZIPNames(t *testing.T) {
	rows := []mediaItem{
		{Name: "旅行.夏.jpg", MIME: "image/jpeg"},
		{Name: "旅行.夏.jpg", MIME: "image/jpeg"},
		{Name: "旅行.夏 (1).jpg", MIME: "image/jpeg"},
		{Name: "旅行.夏.JPG", MIME: "image/jpeg"},
		{Name: "clip.mov", MIME: "video/quicktime"},
		{Name: "folder/clip.mov", MIME: "video/quicktime"},
		{Name: "clip.mov", MIME: "video/quicktime"},
		{Name: "clip.jpg", MIME: "image/jpeg"},
	}
	want := []string{"旅行.夏.jpg", "旅行.夏 (2).jpg", "旅行.夏 (1).jpg", "旅行.夏 (3).JPG", "clip.mov", "clip (1).mov", "clip (2).mov", "clip.jpg"}
	for i, name := range zipNames(rows) {
		if name != want[i] {
			t.Errorf("entry %d: got %q, want %q", i, name, want[i])
		}
	}
}
