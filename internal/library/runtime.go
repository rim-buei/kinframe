package library

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/aws/aws-lambda-go/lambda"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/awslabs/aws-lambda-go-api-proxy/httpadapter"
	"github.com/rim-buei/kinframe/internal/auth"

	"github.com/rim-buei/kinframe/internal/storage"
)

type app struct {
	maxUploadMiB                                   int64
	db                                             *dynamodb.Client
	queue                                          *sqs.Client
	objects                                        *storage.S3Store
	signer                                         *s3.PresignClient
	table, queueURL, bucket, origin, prefix, admin string
	oidc                                           auth.OIDCClient
	seal                                           *auth.Sealer
}

type loginSettings struct {
	ClientID      string `json:"client_id"`
	ClientSecret  string `json:"client_secret"`
	SessionSecret string `json:"session_secret"`
}

type secretReader interface {
	GetSecretValue(context.Context, *secretsmanager.GetSecretValueInput, ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error)
}

func loadLogin(ctx context.Context, client secretReader) (loginSettings, error) {
	var settings loginSettings
	arn := os.Getenv("LOGIN_SECRET_ARN")
	if arn == "" {
		return settings, errors.New("missing login secret ARN")
	}
	out, err := client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: &arn})
	if err != nil {
		return settings, err
	}
	if out.SecretString == nil || json.Unmarshal([]byte(*out.SecretString), &settings) != nil {
		return loginSettings{}, errors.New("invalid login secret JSON")
	}
	if len(settings.SessionSecret) < 32 || settings.ClientID == "" || settings.ClientSecret == "" {
		return loginSettings{}, errors.New("missing login configuration or short session key")
	}
	return settings, nil
}

const defaultUploadMiB = 100

func parseUploadLimit(raw string) (int64, error) {
	if raw == "" {
		return defaultUploadMiB, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 1 || n > 4096 {
		return 0, errors.New("MAX_UPLOAD_MIB must be an integer from 1 to 4096")
	}
	return n, nil
}

func (a *app) uploadLimitMiB() int64 {
	if a.maxUploadMiB == 0 {
		return defaultUploadMiB
	}
	return a.maxUploadMiB
}

func (a *app) validUploadSize(n int64) bool {
	return n > 0 && n <= a.uploadLimitMiB()<<20
}

// Start runs the configured Lambda handler.
func Start() {
	ctx := context.Background()
	c, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		log.Fatal(err)
	}
	client := s3.NewFromConfig(c)
	bucket := os.Getenv("BUCKET_NAME")
	if bucket == "" || os.Getenv("TABLE_NAME") == "" || os.Getenv("QUEUE_URL") == "" {
		log.Fatal("missing AWS resource configuration")
	}
	limit, err := parseUploadLimit(os.Getenv("MAX_UPLOAD_MIB"))
	if err != nil {
		log.Fatal(err)
	}
	a := &app{
		maxUploadMiB: limit,
		db:           dynamodb.NewFromConfig(c), queue: sqs.NewFromConfig(c),
		signer: s3.NewPresignClient(client), objects: storage.NewS3Store(client, bucket),
		bucket: bucket, table: os.Getenv("TABLE_NAME"), queueURL: os.Getenv("QUEUE_URL"),
		origin: os.Getenv("PUBLIC_BASE_URL"), admin: os.Getenv("ADMIN_EMAIL"),
	}
	if os.Getenv("MODE") == "worker" {
		lambda.Start(a.handleWork)
		return
	}
	settings, err := loadLogin(ctx, secretsmanager.NewFromConfig(c))
	if err != nil {
		log.Fatal(err)
	}
	if a.admin == "" || !strings.HasPrefix(a.origin, "https://") {
		log.Fatal("missing administrator or site URL")
	}
	base, err := url.Parse(a.origin)
	if err != nil || base.Host == "" {
		log.Fatal("invalid public URL")
	}
	a.prefix = strings.TrimSuffix(base.Path, "/")
	a.origin = "https://" + base.Host
	a.seal, err = auth.NewSealer(settings.SessionSecret)
	if err != nil {
		log.Fatal(err)
	}
	a.oidc, err = auth.NewOIDC(ctx, a.origin+a.prefix, settings.ClientID, settings.ClientSecret)
	if err != nil {
		log.Fatal(err)
	}
	lambda.Start(httpadapter.NewV2(a).ProxyWithContext)
}

