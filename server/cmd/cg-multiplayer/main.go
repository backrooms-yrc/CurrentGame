package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/backrooms-yrc/CurrentGame/server/internal/config"
	"github.com/backrooms-yrc/CurrentGame/server/internal/multiplayer"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	cfg := config.Load()
	if cfg.InternalKey == "" {
		slog.Error("CG_INTERNAL_KEY is required for standalone cg-multiplayer")
		os.Exit(1)
	}
	verifier := multiplayer.NewHTTPIntrospectVerifier(cfg.AuthServiceURL, cfg.InternalKey)
	hub := multiplayer.NewHub(cfg, verifier, nil)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok"}`))
	})
	multiplayer.NewWSServer(hub).RegisterRoutes(mux)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if cfg.KCPAddr != "" {
		go func() { _ = multiplayer.NewKCPServer(hub, cfg.KCPAddr).ListenAndServe(ctx) }()
	}
	srv := &http.Server{Addr: cfg.HTTPAddr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		slog.Info("cg-multiplayer listening", "addr", cfg.HTTPAddr, "auth_url", cfg.AuthServiceURL)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			os.Exit(1)
		}
	}()
	<-ctx.Done()
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutCtx)
}
