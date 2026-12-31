package webaccess

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/sushidev-team/lola/internal/config"
)

func TestOwnerCredentials(t *testing.T) {
	home := t.TempDir()
	cfg := config.WebConfig{Enabled: true}
	password := []byte("owner test phrase only")
	if _, err := Load(home, cfg); err == nil {
		t.Fatal("missing login accepted")
	}
	for _, v := range []struct{ user, password string }{
		{"", string(password)}, {" lola", string(password)}, {"lola", "too short"},
		{"lola", "                     "}, {"a\nb", string(password)},
	} {
		if Setup(home, cfg, v.user, []byte(v.password)) == nil {
			t.Errorf("accepted invalid login")
		}
	}
	if err := Setup(home, cfg, "owner", password); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{loginFile, tlsFile} {
		path := filepath.Join(home, file)
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("bad mode for %s: %v, %v", file, info, err)
		}
		b, err := os.ReadFile(path)
		if err != nil || bytes.Contains(b, password) {
			t.Fatalf("invalid %s", file)
		}
	}
	id, err := Load(home, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !id.Verify("owner", string(password)) || id.Verify("other", string(password)) || id.Verify("owner", "wrong") {
		t.Fatal("bad credentials check")
	}
	if err := Setup(home, cfg, "owner", []byte("replacement phrase")); err != nil {
		t.Fatal(err)
	}
	changed, err := Load(home, cfg)
	if err != nil || changed.Equal(&id) || changed.Fingerprint() != id.Fingerprint() || changed.Verify("owner", string(password)) {
		t.Fatalf("rotating password must keep TLS identity and revoke old password: %v", err)
	}
	cfg.Bind = "192.168.1.5"
	if _, err := Load(home, cfg); err == nil {
		t.Fatal("accepted wrong certificate SAN")
	}
	cfg.Bind = ""
	if err := os.Chmod(filepath.Join(home, loginFile), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(home, cfg); err == nil {
		t.Fatal("accepted world-readable login")
	}
}
