//go:build !linux

package quota

import "errors"

// IsBtrfsSubvolume is only supported on Linux.
func IsBtrfsSubvolume(string) (bool, error) {
	return false, errors.New("btrfs subvolume detection requires Linux")
}
