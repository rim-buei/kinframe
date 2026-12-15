// Package httpapi provides the chi HTTP surface for the app process.
package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"html/template"

	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/rim-buei/kinframe/internal/auth"
	"github.com/rim-buei/kinframe/internal/config"
	"github.com/rim-buei/kinframe/internal/jobs"
	"github.com/rim-buei/kinframe/internal/library"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/space"
	"github.com/rim-buei/kinframe/internal/storage"
)

// Server is the HTTP app.
type Server struct {
	basePath  string
	pages     *template.Template
	usesS3    bool
	freeBytes func() (int64, error)
	chunks    chunkStore
	cfg       config.Config
	db        *sql.DB
	logger    *slog.Logger
	http      *http.Server
	sealer    *auth.Sealer
	sessions  *auth.SessionManager
	oidc      auth.OIDCClient
	library   library.Service
	jobs      *jobs.Queue
}

// NewServer builds a chi router with health, auth, spaces, albums, and media routes.
func NewServer(cfg config.Config, db *sql.DB, logger *slog.Logger, oidc auth.OIDCClient, sealer *auth.Sealer, objects storage.ObjectStore) (*Server, error) {
	s := &Server{
		cfg: cfg, basePath: cfg.BasePath(), pages: parsePages(cfg.BasePath()),
		db:      db,
		logger:  logger,
		oidc:    oidc,
		sealer:  sealer,
		library: library.Service{Spaces: space.NewStore(db), Media: media.NewStore(db, objects, cfg.MaxUploadBytes)},
		jobs:    jobs.NewQueue(db),
	}
	s.library.Media.Location = cfg.Location
	s.library.Media.Disk = &storage.DiskBudget{Minimum: cfg.MinFreeBytes}
	_, s.usesS3 = objects.(*storage.S3Store)
	if fs, ok := objects.(*storage.FSStore); ok {
		s.freeBytes = fs.FreeBytes
	}
	if sealer != nil {
		s.sessions = auth.NewSessionManager(db, sealer, cfg.SessionTTL, cfg.CookieSecure(), s.basePath)
	}

	if cfg.UploadsDir != "" {
		if err := s.chunks.load(cfg.UploadsDir); err != nil {
			return nil, err
		}
	}
	root := chi.NewRouter()
	root.Use(middleware.RequestID)
	root.Use(middleware.Recoverer)
	root.Use(privateResponses)
	limits := &requestLimits{trustCaddy: cfg.TrustCaddy}
	root.Use(limits.handler)
	root.Use(http.NewCrossOriginProtection().Handler)
	standard := middleware.Timeout(2 * time.Minute)
	if s.sessions != nil {
		root.Use(auth.Middleware(s.sessions))
	}

	r := root.With(standard)
	r.Get("/healthz", s.handleHealthz)

	r.Get("/", s.handleSpacesHome)
	r.Post("/spaces", s.handleSpacesHome)
	r.Post("/spaces/{spaceID}/delete", s.handleSpaceDelete)
	r.Post("/spaces/{spaceID}/restore", s.handleSpaceRestore)
	r.Post("/spaces/{spaceID}/purge", s.handleSpacePurge)
	r.Get("/spaces/{spaceID}", s.handleSpacePage)
	r.Get("/spaces/{spaceID}/storage", s.handleStorage)
	r.Get("/spaces/{spaceID}/trash", s.handleTrash)
	r.Post("/spaces/{spaceID}/trash/albums/{albumID}/purge", s.handleTrashPurge)
	r.Post("/spaces/{spaceID}/trash/media/purge", s.handleTrashPurge)
	r.Get("/spaces/{spaceID}/trash/media/{mediaID}/thumb", s.handleTrashThumb)
	r.Post("/spaces/{spaceID}/trash/albums/{albumID}/restore", s.handleTrashRestore)
	r.Post("/spaces/{spaceID}/trash/media/restore", s.handleTrashRestore)
	r.Post("/spaces/{spaceID}/invites", s.handleSpaceCreateInviteForm)
	r.Post("/spaces/{spaceID}/invites/{inviteID}/revoke", s.handleSpaceRevokeInviteForm)
	r.Post("/spaces/{spaceID}/albums", s.handleSpaceCreateAlbumForm)

	r.Get("/albums/{albumID}", s.handleAlbumPage)
	root.With(middleware.Timeout(30*time.Minute)).Post("/albums/{albumID}/download", s.handleAlbumDownload)
	r.Post("/albums/{albumID}/selection", s.handleSelection)
	r.Post("/albums/{albumID}/edit", s.handleAlbumEditForm)
	r.Post("/albums/{albumID}/cover", s.handleCoverForm)
	root.With(uploadTimeout).Post("/albums/{albumID}/upload", s.handleAlbumUploadForm)
	r.Post("/albums/{albumID}/media/{mediaID}/delete", s.handleAlbumDeleteMediaForm)
	r.Post("/albums/{albumID}/delete", s.handleAlbumDeleteForm)
	r.Post("/albums/{albumID}/archive", s.albumJobForm(s.jobs.EnqueueArchive, "Archive queued"))
	r.Post("/albums/{albumID}/restore", s.albumJobForm(s.jobs.EnqueueRestore, "Restore queued"))

	r.Get("/invite/{token}", s.handleInvitePage)
	r.Post("/invite/{token}/accept", s.handleInviteAcceptForm)

	r.Get("/login", s.handleLoginPage)
	r.Get("/auth/login/{provider}", s.handleAuthStart)
	r.Get("/auth/callback/{provider}", s.handleAuthCallback)
	r.Post("/auth/logout", s.handleLogout)

	r.Get("/themes/{themeID}/static/*", s.handleThemeStatic)

	root.Route("/api/v1", func(api chi.Router) {
		r := api.With(standard)
		r.Get("/", s.handleAPIRoot)
		r.Get("/me", s.handleMe)

		r.Get("/spaces", s.handleListSpaces)
		r.Post("/spaces", s.handleCreateSpace)
		r.Get("/spaces/{spaceID}", s.handleGetSpace)
		r.Patch("/spaces/{spaceID}", s.handleUpdateSpace)
		r.Delete("/spaces/{spaceID}", s.handleDeleteSpace)

		r.Get("/spaces/{spaceID}/members", s.handleListMembers)
		r.Patch("/spaces/{spaceID}/members/{accountID}", s.handleUpdateMember)
		r.Delete("/spaces/{spaceID}/members/{accountID}", s.handleRemoveMember)

		r.Get("/spaces/{spaceID}/invites", s.handleListInvites)
		r.Post("/spaces/{spaceID}/invites", s.handleCreateInvite)
		r.Delete("/spaces/{spaceID}/invites/{inviteID}", s.handleRevokeInvite)

		r.Post("/invites/accept", s.handleAcceptInviteAPI)

		r.Get("/spaces/{spaceID}/albums", s.handleListAlbums)
		r.Post("/spaces/{spaceID}/albums", s.handleCreateAlbum)
		r.Get("/albums/{albumID}", s.handleGetAlbum)
		r.Patch("/albums/{albumID}", s.handleUpdateAlbum)
		r.Delete("/albums/{albumID}", s.handleDeleteAlbum)
		r.Get("/albums/{albumID}/media", s.handleListMedia)
		r.Get("/albums/{albumID}/media/chunks/{key}", s.handleChunk)
		r.Delete("/albums/{albumID}/media/chunks/{key}", s.handleChunk)
		api.With(uploadTimeout).Put("/albums/{albumID}/media/chunks/{key}", s.handleChunk)
		api.With(uploadTimeout).Post("/albums/{albumID}/media", s.handleUploadMedia)
		r.Post("/albums/{albumID}/archive", s.albumJobAPI(s.jobs.EnqueueArchive))
		r.Post("/albums/{albumID}/restore", s.albumJobAPI(s.jobs.EnqueueRestore))
		r.Delete("/media/{mediaID}", s.handleDeleteMedia)
		r.Get("/media/{mediaID}/file", s.handleMediaFile)
		r.Post("/media/{mediaID}/compatible", s.handleCompatibleVideo)
		r.Get("/jobs/{jobID}", s.handleGetJob)
	})

	s.http = &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           s.mount(root),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	return s, nil
}

