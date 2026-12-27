package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExpectedDeviceIDConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "feed.yaml")
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	entry := func(host, id string) string {
		return "- host: " + host + "\n  expectedDeviceID: " + id + "\n"
	}
	feed := "devices:\n" + entry(t.Name(), "first") + "- host: " + t.Name() + "-manual\n"
	write(feed)
	cfg, err := NewConfig(path)
	if err != nil || len(cfg.Devices) != 2 || cfg.Devices[0].ExpectedDeviceID != "first" || cfg.Devices[1].ExpectedDeviceID != "" {
		t.Fatal("expected operator and manual entries")
	}
	write(feed + entry(t.Name(), "second"))
	if _, err := NewConfig(path); err == nil {
		t.Fatal("conflicting inventory entries")
	}
}
