package config

import (
	"path/filepath"
	"testing"
)

func TestWorkManagerRoutingRoundTrip(t *testing.T) {
	c := Config{Projects: []Project{{Name: "app", Path: "/tmp/app", WorkManager: "manager-1", WorkAutoLabel: "approved"}}}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil || loaded.Projects[0].WorkManager != "manager-1" || loaded.Projects[0].WorkAutoLabel != "approved" {
		t.Fatal(loaded, err)
	}
}
