package quota

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Share is a DSM shared folder: a top-level Btrfs subvolume of a volume.
type Share struct {
	Name   string
	Volume string
	Path   string
}

// ErrDiscovery reports that a volume's share inventory cannot be trusted.
var ErrDiscovery = errors.New("share discovery failed")

// SubvolumeChecker reports whether a path is the root of a Btrfs subvolume.
type SubvolumeChecker func(path string) (bool, error)

// DiscoverShares lists DSM shared folders on a volume. DSM keeps internal
// data in top-level entries prefixed with `@` or `#`; all other top-level
// subvolume roots are shares. Plain directories are not shares.
// Errors never contain share names or paths.
func DiscoverShares(volume string, isSubvolume SubvolumeChecker) ([]Share, error) {
	isRoot, err := isSubvolume(volume)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot inspect volume: %w", ErrDiscovery, stripPath(err))
	}
	if !isRoot {
		return nil, fmt.Errorf("%w: volume path is not a mounted Btrfs volume", ErrDiscovery)
	}
	entries, err := os.ReadDir(volume)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot read volume: %w", ErrDiscovery, stripPath(err))
	}

	shares := []Share{}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(name, "@") || strings.HasPrefix(name, "#") {
			continue
		}
		path := filepath.Join(volume, name)
		ok, err := isSubvolume(path)
		if err != nil {
			return nil, fmt.Errorf("%w: cannot inspect top-level entry: %w", ErrDiscovery, stripPath(err))
		}
		if ok {
			shares = append(shares, Share{Name: name, Volume: volume, Path: path})
		}
	}
	return shares, nil
}

func stripPath(err error) error {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}
