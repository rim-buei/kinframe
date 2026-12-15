package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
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
	"github.com/rim-buei/kinframe/internal/config"
	"github.com/rim-buei/kinframe/internal/storage"
	"github.com/rim-buei/kinframe/internal/testutil"
)

func TestCloudWorkflow(t *testing.T) {
	endpoint := os.Getenv("MOTO_URL")
	if !strings.HasPrefix(endpoint, "http://127.0.0.1:") {
		t.Skip("run scripts/test_cloud.py")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	cfg := aws.Config{Region: "us-east-1", BaseEndpoint: &endpoint, Credentials: credentials.NewStaticCredentialsProvider("test", "test", "")}
	obj, err := storage.NewS3Store(ctx, config.Config{S3Region: cfg.Region, S3Endpoint: endpoint, S3Bucket: "family", S3AccessKeyID: "test", S3SecretAccessKey: "test"})
	check(err)
	a := app{db: dynamodb.NewFromConfig(cfg), objects: obj, signer: s3.NewPresignClient(s3.NewFromConfig(cfg, func(o *s3.Options) { o.UsePathStyle = true })), queue: sqs.NewFromConfig(cfg), queueURL: os.Getenv("MOTO_QUEUE"), table: "library", bucket: "family", origin: "https://family.example"}
	check(a.save(ctx, record{PK: "instance", SK: "owner", User: "U-owner"}, record{PK: "session", SK: digest("owner"), User: "U-owner"}, record{PK: "session", SK: digest("guest"), User: "U-guest"}))
	request := func(path, body, who string, status int) *httptest.ResponseRecorder {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Origin", a.origin)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "__Host-session", Value: who})
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s got %d: %.200s", path, w.Code, w.Body.String())
		}
		return w
	}
	space := request("/", "action=space&name=Family", "owner", 303).Header().Get("Location")
	album := request(space, "action=album&name=Summer", "owner", 303).Header().Get("Location")
	request(album, "", "guest", 404)
	invitation := request(space, "action=invite&role=viewer", "owner", 200)
	token := regexp.MustCompile("invite=([0-9a-f-]{72})").FindStringSubmatch(invitation.Body.String())
	if len(token) != 2 {
		t.Fatal("missing invitation")
	}
	request("/?invite="+token[1], "action=accept", "guest", 303)
	request("/?invite="+token[1], "action=accept", "guest", 404)
	request(album, "", "guest", 200)
	request(album, "action=archive", "guest", 403)
	request(space, "action=membership&user=U-guest&role=remove", "owner", 303)
	request(album, "", "guest", 404)
	data := testutil.JPEG(t)
	out := request(album, fmt.Sprintf("action=upload&name=trip.jpg&mime=image/jpeg&size=%d", len(data)), "owner", 200)
	var signed struct {
		URL, ID string
		Fields  map[string]string
	}
	check(json.Unmarshal(out.Body.Bytes(), &signed))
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
	u, err := url.Parse(album)
	check(err)
	run := func(pk, sk string) {
		event := events.SQSEvent{Records: []events.SQSMessage{{Body: pk + "/" + sk}}}
		check(a.handleWork(ctx, event))
		check(a.handleWork(ctx, event))
	}
	al := u.Query().Get("album")
	upload := events.SQSEvent{Records: []events.SQSMessage{{Body: fmt.Sprintf("%q", signed.Fields["key"])}}}
	check(a.handleWork(ctx, upload))
	check(a.handleWork(ctx, upload))
	m, err := a.get(ctx, al, signed.ID)
	check(err)
	usage, err := a.get(ctx, u.Query().Get("space"), "usage")
	check(err)
	if usage.Size != int64(len(data)) || usage.PreviewBytes == 0 {
		t.Fatal("usage after duplicate import", usage)
	}
	if m.State != "ready" || len(m.SHA256) != 64 {
		t.Fatal(m)
	}
	if !strings.Contains(request(album, "", "owner", 200).Body.String(), signed.ID) {
		t.Fatal("missing thumbnail")
	}
	request(album+"&file="+signed.ID+"&view=original", "", "owner", 302)
	export := request(album, "action=zip&item="+signed.ID, "owner", 303).Header().Get("Location")
	parsed, err := url.Parse(export)
	check(err)
	job := parsed.Query().Get("export")
	run(al, job)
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
	if len(z.File) != 1 || z.File[0].Name != "001-trip.jpg" {
		t.Fatal("unexpected ZIP contents")
	}
	request(album, "action=archive", "owner", 303)
	request(export, "", "owner", 403)
	run(u.Query().Get("space"), al)
	request(album+"&file="+signed.ID+"&view=original", "", "owner", 403)
	request(album+"&file="+signed.ID+"&view=preview", "", "owner", 302)
	albumRow, err := a.get(ctx, u.Query().Get("space"), al)
	check(err)
	if albumRow.State != "glacier" {
		t.Fatal(albumRow)
	}

	request(album, "action=restore", "owner", 303)
	run(u.Query().Get("space"), al)
	albumRow, err = a.get(ctx, u.Query().Get("space"), al)
	check(err)
	if albumRow.State == "restoring" {
		albumRow.Due = now() - 1
		check(a.save(ctx, albumRow))
		run(albumRow.PK, al)
	}
	albumRow, err = a.get(ctx, u.Query().Get("space"), al)
	check(err)
	if albumRow.State != "hot" {
		t.Fatal(albumRow)
	}
	target := request(space, "action=album&name=Winter", "owner", 303).Header().Get("Location")
	targetURL, err := url.Parse(target)
	check(err)
	to := targetURL.Query().Get("album")
	request(album, "action=move&item="+signed.ID+"&target="+to, "owner", 303)
	request(album+"&file="+signed.ID+"&view=original", "", "owner", 404)
	request(target+"&file="+signed.ID+"&view=original", "", "owner", 302)
	for _, action := range []string{"trash", "undo", "trash", "purge"} {
		request(target, "action="+action+"&item="+signed.ID, "owner", 303)
	}
	run(to, signed.ID)
	m, err = a.get(ctx, to, signed.ID)
	check(err)
	if m.State != "deleted" {
		t.Fatal(m.State)
	}

	usage, err = a.get(ctx, u.Query().Get("space"), "usage")
	check(err)
	if usage.Size != 0 || usage.PreviewBytes != 0 {
		t.Fatal("usage after purge", usage)
	}
	request(target, "action=album-trash", "owner", 303)
	request(target, "", "owner", 404)
	request(target, "action=album-undo", "owner", 303)
	request(target, "", "owner", 200)
	request(target, "action=album-trash", "owner", 303)
	request(target, "action=album-purge&confirm=wrong", "owner", 403)
	request(target, "action=album-purge&confirm=Winter", "owner", 303)
	run(u.Query().Get("space"), to)
	gone, err := a.get(ctx, u.Query().Get("space"), to)
	check(err)
	if gone.State != "deleted" {
		t.Fatal(gone)
	}
}
