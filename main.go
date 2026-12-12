package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/racinmat/synology-metrics-exporter/internal/config"
	"github.com/racinmat/synology-metrics-exporter/internal/exporter"
	"github.com/racinmat/synology-metrics-exporter/internal/quota"
)

func main() {
	if err := run(); err != nil {
		slog.Error("exporter failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	if info, err := os.Stat(cfg.BtrfsBinary); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return fmt.Errorf("BTRFS_BINARY %s is not an executable file; mount DSM's /sbin/btrfs there", cfg.BtrfsBinary)
	}

	runner := quota.Runner{Binary: cfg.BtrfsBinary}
	discover := func(volume string) ([]quota.Share, error) {
		return quota.DiscoverShares(volume, quota.IsBtrfsSubvolume)
	}
	collector := exporter.New(cfg.Volumes, discover, runner.QgroupShow, cfg.Timeout, logger)

	// A private registry keeps Go runtime and process series out of the
	// remote-write budget.
	registry := prometheus.NewRegistry()
	registry.MustRegister(collector)

	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.HandlerFor(registry, promhttp.HandlerOpts{
		ErrorLog:            slog.NewLogLogger(logger.Handler(), slog.LevelError),
		MaxRequestsInFlight: 4,
	}))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintln(w, "Synology shared-folder quota exporter. Metrics are at /metrics.")
	})

	server := &http.Server{
		Addr:              net.JoinHostPort(cfg.ListenAddr, strconv.Itoa(cfg.ListenPort)),
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() {
		logger.Info("listening", "address", server.Addr, "volumes", cfg.Volumes, "timeout", cfg.Timeout)
		errCh <- server.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.Timeout+5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
