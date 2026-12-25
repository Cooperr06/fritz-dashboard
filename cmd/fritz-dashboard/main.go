// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 fritz-dashboard contributors

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"fritz-dashboard/internal/api"
	"fritz-dashboard/internal/auth"
	"fritz-dashboard/internal/collector"
	"fritz-dashboard/internal/config"
	"fritz-dashboard/internal/fritz"
	"fritz-dashboard/internal/store"
	"fritz-dashboard/internal/web"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "probe local /api/healthz endpoint and exit")
	flag.Parse()

	if *healthcheck {
		os.Exit(runHealthcheck())
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "configuration error: %v\n", err)
		os.Exit(1)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: cfg.SlogLevel(),
	}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DBPath)
	if err != nil {
		logger.Error("failed to open sqlite store", "path", cfg.DBPath, "err", err)
		os.Exit(1)
	}

	tr064 := fritz.NewTR064Client(
		cfg.FritzHost,
		cfg.FritzTR064Port,
		cfg.FritzCollectorUser,
		cfg.FritzCollectorPass,
		cfg.FritzTLSFingerprint,
		cfg.FritzTLSInsecureSkipVerify,
		15*time.Second,
	)
	tr064.SetFetchPolicy(cfg.FritzIGDPort, cfg.FritzWebUIURL)
	igd := fritz.NewIGDClient(cfg.FritzHost, cfg.FritzIGDPort, 10*time.Second)
	fritzClient := fritz.NewClient(tr064, igd)
	webUI := fritz.NewWebUIClient(cfg.FritzWebUIURL, cfg.FritzTLSFingerprint, cfg.FritzTLSInsecureSkipVerify, 10*time.Second)

	var ecoClient *fritz.EcoStatClient
	var ecoProvider collector.EcoStatProvider
	if cfg.FritzEnableWebUIMetrics {
		ecoClient = fritz.NewEcoStatClient(webUI, cfg.FritzCollectorUser, cfg.FritzCollectorPass)
		ecoProvider = ecoClient
	}

	hub := collector.NewHub()
	col := collector.New(cfg, fritzClient, ecoProvider, st, hub, logger)
	authMgr := auth.NewManager(cfg, st, webUI)
	authMgr.SetLogger(logger)

	distFS, err := web.DistFS()
	if err != nil {
		logger.Error("failed to mount embedded web assets", "err", err)
		_ = st.Close()
		os.Exit(1)
	}

	apiServer := api.NewServer(st, col, hub, authMgr, distFS, logger)
	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           apiServer.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       120 * time.Second,
		// No short WriteTimeout so long-lived SSE streams stay open.
	}

	colCtx, colCancel := context.WithCancel(context.Background())
	col.Start(colCtx)

	errCh := make(chan error, 1)
	go func() {
		logger.Info("fritz-dashboard listening",
			"addr", cfg.ListenAddr,
			"fritz_host", cfg.FritzHost,
			"ecostat_enabled", cfg.FritzEnableWebUIMetrics,
		)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	var listenErr error
	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	case err := <-errCh:
		if err != nil {
			listenErr = err
			logger.Error("http server error", "err", err)
		}
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()

	// 1. Stop collector loops and wait for in-flight polls.
	colCancel()
	col.Wait()

	// 2. Log out reused ecoStat WebUI SID if active.
	if ecoClient != nil {
		if err := ecoClient.Close(shutdownCtx); err != nil {
			logger.Warn("failed to close ecoStat session", "err", err)
		}
	}

	// 3. Close SSE hub so long-lived streams exit immediately before HTTP drain.
	hub.Close()

	// 4. Drain active HTTP connections / SSE streams.
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Warn("http server shutdown error", "err", err)
	}

	// 5. Close SQLite database cleanly.
	if err := st.Close(); err != nil {
		logger.Warn("sqlite close error", "err", err)
	}
	logger.Info("shutdown complete")
	if listenErr != nil {
		os.Exit(1)
	}
}

func runHealthcheck() int {
	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		port = "8080"
		host = ""
	}
	probeHost := "127.0.0.1"
	if host != "" && host != "0.0.0.0" && host != "::" {
		if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
			probeHost = "[" + host + "]"
		} else {
			probeHost = host
		}
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + probeHost + ":" + port + "/api/healthz")
	if err != nil {
		return 1
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return 0
	}
	return 1
}
