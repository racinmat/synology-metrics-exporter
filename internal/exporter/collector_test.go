package exporter

import (
	"context"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/racinmat/synology-metrics-exporter/internal/quota"
)

var discardLogger = slog.New(slog.NewTextHandler(io.Discard, nil))

func staticDiscover(inventory map[string][]string, failing ...string) Discoverer {
	return func(volume string) ([]quota.Share, error) {
		for _, f := range failing {
			if f == volume {
				return nil, quota.ErrDiscovery
			}
		}
		var shares []quota.Share
		for _, name := range inventory[volume] {
			shares = append(shares, quota.Share{Name: name, Volume: volume, Path: volume + "/" + name})
		}
		return shares, nil
	}
}

func staticQuery(usage map[string]quota.Usage) Querier {
	return func(_ context.Context, path string) (quota.Usage, error) {
		u, ok := usage[path]
		if !ok {
			return quota.Usage{}, quota.ErrCommand
		}
		return u, nil
	}
}

// expose renders all metrics except the nondeterministic duration.
func expose(t *testing.T, c *Collector) string {
	t.Helper()
	reg := prometheus.NewPedanticRegistry()
	reg.MustRegister(c)
	families, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, mf := range families {
		if mf.GetName() == namespace+"_collection_duration_seconds" {
			if len(mf.GetMetric()) != 1 {
				t.Fatalf("duration series = %d, want 1", len(mf.GetMetric()))
			}
			continue
		}
		for _, m := range mf.GetMetric() {
			b.WriteString(mf.GetName())
			for _, l := range m.GetLabel() {
				b.WriteString(" " + l.GetName() + "=" + l.GetValue())
			}
			b.WriteString(" " + strconv.FormatFloat(m.GetGauge().GetValue(), 'f', -1, 64) + "\n")
		}
	}
	return b.String()
}

func TestCollectAllShares(t *testing.T) {
	c := New([]string{"/volume1", "/volume2"},
		staticDiscover(map[string][]string{"/volume1": {"Média", "Team share"}, "/volume2": {"Archive"}}),
		staticQuery(map[string]quota.Usage{
			"/volume1/Média":      {UsedBytes: 68618530816, LimitBytes: 107374182400, Limited: true},
			"/volume1/Team share": {UsedBytes: 4096},
			"/volume2/Archive":    {UsedBytes: 0, LimitBytes: 0, Limited: true},
		}),
		time.Second, discardLogger)

	want := `synology_share_quota_collection_failed_shares 0
synology_share_quota_collection_success 1
synology_share_quota_limit_bytes share=Archive volume=/volume2 0
synology_share_quota_limit_bytes share=Média volume=/volume1 107374182400
synology_share_quota_used_bytes share=Archive volume=/volume2 0
synology_share_quota_used_bytes share=Média volume=/volume1 68618530816
synology_share_quota_used_bytes share=Team share volume=/volume1 4096
`
	if got := expose(t, c); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestCollectPartialFailures(t *testing.T) {
	c := New([]string{"/volume1", "/volume2"},
		staticDiscover(map[string][]string{"/volume1": {"good", "broken"}}, "/volume2"),
		staticQuery(map[string]quota.Usage{"/volume1/good": {UsedBytes: 10}}),
		time.Second, discardLogger)

	want := `synology_share_quota_collection_failed_shares 1
synology_share_quota_collection_success 0
synology_share_quota_used_bytes share=good volume=/volume1 10
`
	if got := expose(t, c); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestCollectDiscoveryFailureOnly(t *testing.T) {
	c := New([]string{"/volume1"}, staticDiscover(nil, "/volume1"), staticQuery(nil), time.Second, discardLogger)
	want := "synology_share_quota_collection_failed_shares 0\nsynology_share_quota_collection_success 0\n"
	if got := expose(t, c); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestCollectEmptyVolumeSucceeds(t *testing.T) {
	c := New([]string{"/volume1"}, staticDiscover(nil), staticQuery(nil), time.Second, discardLogger)
	want := "synology_share_quota_collection_failed_shares 0\nsynology_share_quota_collection_success 1\n"
	if got := expose(t, c); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestCollectNoStaleValues(t *testing.T) {
	healthy := true
	query := func(_ context.Context, _ string) (quota.Usage, error) {
		if healthy {
			return quota.Usage{UsedBytes: 1}, nil
		}
		return quota.Usage{}, quota.ErrCommand
	}
	c := New([]string{"/volume1"}, staticDiscover(map[string][]string{"/volume1": {"a"}}), query, time.Second, discardLogger)
	if n := testutil.CollectAndCount(c, namespace+"_used_bytes"); n != 1 {
		t.Fatalf("used series = %d, want 1", n)
	}
	healthy = false
	if n := testutil.CollectAndCount(c, namespace+"_used_bytes"); n != 0 {
		t.Fatalf("used series after failure = %d, want 0", n)
	}
}

func TestCollectDeadlineSkipsRemainingShares(t *testing.T) {
	query := func(ctx context.Context, _ string) (quota.Usage, error) {
		<-ctx.Done()
		return quota.Usage{}, quota.ErrTimeout
	}
	c := New([]string{"/volume1"}, staticDiscover(map[string][]string{"/volume1": {"a", "b", "c"}}), query, 20*time.Millisecond, discardLogger)
	want := "synology_share_quota_collection_failed_shares 3\nsynology_share_quota_collection_success 0\n"
	if got := expose(t, c); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestConcurrentCollectionsAreSerialized(t *testing.T) {
	var mu sync.Mutex
	running, maxRunning := 0, 0
	query := func(_ context.Context, _ string) (quota.Usage, error) {
		mu.Lock()
		running++
		maxRunning = max(maxRunning, running)
		mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		mu.Lock()
		running--
		mu.Unlock()
		return quota.Usage{UsedBytes: 1}, nil
	}
	c := New([]string{"/volume1"}, staticDiscover(map[string][]string{"/volume1": {"a", "b"}}), query, 5*time.Second, discardLogger)

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if n := testutil.CollectAndCount(c, namespace+"_used_bytes"); n != 2 {
				t.Errorf("used series = %d, want 2", n)
			}
		})
	}
	wg.Wait()
	if maxRunning != 1 {
		t.Fatalf("max concurrent queries = %d, want 1", maxRunning)
	}
}

func TestDeadlineIncludesWaitingForConcurrentCollection(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	slow := func(_ context.Context, _ string) (quota.Usage, error) {
		close(started)
		<-release
		return quota.Usage{UsedBytes: 1}, nil
	}
	c := New([]string{"/volume1"}, staticDiscover(map[string][]string{"/volume1": {"a"}}), slow, 50*time.Millisecond, discardLogger)

	done := make(chan struct{})
	go func() {
		testutil.CollectAndCount(c)
		close(done)
	}()
	<-started

	start := time.Now()
	want := "synology_share_quota_collection_failed_shares 0\nsynology_share_quota_collection_success 0\n"
	if got := expose(t, c); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("waiting collection took %s", elapsed)
	}
	close(release)
	<-done
}
