package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"flux-panel-ng/internal/panel/api"
	"flux-panel-ng/internal/panel/auth"
	"flux-panel-ng/internal/panel/db"
	"flux-panel-ng/internal/panel/hub"
	"flux-panel-ng/internal/panel/service"
	"flux-panel-ng/web"
)

var version = "dev"

func main() {
	listenAddr := flag.String("listen", envOrDefault("FLUX_LISTEN", ":8080"), "HTTP listen address")
	dbPath := flag.String("db", envOrDefault("FLUX_DB", "./data/flux-panel.db"), "SQLite database path")
	jwtSecret := flag.String("jwt-secret", os.Getenv("FLUX_JWT_SECRET"), "JWT signing secret (optional; auto-generated if empty)")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		log.Printf("flux-panel version %s", version)
		return
	}

	gdb, err := db.Open(*dbPath)
	if err != nil {
		log.Fatalf("[panel] open db: %v", err)
	}

	secret := *jwtSecret
	if secret == "" && *dbPath != ":memory:" {
		secretPath := filepath.Join(filepath.Dir(*dbPath), "jwt.secret")
		if s, err := auth.LoadOrCreateSecret(secretPath); err != nil {
			log.Printf("[panel] warning: cannot persist JWT secret (%v); sessions will reset on restart", err)
		} else {
			secret = s
		}
	}
	authMgr := auth.NewManager(secret, 7*24*time.Hour)
	wsHub := hub.NewHub(gdb)
	fwdSvc := service.NewForwardService(gdb, wsHub)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go fwdSvc.RunScheduler(ctx)

	router := api.NewRouter(gdb, authMgr, wsHub, fwdSvc, web.DistFS())
	srv := &http.Server{
		Addr:              *listenAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	log.Printf("[panel] flux-panel %s listening on %s (db=%s)", version, *listenAddr, *dbPath)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("[panel] server error: %v", err)
	}
	log.Println("[panel] shutdown complete")
}

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
