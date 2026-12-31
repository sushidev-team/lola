package desktop

import (
	"slices"
	"testing"

	"github.com/sushidev-team/lola/internal/config"
)

func TestWebSettingsAreHostOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LOLA_HOME", home)
	path, err := config.DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Defaults.GlobalCap, cfg.Defaults.ConcurrencyCap = 4, 2
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	host := &ConfigService{}
	initial, err := host.WebAccess()
	if err != nil || initial.Enabled || initial.Bind != "127.0.0.1" || !slices.Contains(initial.Addresses, initial.Bind) {
		t.Fatalf("host defaults: %+v, %v", initial, err)
	}
	if err := host.ConfigureWebAccess("127.0.0.1", 7718, "owner", "host test passphrase"); err != nil {
		t.Fatal(err)
	}
	info, err := host.WebAccess()
	if err != nil || !info.Enabled || info.Username != "owner" || info.URL != "https://127.0.0.1:7718" || info.Fingerprint == "" || info.Problem != "" {
		t.Fatalf("host setup: %+v, %v", info, err)
	}
	browser := NewBrowserConfigService()
	settings, err := browser.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.RemoteEnabled = true
	if err := host.DisableWebAccess(); err != nil {
		t.Fatal(err)
	}
	if err := browser.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	cfg, err = config.Load(path)
	if err != nil || cfg.Remote.Enabled || cfg.Web.Enabled {
		t.Fatalf("stale browser settings changed a listener: %v", err)
	}
}
