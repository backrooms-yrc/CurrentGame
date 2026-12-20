package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/backrooms-yrc/CurrentGame/server/internal/auth"
	"github.com/backrooms-yrc/CurrentGame/server/internal/config"
	"github.com/backrooms-yrc/CurrentGame/server/internal/photon"
	"github.com/backrooms-yrc/CurrentGame/server/internal/storage"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	cfg := config.Load()
	if gen := cfg.EnsureEphemeralSecrets(); len(gen) > 0 {
		slog.Warn("generated ephemeral secrets for dev", "vars", gen)
	}
	db, err := storage.Open(cfg.DBPath)
	if err != nil {
		slog.Error("open db failed", "err", err)
		os.Exit(1)
	}
	defer db.Close()

	authSvc := auth.NewService(cfg, db)
	_ = authSvc.SeedDemoGameIfConfigured(context.Background())

	mux := http.NewServeMux()
	auth.NewHandler(authSvc).RegisterRoutes(mux)
	photon.NewHandler(cfg, authSvc).RegisterRoutes(mux)

	srv := &http.Server{Addr: cfg.HTTPAddr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		slog.Info("cg-auth listening", "addr", cfg.HTTPAddr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			os.Exit(1)
		}
	}()
	<-ctx.Done()
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutCtx)
}
