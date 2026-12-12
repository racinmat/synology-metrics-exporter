package quota

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func mkdirs(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := os.Mkdir(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func fakeChecker(subvolumes ...string) SubvolumeChecker {
	set := map[string]bool{}
	for _, s := range subvolumes {
		set[s] = true
	}
	return func(path string) (bool, error) { return set[path], nil }
}

func TestDiscoverShares(t *testing.T) {
	volume := t.TempDir()
	mkdirs(t, volume, "Média sdílená", "with space", "@appstore", "#recycle", "plain dir")
	if err := os.WriteFile(filepath.Join(volume, "file"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	join := func(name string) string { return filepath.Join(volume, name) }
	check := fakeChecker(volume, join("Média sdílená"), join("with space"), join("@appstore"), join("#recycle"), join("file"))

	got, err := DiscoverShares(volume, check)
	if err != nil {
		t.Fatal(err)
	}
	want := []Share{
		{Name: "Média sdílená", Volume: volume, Path: join("Média sdílená")},
		{Name: "with space", Volume: volume, Path: join("with space")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("shares = %+v, want %+v", got, want)
	}
}

func TestDiscoverSharesEmptyVolume(t *testing.T) {
	volume := t.TempDir()
	got, err := DiscoverShares(volume, fakeChecker(volume))
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("shares = %#v, want empty non-nil slice", got)
	}
}

func TestDiscoverSharesErrors(t *testing.T) {
	volume := t.TempDir()
	mkdirs(t, volume, "secret-share")
	failing := func(path string) (bool, error) {
		if path == volume {
			return true, nil
		}
		return false, &os.PathError{Op: "statfs", Path: path, Err: os.ErrPermission}
	}
	tests := []struct {
		name  string
		vol   string
		check SubvolumeChecker
	}{
		{name: "volume is not a subvolume", vol: volume, check: fakeChecker()},
		{name: "volume missing", vol: filepath.Join(volume, "missing"), check: fakeChecker(filepath.Join(volume, "missing"))},
		{name: "entry check fails", vol: volume, check: failing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := DiscoverShares(tt.vol, tt.check)
			if !errors.Is(err, ErrDiscovery) {
				t.Fatalf("error = %v, want ErrDiscovery", err)
			}
			if strings.Contains(err.Error(), volume) || strings.Contains(err.Error(), "secret-share") {
				t.Fatalf("error leaks a path: %v", err)
			}
		})
	}
}
