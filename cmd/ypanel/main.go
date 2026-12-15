package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"ypanel/internal/api"
	"ypanel/internal/auth"
	"ypanel/internal/caddy"
	"ypanel/internal/config"
	"ypanel/internal/deploy"
	"ypanel/internal/docker"
	"ypanel/internal/embedfs"
	"ypanel/internal/store"
)

var Version = "1.0.3"

func main() {
	cfg := config.Load()

	flag.StringVar(&cfg.ListenAddr, "listen", cfg.ListenAddr, "HTTP listen address (e.g. 127.0.0.1:8090)")
	flag.StringVar(&cfg.DataDir, "data", cfg.DataDir, "Data directory (e.g. /opt/ypanel)")
	flag.StringVar(&cfg.CaddyAdmin, "caddy", cfg.CaddyAdmin, "Caddy Admin API URL")
	flag.StringVar(&cfg.CaddyHTTPPort, "caddy-http-port", cfg.CaddyHTTPPort, "Host HTTP port mapped to Caddy :80")
	flag.StringVar(&cfg.CaddyHTTPSPort, "caddy-https-port", cfg.CaddyHTTPSPort, "Host HTTPS port mapped to Caddy :443")
	flag.StringVar(&cfg.SafeEntrance, "entrance", cfg.SafeEntrance, "Optional safe entrance path prefix")
	flag.Parse()

	if err := cfg.EnsureDirs(); err != nil {
		log.Fatalf("Failed to prepare data directories under %s: %v", cfg.DataDir, err)
	}

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		log.Fatalf("Failed to open SQLite database %s: %v", cfg.DBPath(), err)
	}
	defer st.Close()

	authMgr, err := auth.NewManager(st)
	if err != nil {
		log.Fatalf("Failed to initialize auth manager: %v", err)
	}

	caddyMgr := caddy.NewManager(cfg)
	dockerCli := docker.NewClient(cfg)
	deployEng := deploy.NewEngine(cfg, st, caddyMgr, dockerCli)
	defer deployEng.Stop()

	api.AppVersion = Version
	srvHandler := api.NewServer(cfg, st, authMgr, caddyMgr, dockerCli, deployEng, embedfs.Dist())
	defer srvHandler.Close()
	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srvHandler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		entrance := cfg.SafeEntrance
		if v, err := st.GetSetting("safe_entrance"); err == nil && v != "" {
			entrance = v
		}
		log.Printf("YiPanel %s started", Version)
		log.Printf("  Listen   : http://%s%s/", cfg.ListenAddr, entrance)
		log.Printf("  DataDir  : %s", cfg.DataDir)
		log.Printf("  CaddyAPI : %s", cfg.CaddyAdmin)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("HTTP server error: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Println("Shutting down YiPanel gracefully...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
}
