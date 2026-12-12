//go:build linux

package quota

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeBtrfs writes a shell script standing in for DSM's btrfs binary.
func fakeBtrfs(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "btrfs")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunnerSuccess(t *testing.T) {
	bin := fakeBtrfs(t, `
[ "$1 $2 $3 $4" = "qgroup show -reF --raw" ] || exit 9
[ "$5" = "/volume9/a share" ] || exit 8
[ "$LC_ALL" = "C" ] || exit 7
printf 'qgroupid rfer excl max_rfer max_excl\n-------- ---- ---- -------- --------\n0/257 100 100 200 none\n'`)
	got, err := Runner{Binary: bin}.QgroupShow(context.Background(), "/volume9/a share")
	if err != nil {
		t.Fatal(err)
	}
	if want := (Usage{UsedBytes: 100, LimitBytes: 200, Limited: true}); got != want {
		t.Fatalf("usage = %+v, want %+v", got, want)
	}
}

func TestRunnerCommandFailure(t *testing.T) {
	bin := fakeBtrfs(t, `echo "ERROR: can't list qgroups for '$5': quotas not enabled" >&2; exit 1`)
	_, err := Runner{Binary: bin}.QgroupShow(context.Background(), "/volume9/private-share")
	if !errors.Is(err, ErrCommand) {
		t.Fatalf("error = %v, want ErrCommand", err)
	}
	if !strings.Contains(err.Error(), "exit code 1 (quotas not enabled)") {
		t.Fatalf("error lacks exit code and hint: %v", err)
	}
	if strings.Contains(err.Error(), "private-share") {
		t.Fatalf("error leaks the share path: %v", err)
	}
}

func TestRunnerMissingBinary(t *testing.T) {
	_, err := Runner{Binary: filepath.Join(t.TempDir(), "missing")}.QgroupShow(context.Background(), "/volume9/x")
	if !errors.Is(err, ErrCommand) {
		t.Fatalf("error = %v, want ErrCommand", err)
	}
}

func TestRunnerTimeout(t *testing.T) {
	bin := fakeBtrfs(t, `exec sleep 30`)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := Runner{Binary: bin}.QgroupShow(ctx, "/volume9/x")
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("error = %v, want ErrTimeout", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("timeout took %s", elapsed)
	}
}

func TestRunnerOutputLimit(t *testing.T) {
	bin := fakeBtrfs(t, `i=0; while [ $i -lt 200 ]; do echo "0123456789012345678901234567890123456789"; i=$((i+1)); done`)
	_, err := Runner{Binary: bin, MaxOutputBytes: 1024}.QgroupShow(context.Background(), "/volume9/x")
	if !errors.Is(err, ErrOutputTooLarge) {
		t.Fatalf("error = %v, want ErrOutputTooLarge", err)
	}
}
