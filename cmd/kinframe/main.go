// Package main is the kinframe entrypoint. The same binary runs as app or worker.
package main

import (
	"context"
	"database/sql"
	_ "embed"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/rim-buei/kinframe/internal/auth"
	"github.com/rim-buei/kinframe/internal/config"
	"github.com/rim-buei/kinframe/internal/db"
	"github.com/rim-buei/kinframe/internal/httpapi"
	"github.com/rim-buei/kinframe/internal/jobs"
	"github.com/rim-buei/kinframe/internal/storage"
)

//go:embed VERSION
var version string
var revision = "dev"

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	fs := flag.NewFlagSet(os.Args[0], flag.ExitOnError)
	if err := fs.Parse(os.Args[1:]); err != nil {
		return err
	}

	args := fs.Args()
	cmd := "app"
	if len(args) > 0 {
		cmd = args[0]
	}

	if len(args) > 1 || (cmd != "version" && cmd != "app" && cmd != "worker") {
		return fmt.Errorf("usage: kinframe [app|worker|version]")
	}
	if cmd == "version" {
		fmt.Printf("kinframe %s (%s) schema %d\n", strings.TrimSpace(version), revision, db.SchemaVersion)
		return nil
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	if cmd == "app" {
		if err := cfg.ValidateAuth(); err != nil {
			return fmt.Errorf("auth config: %w", err)
		}
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := cfg.PrepareData(); err != nil {
		return fmt.Errorf("prepare data: %w", err)
	}
	objects, backendLabel, err := storage.NewFromConfig(cfg)
	if err != nil {
		return fmt.Errorf("storage: %w", err)
	}

	var database *sql.DB
	if _, ok := objects.(*storage.S3Store); ok {
		database, err = db.OpenS3(cfg.DatabasePath, cfg.S3Bucket, cfg.S3Endpoint)
	} else {
		database, err = db.Open(cfg.DatabasePath)
	}
	if err != nil {
		return fmt.Errorf("db open: %w", err)
	}
	defer database.Close()

	switch cmd {
	case "app":
		sealer, err := auth.NewSealer(cfg.SessionSecret)
		if err != nil {
			return err
		}
		oidc, err := httpapi.BuildOIDC(ctx, cfg, logger)
		if err != nil {
			return fmt.Errorf("oidc: %w", err)
		}
		srv, err := httpapi.NewServer(cfg, database, logger, oidc, sealer, objects)
		if err != nil {
			return fmt.Errorf("server: %w", err)
		}
		logger.Info("starting app", "addr", cfg.HTTPAddr, "public_base_url", cfg.PublicBaseURL, "storage", backendLabel)
		return srv.ListenAndServe(ctx)
	case "worker":
		w := jobs.NewWorker(cfg, database, logger, objects)
		logger.Info("starting worker", "storage", backendLabel)
		return w.Run(ctx)
	default:
		return fmt.Errorf("unknown command %q (want app|worker|version)", cmd)
	}
}
