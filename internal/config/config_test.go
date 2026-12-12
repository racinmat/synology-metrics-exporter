package config

import (
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestLoadDefaults(t *testing.T) {
	got, err := Load(env(map[string]string{"QUOTA_VOLUMES": " /volume1 , /volume2"}))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		ListenPort:  9109,
		LogLevel:    slog.LevelInfo,
		Timeout:     10 * time.Second,
		Volumes:     []string{"/volume1", "/volume2"},
		BtrfsBinary: "/usr/local/sbin/btrfs",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("config = %+v, want %+v", got, want)
	}
}

func TestLoadOverrides(t *testing.T) {
	got, err := Load(env(map[string]string{
		"QUOTA_VOLUMES":              "/volume3",
		"LISTEN_ADDR":                "127.0.0.1",
		"LISTEN_PORT":                "9200",
		"LOG_LEVEL":                  "debug",
		"COLLECTION_TIMEOUT_SECONDS": "2.5",
		"BTRFS_BINARY":               "/opt/btrfs",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		ListenAddr:  "127.0.0.1",
		ListenPort:  9200,
		LogLevel:    slog.LevelDebug,
		Timeout:     2500 * time.Millisecond,
		Volumes:     []string{"/volume3"},
		BtrfsBinary: "/opt/btrfs",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("config = %+v, want %+v", got, want)
	}
}

func TestLoadInvalid(t *testing.T) {
	tests := map[string]map[string]string{
		"QUOTA_VOLUMES is required":           {},
		"clean absolute path":                 {"QUOTA_VOLUMES": "volume1"},
		"clean absolute path other than /":    {"QUOTA_VOLUMES": "/"},
		"more than once":                      {"QUOTA_VOLUMES": "/volume1,/volume1"},
		"must be a clean":                     {"QUOTA_VOLUMES": "/volume1/"},
		"entry \"\"":                          {"QUOTA_VOLUMES": "/volume1,"},
		"LISTEN_PORT":                         {"QUOTA_VOLUMES": "/volume1", "LISTEN_PORT": "70000"},
		"LOG_LEVEL":                           {"QUOTA_VOLUMES": "/volume1", "LOG_LEVEL": "loud"},
		"COLLECTION_TIMEOUT_SECONDS":          {"QUOTA_VOLUMES": "/volume1", "COLLECTION_TIMEOUT_SECONDS": "0"},
		"BTRFS_BINARY must be an absolute":    {"QUOTA_VOLUMES": "/volume1", "BTRFS_BINARY": "btrfs"},
		"COLLECTION_TIMEOUT_SECONDS must be ": {"QUOTA_VOLUMES": "/volume1", "COLLECTION_TIMEOUT_SECONDS": "NaN"},
	}
	for want, values := range tests {
		t.Run(want, func(t *testing.T) {
			_, err := Load(env(values))
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("error = %v, want it to contain %q", err, want)
			}
		})
	}
}
