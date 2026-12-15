package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/aws/aws-lambda-go/lambda"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/awslabs/aws-lambda-go-api-proxy/httpadapter"
	"github.com/rim-buei/kinframe/internal/auth"
	"github.com/rim-buei/kinframe/internal/config"
	"github.com/rim-buei/kinframe/internal/storage"
)

type app struct {
	db                                     *dynamodb.Client
	queue                                  *sqs.Client
	objects                                *storage.S3Store
	signer                                 *s3.PresignClient
	table, queueURL, bucket, origin, admin string
	oidc                                   auth.OIDCClient
	seal                                   *auth.Sealer
}

type loginSettings struct {
	ClientID      string `json:"client_id"`
	ClientSecret  string `json:"client_secret"`
	SessionSecret string `json:"session_secret"`
}

type secretReader interface {
	GetSecretValue(context.Context, *secretsmanager.GetSecretValueInput, ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error)
}

// Terraform passes an ARN. SAM resolves the three environment variables itself.
func loadLogin(ctx context.Context, client secretReader) (loginSettings, error) {
	var settings loginSettings
	if arn := os.Getenv("LOGIN_SECRET_ARN"); arn != "" {
		out, err := client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: &arn})
		if err != nil {
			return settings, err
		}
		if out.SecretString == nil || json.Unmarshal([]byte(*out.SecretString), &settings) != nil {
			return loginSettings{}, errors.New("invalid login secret JSON")
		}
	} else {
		settings = loginSettings{ClientID: os.Getenv("GOOGLE_CLIENT_ID"), ClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"), SessionSecret: os.Getenv("SESSION_SECRET")}
	}
	if len(settings.SessionSecret) < 32 || settings.ClientID == "" || settings.ClientSecret == "" {
		return loginSettings{}, errors.New("missing login configuration or short session key")
	}
	return settings, nil
}

func main() {
	ctx := context.Background()
	c, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		log.Fatal(err)
	}
	a := &app{db: dynamodb.NewFromConfig(c), queue: sqs.NewFromConfig(c), signer: s3.NewPresignClient(s3.NewFromConfig(c)), table: os.Getenv("TABLE_NAME"), queueURL: os.Getenv("QUEUE_URL"), bucket: os.Getenv("BUCKET_NAME"), origin: os.Getenv("PUBLIC_BASE_URL"), admin: os.Getenv("ADMIN_EMAIL")}
	a.objects, err = storage.NewS3Store(ctx, config.Config{S3Bucket: a.bucket, S3Region: c.Region})
	if err != nil {
		log.Fatal(err)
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
	a.seal, err = auth.NewSealer(settings.SessionSecret)
	if err != nil {
		log.Fatal(err)
	}
	a.oidc, err = auth.NewOIDC(ctx, config.Config{PublicBaseURL: a.origin, GoogleClientID: settings.ClientID, GoogleClientSecret: settings.ClientSecret})
	if err != nil {
		log.Fatal(err)
	}
	lambda.Start(httpadapter.NewV2(a).ProxyWithContext)
}

func (a *app) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' https:; media-src 'self' https:; connect-src 'self' https:; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	if r.Method != "GET" && (r.Method != "POST" || r.Header.Get("Origin") != a.origin) {
		http.Error(w, "Forbidden", 403)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16384)
	if err := a.route(w, r); err != nil {
		code := 500
		switch {
		case errors.Is(err, missing):
			code = 404
		case errors.Is(err, denied):
			code = 403
		case errors.Is(err, invalid):
			code = 400
		default:
			log.Printf("request failed: %T", err)
		}
		http.Error(w, http.StatusText(code), code)
	}
}
func cookie(w http.ResponseWriter, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, MaxAge: age, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}
func (a *app) login(w http.ResponseWriter, r *http.Request) error {
	st, err := auth.NewOIDCState(auth.ProviderGoogle, r.URL.Query().Get("invite"))
	if err != nil {
		return err
	}
	if len(st.ReturnTo) > 64 {
		return invalid
	}
	token, err := auth.SealState(a.seal, st)
	if err != nil {
		return err
	}
	dest, err := a.oidc.AuthCodeURL(st.Provider, token)
	if err != nil {
		return err
	}
	cookie(w, "__Host-state", token, 600)
	http.Redirect(w, r, dest, 302)
	return nil
}
func (a *app) callback(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	c, err := r.Cookie("__Host-state")
	if err != nil || c.Value != r.URL.Query().Get("state") {
		return denied
	}
	cookie(w, "__Host-state", "", -1)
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
		_, err := a.get(ctx, "instance", "owner")
		if errors.Is(err, missing) {
			if err = a.save(ctx, record{PK: "instance", SK: "owner", User: uid}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	admin, err := a.get(ctx, "instance", "owner")
	if err != nil && !errors.Is(err, missing) {
		return err
	}
	if admin.User != uid && st.ReturnTo == "" {
		rows, _, err := a.list(ctx, uid, "S-", "")
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return denied
		}
	}
	if st.ReturnTo != "" {
		if inv, err := a.get(ctx, "invite", digest(st.ReturnTo)); err != nil || inv.State != "open" {
			return denied
		}
	}
	token := id() + id()
	if err = a.save(ctx, record{PK: "session", SK: digest(token), User: uid, Name: user.Email, Expires: now() + 2592000}); err != nil {
		return err
	}
	cookie(w, "__Host-session", token, 2592000)
	dest := "/"
	if st.ReturnTo != "" {
		dest = "/?invite=" + url.QueryEscape(st.ReturnTo)
	}
	http.Redirect(w, r, dest, 303)
	return nil
}
