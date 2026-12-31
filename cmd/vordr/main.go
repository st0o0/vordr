package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/moby/moby/client"
	"github.com/prometheus/client_golang/prometheus"
	"golang.org/x/sync/errgroup"

	"github.com/st0o0/vordr/internal/config"
	"github.com/st0o0/vordr/internal/metrics"
	"github.com/st0o0/vordr/internal/retry"
	"github.com/st0o0/vordr/internal/scanner"
	"github.com/st0o0/vordr/internal/scheduler"
	"github.com/st0o0/vordr/internal/store"
	"github.com/st0o0/vordr/internal/trivy"
	"github.com/st0o0/vordr/internal/watcher"
	"github.com/st0o0/vordr/internal/worker"
)

var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(runHealthcheck())
	}

	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version)
		os.Exit(0)
	}

	cfg, err := config.Load(os.Getenv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "configuration error: %v\n", err)
		os.Exit(1)
	}

	logger := newLogger(cfg)

	// In server mode the vulnerability DB lives on the Trivy server and the local
	// cache directory is not used, so only standalone mode depends on it.
	if cfg.TrivyServerURL != "" {
		logger.Debug("skipping trivy cache check in server mode")
	} else if err := trivy.CheckCacheDir(cfg.TrivyCacheDir); err != nil {
		logger.Error("trivy cache directory is not usable: it must be writable for the user the container runs as",
			"event", "cache_dir_unusable", "uid", os.Getuid(), "error", err)
		os.Exit(1)
	}

	dockerClient, err := client.New(client.FromEnv)
	if err != nil {
		logger.Error("failed to create docker client", "error", err)
		os.Exit(1)
	}
	defer dockerClient.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	startTime := time.Now()
	scanCh := make(chan scanner.ImageRef, 2*cfg.ScanWorkers)

	// A result reused after a container restart is never older than one the
	// scheduler would have left in place, so retention follows the scan interval.
	st := store.NewWithRetention(cfg.ScanInterval)
	trivyClient := trivy.NewCLI(cfg.TrivyCacheDir, cfg.TrivyTimeout, cfg.TrivyServerURL)
	dbChecker := trivy.NewDBChecker(trivy.DBCheckerConfig{
		CacheDir:  cfg.TrivyCacheDir,
		ServerURL: cfg.TrivyServerURL,
		// Trivy's own variables: the scan subprocess inherits them, the DB
		// check has to pass them on itself.
		Token:       os.Getenv("TRIVY_TOKEN"),
		TokenHeader: os.Getenv("TRIVY_TOKEN_HEADER"),
		Interval:    30 * time.Minute,
		Logger:      logger,
	})
	retryQueue := retry.New(scanCh, cfg.RetryMaxBackoff, logger)
	pool := worker.NewPool(worker.PoolConfig{
		Workers:       cfg.ScanWorkers,
		ScanCh:        scanCh,
		Store:         st,
		Scanner:       trivyClient,
		AlertSeverity: cfg.AlertSeverity,
		RetryQueue:    retryQueue,
		Logger:        logger,
	})
	w := watcher.New(dockerClient, st, scanCh, cfg.ScanStagger, cfg.ShouldExclude, logger)
	sched := scheduler.New(cfg.ScanInterval, st, scanCh, cfg.ShouldExclude, logger)

	registry := prometheus.NewRegistry()
	collector := metrics.NewCollector(st, &pool.ActiveWorkers, func() int { return len(scanCh) }, dbChecker.DBUpdatedAt, cfg.VulnInfoMetrics)
	registry.MustRegister(collector)

	srv := metrics.NewServer(cfg.ListenAddr, registry, version, startTime, st, logger)

	startupAttrs := []any{
		"event", "starting",
		"version", version,
		"trivy_cache_dir", cfg.TrivyCacheDir,
		"scan_interval", cfg.ScanInterval,
		"scan_workers", cfg.ScanWorkers,
		"metrics_addr", cfg.ListenAddr,
		"exclude_images", cfg.ExcludeImages,
		"alert_severity", cfg.AlertSeverity,
		"retry_max_backoff", cfg.RetryMaxBackoff,
		"vuln_info_metrics", cfg.VulnInfoMetrics,
	}
	if cfg.TrivyServerURL != "" {
		startupAttrs = append(startupAttrs, "trivy_server_url", cfg.TrivyServerURL)
	}
	logger.Info("vordr starting", startupAttrs...)

	g, ctx := errgroup.WithContext(ctx)

	g.Go(func() error {
		srv.Start(ctx)
		<-ctx.Done()
		return nil
	})

	g.Go(func() error { return w.Run(ctx) })
	g.Go(func() error { return sched.Run(ctx) })
	g.Go(func() error { return pool.Run(ctx) })
	g.Go(func() error { return dbChecker.Run(ctx) })
	g.Go(func() error { return retryQueue.Run(ctx) })

	if err := g.Wait(); err != nil {
		logger.Error("fatal error", "event", "fatal_error", "error", err)
		if errors.Is(err, os.ErrPermission) || strings.Contains(err.Error(), "permission denied") {
			logger.Error("no access to the Docker socket: when the container runs with a non-root user, add the socket's group with group_add",
				"event", "docker_socket_denied")
		}
		os.Exit(1)
	}

	logger.Info("shutdown complete", "event", "shutdown")
}

func newLogger(cfg *config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	var handler slog.Handler
	if cfg.LogFormat == "json" {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		handler = slog.NewTextHandler(os.Stdout, opts)
	}
	return slog.New(handler)
}
