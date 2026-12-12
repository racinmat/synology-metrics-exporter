// Package quota reads Synology shared-folder quotas from Btrfs qgroups.
package quota

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Usage is the quota state of one shared folder in bytes.
type Usage struct {
	UsedBytes  uint64
	LimitBytes uint64
	// Limited is false when the share has no referenced-size limit.
	Limited bool
}

var (
	ErrUnexpectedFormat   = errors.New("unexpected qgroup output format")
	ErrUnsupportedQgroups = errors.New("unsupported qgroup hierarchy")
	ErrExclusiveLimit     = errors.New("exclusive qgroup limit is not supported")
	ErrDiagnostics        = errors.New("btrfs reported diagnostics; qgroup data may be inconsistent")
)

var requiredColumns = []string{"qgroupid", "rfer", "excl", "max_rfer", "max_excl"}

// ParseQgroupShow parses `btrfs qgroup show -reF --raw <share>` output of
// DSM's btrfs-progs. It accepts exactly one level-0 qgroup row, because
// ancestor qgroups would make the effective share limit ambiguous.
func ParseQgroupShow(stdout, stderr []byte) (Usage, error) {
	// Warnings such as an inconsistent qgroup state or a running rescan go to
	// stderr; the numbers are not trustworthy then.
	if len(bytes.TrimSpace(stderr)) > 0 {
		return Usage{}, ErrDiagnostics
	}

	var lines []string
	for _, line := range strings.Split(string(stdout), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) < 2 {
		return Usage{}, fmt.Errorf("%w: missing header", ErrUnexpectedFormat)
	}

	header := strings.Fields(lines[0])
	column := make(map[string]int, len(header))
	for i, name := range header {
		column[name] = i
	}
	for _, name := range requiredColumns {
		if _, ok := column[name]; !ok {
			return Usage{}, fmt.Errorf("%w: missing column %s", ErrUnexpectedFormat, name)
		}
	}
	separator := strings.Fields(lines[1])
	if len(separator) != len(header) {
		return Usage{}, fmt.Errorf("%w: invalid header separator", ErrUnexpectedFormat)
	}
	for _, field := range separator {
		if strings.Trim(field, "-") != "" {
			return Usage{}, fmt.Errorf("%w: invalid header separator", ErrUnexpectedFormat)
		}
	}

	rows := lines[2:]
	if len(rows) == 0 {
		return Usage{}, fmt.Errorf("%w: no qgroup for share", ErrUnsupportedQgroups)
	}
	if len(rows) > 1 {
		return Usage{}, fmt.Errorf("%w: %d qgroups affect share", ErrUnsupportedQgroups, len(rows))
	}

	fields := strings.Fields(rows[0])
	if len(fields) != len(header) {
		return Usage{}, fmt.Errorf("%w: unexpected column count", ErrUnexpectedFormat)
	}
	level, id, ok := strings.Cut(fields[column["qgroupid"]], "/")
	if !ok || level != "0" || id == "" {
		return Usage{}, fmt.Errorf("%w: share qgroup is not level 0", ErrUnsupportedQgroups)
	}
	if fields[column["max_excl"]] != "none" {
		return Usage{}, ErrExclusiveLimit
	}

	used, err := parseBytes(fields[column["rfer"]])
	if err != nil {
		return Usage{}, err
	}
	usage := Usage{UsedBytes: used}
	if limit := fields[column["max_rfer"]]; limit != "none" {
		usage.LimitBytes, err = parseBytes(limit)
		if err != nil {
			return Usage{}, err
		}
		usage.Limited = true
	}
	return usage, nil
}

func parseBytes(value string) (uint64, error) {
	n, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: invalid byte value", ErrUnexpectedFormat)
	}
	return n, nil
}
