// Package config loads exporter settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"path"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	ListenAddr  string
	ListenPort  int
	LogLevel    slog.Level
	Timeout     time.Duration
	Volumes     []string
	BtrfsBinary string
}

const (
	DefaultListenPort  = 9109
	DefaultTimeout     = 10 * time.Second
	DefaultBtrfsBinary = "/usr/local/sbin/btrfs"
)

// Load reads the configuration using getenv, typically os.Getenv.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		ListenAddr:  getenv("LISTEN_ADDR"),
		ListenPort:  DefaultListenPort,
		LogLevel:    slog.LevelInfo,
		Timeout:     DefaultTimeout,
		BtrfsBinary: DefaultBtrfsBinary,
	}
	var errs []error

	if v := getenv("LISTEN_PORT"); v != "" {
		port, err := strconv.Atoi(v)
		if err != nil || port < 1 || port > 65535 {
			errs = append(errs, errors.New("LISTEN_PORT must be an integer between 1 and 65535"))
		}
		cfg.ListenPort = port
	}

	if v := getenv("LOG_LEVEL"); v != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(v)); err != nil {
			errs = append(errs, errors.New("LOG_LEVEL must be DEBUG, INFO, WARN or ERROR"))
		}
	}

	if v := getenv("COLLECTION_TIMEOUT_SECONDS"); v != "" {
		seconds, err := strconv.ParseFloat(v, 64)
		if err != nil || !(seconds > 0 && seconds <= 300) {
			errs = append(errs, errors.New("COLLECTION_TIMEOUT_SECONDS must be a number greater than 0 and at most 300"))
		} else {
			cfg.Timeout = time.Duration(seconds * float64(time.Second))
		}
	}

	if v := getenv("BTRFS_BINARY"); v != "" {
		cfg.BtrfsBinary = v
	}
	if !path.IsAbs(cfg.BtrfsBinary) {
		errs = append(errs, errors.New("BTRFS_BINARY must be an absolute path"))
	}

	volumes, err := parseVolumes(getenv("QUOTA_VOLUMES"))
	if err != nil {
		errs = append(errs, err)
	}
	cfg.Volumes = volumes

	return cfg, errors.Join(errs...)
}

func parseVolumes(value string) ([]string, error) {
	if strings.TrimSpace(value) == "" {
		return nil, errors.New("QUOTA_VOLUMES is required, for example /volume1,/volume2")
	}
	seen := map[string]bool{}
	var volumes []string
	for _, item := range strings.Split(value, ",") {
		volume := strings.TrimSpace(item)
		if volume == "" || !path.IsAbs(volume) || path.Clean(volume) != volume || volume == "/" {
			return nil, fmt.Errorf("QUOTA_VOLUMES entry %q must be a clean absolute path other than /", volume)
		}
		if seen[volume] {
			return nil, fmt.Errorf("QUOTA_VOLUMES contains %q more than once", volume)
		}
		seen[volume] = true
		volumes = append(volumes, volume)
	}
	return volumes, nil
}
