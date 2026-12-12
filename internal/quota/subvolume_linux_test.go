//go:build linux

package quota

import (
	"path/filepath"
	"testing"
)

func TestIsBtrfsSubvolumeOnTempDir(t *testing.T) {
	dir := t.TempDir()
	// CI and container temp directories are not Btrfs subvolume roots.
	if ok, err := IsBtrfsSubvolume(dir); err != nil || ok {
		t.Fatalf("IsBtrfsSubvolume = %v, %v; want false, nil", ok, err)
	}
	if _, err := IsBtrfsSubvolume(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing path: want error")
	}
}
