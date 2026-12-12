//go:build linux

package quota

import (
	"errors"
	"os"
	"syscall"
)

const (
	btrfsSuperMagic = 0x9123683e
	// Every Btrfs subvolume root directory has this inode number.
	btrfsFirstFreeObjectID = 256
)

// IsBtrfsSubvolume reports whether path is a Btrfs subvolume root. It does
// not follow symbolic links and needs no extra privileges.
func IsBtrfsSubvolume(path string) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, nil
	}
	var fs syscall.Statfs_t
	if err := syscall.Statfs(path, &fs); err != nil {
		return false, err
	}
	if uint32(fs.Type) != btrfsSuperMagic {
		return false, nil
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false, errors.New("unsupported stat result")
	}
	return stat.Ino == btrfsFirstFreeObjectID, nil
}
