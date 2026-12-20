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
	"github.com/backrooms-yrc/CurrentGame/server/internal/multiplayer"
	"github.com/backrooms-yrc/CurrentGame/server/internal/photon"
	"github.com/backrooms-yrc/CurrentGame/server/internal/storage"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg := config.Load()
	if gen := cfg.EnsureEphemeralSecrets(); len(gen) > 0 {
		slog.Warn("generated ephemeral secrets for dev; configure env vars for production", "vars", gen)
	}

	db, err := storage.Open(cfg.DBPath)
	if err != nil {
		slog.Error("failed to open sqlite db", "path", cfg.DBPath, "err", err)
		os.Exit(1)
	}
	defer db.Close()

	authSvc := auth.NewService(cfg, db)
	if err := authSvc.SeedDemoGameIfConfigured(context.Background()); err != nil {
		slog.Error("failed to seed demo game", "err", err)
		os.Exit(1)
	}

	// Even in single-binary mode, multiplayer strictly introspects tokens through Auth.
	verifier := &multiplayer.DirectIntrospectVerifier{Svc: authSvc}
	hub := multiplayer.NewHub(cfg, verifier, authSvc.RPC())
	authSvc.SetKickFunc(hub.ForceKickByUID)

	mux := http.NewServeMux()
	auth.NewHandler(authSvc).RegisterRoutes(mux)
	photon.NewHandler(cfg, authSvc).RegisterRoutes(mux)
	multiplayer.NewWSServer(hub).RegisterRoutes(mux)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if cfg.KCPAddr != "" {
		kcpSrv := multiplayer.NewKCPServer(hub, cfg.KCPAddr)
		go func() {
			if err := kcpSrv.ListenAndServe(ctx); err != nil {
				slog.Error("kcp server failed", "err", err)
			}
		}()
	}

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           withCORSAndLog(cfg.AllowedOrigins, mux),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		slog.Info("cg-server listening", "http_addr", cfg.HTTPAddr, "kcp_addr", cfg.KCPAddr, "hmac_mode", cfg.HMACMode)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("http server error", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	slog.Info("shutting down cg-server")
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutCtx)
}

func withCORSAndLog(allowed []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			for _, a := range allowed {
				if a == "*" || a == origin {
					w.Header().Set("Access-Control-Allow-Origin", a)
					w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-CG-Game-Id, X-CG-Timestamp, X-CG-Nonce, X-CG-Signature, X-CG-Admin-Key, X-CG-Internal-Key, X-CG-Photon-Secret")
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
					break
				}
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		start := time.Now()
		next.ServeHTTP(w, r)
		if r.URL.Path != "/healthz" {
			slog.Info("http_req", "method", r.Method, "path", r.URL.Path, "dur_ms", time.Since(start).Milliseconds())
		}
	})
}
