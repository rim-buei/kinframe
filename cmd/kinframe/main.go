// Package main is the kinframe entrypoint. The same binary runs as app or worker.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/rim-buei/kinframe/internal/auth"
	"github.com/rim-buei/kinframe/internal/config"
	"github.com/rim-buei/kinframe/internal/db"
	"github.com/rim-buei/kinframe/internal/httpapi"
	"github.com/rim-buei/kinframe/internal/jobs"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/storage"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	fs := flag.NewFlagSet(os.Args[0], flag.ExitOnError)
	cfgPath := fs.String("config", "", "optional path to config file (unused)")
	_ = cfgPath
	if err := fs.Parse(os.Args[1:]); err != nil {
		return err
	}

	args := fs.Args()
	cmd := "app"
	if len(args) > 0 {
		cmd = args[0]
	}

	if cmd == "version" {
		fmt.Println("kinframe 0.4.0-glacier")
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

	database, err := db.Open(cfg.DatabasePath)
	if err != nil {
		return fmt.Errorf("db open: %w", err)
	}
	defer database.Close()

	if err := db.Migrate(ctx, database); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	objects, backendLabel, err := storage.NewFromConfig(cfg)
	if err != nil {
		return fmt.Errorf("storage: %w", err)
	}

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
	case "backfill-exif", "backfill-orientation", "backfill-video":
		if _, ok := objects.(*storage.FSStore); !ok {
			return fmt.Errorf("%s requires filesystem storage", cmd)
		}
		store := media.NewStore(database, objects, cfg.MaxUploadBytes)
		backfill := store.BackfillCaptureTimes
		switch cmd {
		case "backfill-video":
			backfill = store.BackfillVideoFrames
		case "backfill-orientation":
			backfill = store.BackfillOrientation
		}
		updated, failed, err := backfill(ctx)
		logger.Info(cmd, "updated", updated, "failed", failed)
		if err != nil {
			return err
		}
		if failed > 0 {
			return fmt.Errorf("could not process %d originals", failed)
		}
		return nil
	case "worker":
		w := jobs.NewWorker(cfg, database, logger, objects)
		logger.Info("starting worker", "storage", backendLabel)
		return w.Run(ctx)
	default:
		return fmt.Errorf("unknown command %q (want app|worker|backfill-exif|backfill-orientation|backfill-video|version)", cmd)
	}
}
