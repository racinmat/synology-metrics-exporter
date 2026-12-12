// Package exporter exposes shared-folder quotas as Prometheus metrics.
package exporter

import (
	"context"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/racinmat/synology-metrics-exporter/internal/quota"
)

const namespace = "synology_share_quota"

// Discoverer lists the shares of one volume.
type Discoverer func(volume string) ([]quota.Share, error)

// Querier reads the quota of one share.
type Querier func(ctx context.Context, path string) (quota.Usage, error)

// Collector collects quotas synchronously on every scrape. It keeps no state
// between scrapes, so failed shares never expose stale values.
type Collector struct {
	volumes  []string
	discover Discoverer
	query    Querier
	timeout  time.Duration
	logger   *slog.Logger
	// slot serializes collections so concurrent scrapes cannot multiply the
	// number of btrfs processes.
	slot chan struct{}

	used, limit, success, duration, failedShares *prometheus.Desc
}

func New(volumes []string, discover Discoverer, query Querier, timeout time.Duration, logger *slog.Logger) *Collector {
	labels := []string{"share", "volume"}
	return &Collector{
		volumes:  volumes,
		discover: discover,
		query:    query,
		timeout:  timeout,
		logger:   logger,
		slot:     make(chan struct{}, 1),
		used: prometheus.NewDesc(namespace+"_used_bytes",
			"Bytes referenced by the shared folder, as accounted by its Btrfs qgroup.", labels, nil),
		limit: prometheus.NewDesc(namespace+"_limit_bytes",
			"Shared-folder quota in bytes. Absent for shares without a quota.", labels, nil),
		success: prometheus.NewDesc(namespace+"_collection_success",
			"1 if every configured volume and discovered share was collected in this scrape, otherwise 0.", nil, nil),
		duration: prometheus.NewDesc(namespace+"_collection_duration_seconds",
			"Duration of this collection, including waiting for a concurrent one.", nil, nil),
		failedShares: prometheus.NewDesc(namespace+"_collection_failed_shares",
			"Number of discovered shares whose quota could not be read in this scrape. Volume discovery failures are reported only by collection_success.", nil, nil),
	}
}

func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.used
	ch <- c.limit
	ch <- c.success
	ch <- c.duration
	ch <- c.failedShares
}

func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()

	ok, failed := c.collect(ctx, ch)

	successValue := 0.0
	if ok {
		successValue = 1
	}
	ch <- prometheus.MustNewConstMetric(c.success, prometheus.GaugeValue, successValue)
	ch <- prometheus.MustNewConstMetric(c.failedShares, prometheus.GaugeValue, float64(failed))
	ch <- prometheus.MustNewConstMetric(c.duration, prometheus.GaugeValue, time.Since(start).Seconds())
}

func (c *Collector) collect(ctx context.Context, ch chan<- prometheus.Metric) (ok bool, failed int) {
	select {
	case c.slot <- struct{}{}:
		defer func() { <-c.slot }()
	case <-ctx.Done():
		c.logger.Warn("collection timed out waiting for a concurrent collection")
		return false, 0
	}

	ok = true
	for _, volume := range c.volumes {
		shares, err := c.discover(volume)
		if err != nil {
			c.logger.Error("share discovery failed", "volume", volume, "error", err)
			ok = false
			continue
		}
		for i, share := range shares {
			if ctx.Err() != nil {
				remaining := len(shares) - i
				c.logger.Error("collection deadline exceeded", "volume", volume, "skipped_shares", remaining)
				return false, failed + remaining
			}
			usage, err := c.query(ctx, share.Path)
			if err != nil {
				c.logger.Error("share quota collection failed", "volume", volume, "error", err)
				failed++
				continue
			}
			ch <- prometheus.MustNewConstMetric(c.used, prometheus.GaugeValue, float64(usage.UsedBytes), share.Name, share.Volume)
			if usage.Limited {
				ch <- prometheus.MustNewConstMetric(c.limit, prometheus.GaugeValue, float64(usage.LimitBytes), share.Name, share.Volume)
			}
		}
		c.logger.Debug("volume collected", "volume", volume, "shares", len(shares))
	}
	return ok && failed == 0, failed
}
