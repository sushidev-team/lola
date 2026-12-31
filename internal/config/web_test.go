package config

import (
	"path/filepath"
	"testing"
)

func TestWebAddress(t *testing.T) {
	addr, err := (WebConfig{}).Address()
	if err != nil || addr.String() != "127.0.0.1:7718" {
		t.Fatalf("unsafe default: %v, %v", addr, err)
	}
	for _, cfg := range []WebConfig{
		{Bind: "0.0.0.0"}, {Bind: "::"}, {Bind: "::ffff:192.168.3.2"},
		{Bind: "example.com"}, {Bind: "203.0.113.1"}, {Bind: "169.254.1.1"},
		{Port: -1}, {Port: 65536}, {Cert: "/tmp/cert.pem"}, {Key: "key.pem", Cert: "cert.pem"},
	} {
		if _, err := cfg.Address(); err == nil {
			t.Errorf("accepted %+v", cfg)
		}
	}
	for _, ip := range []string{"::1", "127.0.0.1", "fd00::42", "192.168.3.2", "10.1.1.2", "172.16.0.1"} {
		if _, err := (WebConfig{Bind: ip}).Address(); err != nil {
			t.Errorf("rejected %s: %v", ip, err)
		}
	}
}

func TestWebSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg, err := Load(path)
	if err != nil || cfg.Web.Enabled {
		t.Fatalf("fresh config: %v", err)
	}
	cfg.Web = WebConfig{Enabled: true, Bind: "192.168.5.6", Port: 8010}
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.Web != cfg.Web {
		t.Fatalf("reload: %v, %v", got, err)
	}
}