// ListenAndServe starts the HTTP server until ctx is cancelled.
func (s *Server) ListenAndServe(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() {
		errCh <- s.http.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return s.http.Shutdown(shutdownCtx)
	case err := <-errCh:
		if err == http.ErrServerClosed {
			return nil
		}
		return err
	}
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if err := s.db.PingContext(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"status": "unhealthy",
			"error":  "database unreachable",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleAPIRoot(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"name":    "kinframe",
		"version": "0.4.0-glacier",
		"auth": map[string]bool{
			"google": s.oidc != nil && s.oidc.Configured(auth.ProviderGoogle),
			"dev":    s.oidc != nil && s.oidc.Configured(auth.ProviderDev),
		},
	})
}

func (s *Server) handleThemeStatic(w http.ResponseWriter, r *http.Request) {
	themeID := chi.URLParam(r, "themeID")
	name := chi.URLParam(r, "*")
	if themeID == "" || themeID == "." || strings.ContainsAny(themeID, "/\\") || strings.Contains(themeID, "..") || !filepath.IsLocal(name) {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(filepath.Join(s.cfg.ThemesDir, themeID, "static"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	file, err := root.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, name, info.ModTime(), file)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// BuildOIDC constructs the OIDC client (real and/or fake) for the app process.
func BuildOIDC(ctx context.Context, cfg config.Config, logger *slog.Logger) (auth.OIDCClient, error) {
	real, err := auth.NewOIDC(ctx, cfg)
	if err != nil {
		if !cfg.DevFakeOIDC {
			return nil, err
		}
		logger.Warn("OIDC discovery failed; continuing with DEV_FAKE_OIDC only", "err", err)
		real = &auth.RealOIDC{}
	}
	if cfg.DevFakeOIDC {
		logger.Warn("DEV_FAKE_OIDC enabled — local smoke IdP only; disable in production")
		return auth.NewFakeOIDC(cfg, real), nil
	}
	return real, nil
}

// Keep routing, access checks and request limits relative to the application.
func (s *Server) mount(root http.Handler) http.Handler {
	if s.basePath == "" {
		return root
	}
	mounted := http.StripPrefix(s.basePath, root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/healthz":
			root.ServeHTTP(w, r)
		case r.URL.Path == s.basePath:
			u := *r.URL
			u.Path += "/"
			http.Redirect(w, r, u.RequestURI(), http.StatusPermanentRedirect)
		case strings.HasPrefix(r.URL.Path, s.basePath+"/"):
			mounted.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	})
}

func (s *Server) redirect(w http.ResponseWriter, r *http.Request, dest string, status int) {
	http.Redirect(w, r, s.basePath+dest, status)
}
