package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/mstipanov/stremio-jellyfin/internal/config"
	"github.com/mstipanov/stremio-jellyfin/internal/server"
)

func main() {
	var (
		cfgPath = flag.String("config", config.DefaultConfigPath(), "path to config.json")
		addr    = flag.String("addr", "", "HTTP listen address (overrides config)")
		version = flag.Bool("version", false, "print version")
	)
	flag.Parse()
	if *version {
		fmt.Println(config.Version)
		return
	}

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)

	cfg, existed, err := config.Load(*cfgPath)
	if err != nil {
		log.Error("cannot load config", "path", *cfgPath, "error", err)
		os.Exit(1)
	}
	if !existed {
		log.Info("no config yet; open the web UI to configure", "path", *cfgPath)
	}
	if err := cfg.EnsureDirs(); err != nil {
		log.Warn("cannot create media directories", "error", err)
	}
	listen := cfg.HTTPAddr
	if *addr != "" {
		listen = *addr
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	s := server.New(*cfgPath, cfg, log)
	if err := s.Serve(ctx, listen); err != nil {
		log.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