func (a *app) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	// no-referrer can turn a same-origin form POST's Origin into "null".
	// Keep external redirects private without breaking the CSRF check.
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' https: blob:; media-src 'self' https:; connect-src 'self' https:; style-src 'self'; frame-ancestors 'none'; base-uri 'none'")
	var ui screen
	if r.Method != "GET" && (r.Method != "POST" || r.Header.Get("Origin") != a.origin) {
		a.writeError(w, r, ui, 403)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := a.route(w, r, &ui); err != nil {
		code := 500
		switch {
		case errors.Is(err, staleSelection), writeConflict(err):
			code = http.StatusConflict
		case errors.Is(err, missing):
			code = 404
		case errors.Is(err, denied):
			code = 403
		case errors.Is(err, invalid):
			code = 400
		default:
			log.Printf("request failed: %T", err)
		}
		a.writeError(w, r, ui, code)
	}
}

func (a *app) cookie(w http.ResponseWriter, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: a.cookieName(name), Value: value, MaxAge: age, Path: a.prefix + "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

// Invitations concatenate two UUIDs. Reject malformed tokens before
// carrying them through the OAuth redirect.
var inviteToken = regexp.MustCompile(`^([0-9a-f]{8}-([0-9a-f]{4}-){3}[0-9a-f]{12}){2}$`)

const uuidPattern = "[0-9a-f]{8}-([0-9a-f]{4}-){3}[0-9a-f]{12}"

var spaceID = regexp.MustCompile("^S-" + uuidPattern + "$")
var albumID = regexp.MustCompile("^A-" + uuidPattern + "$")

func sharedAlbumPath(r *http.Request) string {
	q := r.URL.Query()
	sp, al := q.Get("space"), q.Get("album")
	if q.Get("invite") != "" || !spaceID.MatchString(sp) || !albumID.MatchString(al) {
		return ""
	}
	path := "/?space=" + sp + "&album=" + al
	if q.Has("set") {
		if !shortCode.MatchString(q.Get("set")) {
			return ""
		}
		path += "&set=" + q.Get("set")
	}
	return path
}

func (a *app) login(w http.ResponseWriter, r *http.Request) error {
	st, err := auth.NewOIDCState(auth.ProviderGoogle, r.URL.Query().Get("invite"))
	if err != nil {
		return err
	}
	if st.ReturnTo != "" && !inviteToken.MatchString(st.ReturnTo) {
		return invalid
	}
	st.AlbumPath = sharedAlbumPath(r)
	if code := r.URL.Query().Get("short"); code != "" {
		if !shortCode.MatchString(code) || st.ReturnTo != "" {
			return invalid
		}
		st.AlbumPath = "/s/" + code
	}
	token, err := auth.SealState(a.seal, st)
	if err != nil {
		return err
	}
	dest, err := a.oidc.AuthCodeURL(st.Provider, token)
	if err != nil {
		return err
	}
	a.cookie(w, "__Host-state", token, 600)
	http.Redirect(w, r, dest, 302)
	return nil
}

func (a *app) callback(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	c, err := r.Cookie(a.cookieName("__Host-state"))
	if err != nil || c.Value != r.URL.Query().Get("state") {
		return denied
	}
	a.cookie(w, "__Host-state", "", -1)
	st, err := auth.OpenState(a.seal, c.Value, auth.ProviderGoogle)
	if err != nil {
		return denied
	}
	user, err := a.oidc.Exchange(ctx, st, r.URL.Query().Get("code"))
	if err != nil || user.ProviderSubject == "" {
		return denied
	}
	uid := "U-" + user.ProviderSubject
	if user.GoogleHosted && strings.EqualFold(user.Email, a.admin) {
		_, err := get[administrator](ctx, a, "instance", "owner")
		if errors.Is(err, missing) {
			if err = a.save(ctx, administrator{metadata: metadata{PK: "instance", SK: "owner"}, User: uid}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	admin, err := get[administrator](ctx, a, "instance", "owner")
	if err != nil && !errors.Is(err, missing) {
		return err
	}
	if admin.User != uid && st.ReturnTo == "" {
		rows, _, err := list[membership](ctx, a, uid, "S-", "")
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return denied
		}
	}
	if st.ReturnTo != "" {
		if inv, err := get[invitation](ctx, a, "invite", digest(st.ReturnTo)); err != nil || inv.State != stateOpen {
			return denied
		}
	}
	token := id() + id()
	if err = a.save(ctx, session{metadata: metadata{PK: "session", SK: digest(token), Expires: now() + 2592000}, User: uid, Name: user.Email}); err != nil {
		return err
	}
	a.cookie(w, "__Host-session", token, 2592000)
	dest := "/"
	if st.AlbumPath != "" {
		dest = st.AlbumPath
	}
	if st.ReturnTo != "" {
		dest = "/?invite=" + url.QueryEscape(st.ReturnTo)
	}
	http.Redirect(w, r, a.prefix+dest, 303)
	return nil
}

func (a *app) cookieName(name string) string {
	if a.prefix == "" {
		return name
	}
	return "__Secure-kinframe-" + strings.TrimPrefix(name, "__Host-")
}
