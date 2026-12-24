package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // time zones even where the system has none

	"memos-book-club/internal/auth"
	"memos-book-club/internal/config"
	"memos-book-club/internal/store"
	"memos-book-club/internal/web"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "exit 0 if healthy, 1 otherwise")
	flag.Parse()

	if *healthcheck {
		os.Exit(runHealthcheck())
	}

	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg, err := config.Load(os.Getenv)
	if err != nil {
		logger.Error("config", "err", err)
		os.Exit(1)
	}

	if err := cfg.LoadSecret(); err != nil {
		logger.Error("secret key", "err", err)
		os.Exit(1)
	}

	crypto, err := auth.NewCrypto([]byte(cfg.SecretKey))
	if err != nil {
		logger.Error("crypto", "err", err)
		os.Exit(1)
	}

	st, err := store.Open(cfg.DataDir)
	if err != nil {
		logger.Error("store", "err", err)
		os.Exit(1)
	}
	defer st.Close()

	// Accounts from before per-user servers belong to MEMOS_URL.
	if cfg.MemosURL != "" {
		if err := st.AssignServer(context.Background(), cfg.MemosURL); err != nil {
			logger.Error("assign server", "err", err)
			os.Exit(1)
		}
	}

	srv, err := web.NewServer(web.Deps{
		Cfg:    cfg,
		Store:  st,
		Crypto: crypto,
		Logger: logger,
	})
	if err != nil {
		logger.Error("web server", "err", err)
		os.Exit(1)
	}

	httpSrv := &http.Server{
		Addr:              ":" + cfg.ListenPort(),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	syncCtx, stopSync := context.WithCancel(context.Background())
	defer stopSync()
	go srv.RunSync(syncCtx)

	errCh := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", httpSrv.Addr)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		logger.Error("server", "err", err)
		os.Exit(1)
	case sig := <-sigCh:
		logger.Info("shutdown", "signal", sig.String())
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
	}
}

func runHealthcheck() int {
	port := os.Getenv("LISTEN_PORT")
	if port == "" {
		port = "8080"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%s/healthz", port))
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck failed")
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthcheck failed")
		return 1
	}
	return 0
}
