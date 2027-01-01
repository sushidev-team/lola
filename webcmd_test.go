package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sushidev-team/lola/internal/config"
)

func TestWebCommand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LOLA_HOME", home)
	const password = "owner-only test passphrase"
	run := func(input string, args ...string) (string, error) {
		t.Helper()
		cmd := webCmd()
		cmd.SetArgs(args)
		cmd.SetIn(strings.NewReader(input))
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		err := cmd.Execute()
		if strings.Contains(out.String(), password) {
			t.Fatal("printed password")
		}
		return out.String(), err
	}
	for _, args := range [][]string{{"enable", "--bind", "0.0.0.0"}, {"enable", "--password", password}, {"enable", "--cert", "cert.pem"}} {
		// Silence usage to keep a deliberately invalid argv out of test output.
		cmd := webCmd()
		cmd.SetArgs(args)
		cmd.SetIn(strings.NewReader(""))
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		if err := cmd.Execute(); err == nil {
			t.Errorf("accepted invalid option %s", args[1])
		}
	}
	if _, err := run("weak\n", "enable"); err == nil {
		t.Fatal("weak password accepted")
	}
	if _, err := os.Stat(filepath.Join(home, "config.toml")); !os.IsNotExist(err) {
		t.Fatalf("created config before validation: %v", err)
	}
	out, err := run(password+"\n", "enable", "--user", "owner")
	if err != nil || !strings.Contains(out, "https://127.0.0.1:7718") || !strings.Contains(out, "Certificate SHA-256") {
		t.Fatalf("enable: %v, %s", err, out)
	}
	path := filepath.Join(home, "config.toml")
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte(password)) {
		t.Fatalf("invalid config: %v", err)
	}
	cfg, err := config.Load(path)
	if err != nil || cfg.Validate() != nil || !cfg.Web.Enabled {
		t.Fatalf("invalid enabled config: %v", err)
	}
	if out, err := run("", "status"); err != nil || !strings.Contains(out, "user owner") {
		t.Fatalf("status: %v, %s", err, out)
	}
	if _, err = run("", "disable"); err != nil {
		t.Fatal(err)
	}
	cfg, err = config.Load(path)
	if err != nil || cfg.Web.Enabled {
		t.Fatalf("disable: %v", err)
	}
}
