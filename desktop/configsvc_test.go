package desktop

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/protocol"
)

// writeTestConfig isolates $LOLA_HOME to a temp dir and seeds a minimal VALID
// config.toml there, so the ConfigService methods below exercise the real
// load → mutate → Validate → atomic Save path without touching the operator's
// own ~/.lola. No daemon listens on that home's socket; saveConfig's reload is
// best-effort and its dial failure is expected.
func writeTestConfig(t *testing.T, body string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("LOLA_HOME", home)
	path := filepath.Join(home, "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const minimalConfig = "[defaults]\nglobal_cap = 4\nconcurrency_cap = 2\n"

func TestUseHomebrewPHPOverridesOnlyTheFailedProjectHook(t *testing.T) {
	path := writeTestConfig(t, minimalConfig+`post_create = ["first", "composer install", "last"]
[[project]]
name = "nori"
path = "/repo/nori"
[[project]]
name = "other"
path = "/repo/other"
`)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "brew"), []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	svc := &ConfigService{}
	if err := svc.UseHomebrewPHP("nori", "8.5; nope", ""); err == nil {
		t.Fatal("accepted an invalid version")
	}
	if err := svc.UseHomebrewPHP("nori", "8.5", ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.UseHomebrewPHP("nori", "8.4", ""); err == nil {
		t.Fatal("stale action rewrote the new hook")
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.ProjectByName("nori")
	want := []string{"first", "brew install shivammathur/php/php@8.5", `PATH="$(brew --prefix shivammathur/php/php@8.5)/bin:$PATH" composer install`, "last"}
	if p.Inherits.PostCreate || !reflect.DeepEqual(p.PostCreate, want) {
		t.Fatalf("nori hook = %v", p.PostCreate)
	}
	other := cfg.ProjectByName("other")
	if !other.Inherits.PostCreate || !reflect.DeepEqual(other.PostCreate, []string{"first", "composer install", "last"}) {
		t.Fatalf("other hook = %v", other.PostCreate)
	}
	if err := svc.UseHomebrewPHP("nori", "8.6", "8.5"); err != nil {
		t.Fatal(err)
	}
	cfg, err = config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	revised := cfg.ProjectByName("nori").PostCreate
	if len(revised) != len(want) || !strings.Contains(revised[1], "php@8.6") || !strings.Contains(revised[2], "php@8.6") {
		t.Fatalf("revised hooks = %v", revised)
	}
}

func TestSaveSettingsWithInactiveUnfinishedPickup(t *testing.T) {
	path := writeTestConfig(t, minimalConfig+`dedup_mode = "label"
[[project]]
name = "getvouchers"
path = "/repo/getvouchers"
team_id = "team"
enabled = false
[[project]]
name = "fairu-mesh"
path = "/repo/fairu-mesh"
team_id = "team"
match_labels = ["ready"]
enabled = false
`)
	svc := &ConfigService{}
	dto, err := svc.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	dto.NotifyDesktop = !dto.NotifyDesktop
	if err := svc.SaveSettings(dto); err != nil {
		t.Fatalf("unrelated save blocked by inactive pickup: %v", err)
	}
	saved, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Notify.Desktop != dto.NotifyDesktop {
		t.Fatal("settings were not saved")
	}
	for _, p := range saved.Projects {
		if p.Enabled || p.DedupMode != "label" || !p.Inherits.DedupMode || p.OnSentSetLabel != "" {
			t.Fatalf("save rewrote pickup settings: %+v", p)
		}
	}
	if got := saved.ProjectByName("fairu-mesh").MatchLabels; !reflect.DeepEqual(got, []string{"ready"}) {
		t.Fatalf("lost explicit labels: %v", got)
	}
	// Enabling the incomplete project still fails; no invalid config is written.
	project, err := svc.GetProject("getvouchers")
	if err != nil {
		t.Fatal(err)
	}
	project.Enabled = true
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveProject(project); err == nil {
		t.Fatal("enabled incomplete pickup")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("invalid save changed config")
	}
}

func TestSaveAISettingsWithDefaultSandboxImage(t *testing.T) {
	path := writeTestConfig(t, minimalConfig)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Projects = []config.Project{
		{Name: "sushi-dev-website", Path: "/repo/website", Sandbox: config.SandboxDocker},
		{Name: "lola", Path: "/repo/lola", Sandbox: config.SandboxDocker},
	}
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	svc := &ConfigService{}
	dto, err := svc.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	profile := config.DefaultAIProvider("claude")
	profile.Enabled = true
	dto.AI = map[string]config.AIProvider{"claude": profile}
	if err := svc.SaveSettings(dto); err != nil {
		t.Fatalf("save AI settings with default sandbox: %v", err)
	}
	saved, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, enabled := saved.AIProfile("claude", "resolve"); !enabled {
		t.Fatal("AI profile was not saved")
	}
	for i := range saved.Projects {
		if !saved.Projects[i].Sandboxed() || saved.SandboxImageFor(&saved.Projects[i]) != config.DefaultSandboxImage() {
			t.Fatal("sandbox defaults were lost")
		}
	}
}

func TestEnvRoundTrip(t *testing.T) {
	lines := []string{"A=1", "B=two=with=eq", "C=", "URL=http://localhost:$LOLA_PORT/${LOLA_PORT_2}x"}
	m, err := linesToEnv(lines)
	if err != nil {
		t.Fatalf("linesToEnv: %v", err)
	}
	if m["A"] != "1" || m["B"] != "two=with=eq" || m["C"] != "" || m["URL"] != "http://localhost:{{.Port}}/{{.Port2}}x" {
		t.Fatalf("env map = %+v", m)
	}
	// envToLines is sorted and stable.
	got := envToLines(m)
	want := []string{"A=1", "B=two=with=eq", "C=", "URL=http://localhost:$LOLA_PORT/${LOLA_PORT_2}x"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("envToLines = %v, want %v", got, want)
	}
}

func TestLinesToEnvRejectsBadLine(t *testing.T) {
	if _, err := linesToEnv([]string{"NOEQUALS"}); err == nil {
		t.Fatal("want error for a line without '='")
	}
}

func TestLinesToEnvSkipsBlank(t *testing.T) {
	m, err := linesToEnv([]string{"  ", "", "K=v"})
	if err != nil {
		t.Fatalf("linesToEnv: %v", err)
	}
	if len(m) != 1 || m["K"] != "v" {
		t.Fatalf("map = %+v", m)
	}
}

func TestEnvToLinesEmpty(t *testing.T) {
	if got := envToLines(nil); got != nil {
		t.Fatalf("want nil for empty map, got %v", got)
	}
}

func TestNonEmpty(t *testing.T) {
	got := nonEmpty([]string{"a", "", "  ", "b"})
	if !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("nonEmpty = %v", got)
	}
}

// Themes mirrors config.UIThemes exactly, so the settings form can enumerate
// the accepted identifiers instead of hardcoding a list that could drift and
// start writing configs Validate rejects.
func TestThemesMirrorsConfig(t *testing.T) {
	got := (&ConfigService{}).Themes()
	if !reflect.DeepEqual(got, config.UIThemes) {
		t.Fatalf("Themes() = %v, want %v", got, config.UIThemes)
	}
	// A copy, not the package slice: a frontend-bound method must not hand out
	// mutable access to package state.
	got[0] = "mutated"
	if config.UIThemes[0] == "mutated" {
		t.Fatal("Themes() aliased config.UIThemes")
	}
}

// A config with no [ui] table reports the effective default rather than "".
func TestGetThemeDefaultsWhenUnset(t *testing.T) {
	writeTestConfig(t, minimalConfig)
	if got := (&ConfigService{}).GetTheme(); got != config.DefaultUITheme {
		t.Fatalf("GetTheme() = %q, want %q", got, config.DefaultUITheme)
	}
}

// GetTheme reads an explicitly-configured theme back.
func TestGetThemeReadsExplicit(t *testing.T) {
	writeTestConfig(t, minimalConfig+"\n[ui]\ntheme = \"catppuccin-latte\"\n")
	if got := (&ConfigService{}).GetTheme(); got != "catppuccin-latte" {
		t.Fatalf("GetTheme() = %q, want catppuccin-latte", got)
	}
}

// SetTheme persists through the shared save path and is readable back, for
// every identifier the config package accepts.
func TestSetThemePersists(t *testing.T) {
	for _, theme := range config.UIThemes {
		t.Run(theme, func(t *testing.T) {
			path := writeTestConfig(t, minimalConfig)
			s := &ConfigService{}
			if err := s.SetTheme(theme); err != nil {
				t.Fatalf("SetTheme(%q): %v", theme, err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), "theme = \""+theme+"\"") {
				t.Errorf("config should carry the theme, got:\n%s", data)
			}
			if got := s.GetTheme(); got != theme {
				t.Errorf("GetTheme() = %q, want %q", got, theme)
			}
		})
	}
}

// An unknown identifier is rejected by config.Validate before anything is
// written — the file must be left exactly as it was.
func TestSetThemeRejectsUnknown(t *testing.T) {
	path := writeTestConfig(t, minimalConfig)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	err = (&ConfigService{}).SetTheme("dracula")
	if err == nil {
		t.Fatal("SetTheme should reject an unknown theme")
	}
	if !strings.Contains(err.Error(), "ui.theme") {
		t.Errorf("error should name the key, got: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Errorf("a rejected theme must not touch the file:\n before: %s\n after: %s", before, after)
	}
}

// An empty name clears the key, dropping the [ui] table and restoring the
// default — the reset path.
func TestSetThemeEmptyClears(t *testing.T) {
	path := writeTestConfig(t, minimalConfig+"\n[ui]\ntheme = \"catppuccin-latte\"\n")
	s := &ConfigService{}
	if err := s.SetTheme(""); err != nil {
		t.Fatalf("SetTheme(\"\"): %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "[ui]") {
		t.Errorf("clearing the theme should drop the [ui] table, got:\n%s", data)
	}
	if got := s.GetTheme(); got != config.DefaultUITheme {
		t.Errorf("GetTheme() after clear = %q, want %q", got, config.DefaultUITheme)
	}
}

// SaveSettings must not touch [ui]: the theme has a single writer (SetTheme),
// so a settings commit can never clobber it.
func TestSaveSettingsPreservesTheme(t *testing.T) {
	writeTestConfig(t, minimalConfig+"\n[ui]\ntheme = \"catppuccin-frappe\"\n")
	s := &ConfigService{}
	dto, err := s.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	dto.GlobalCap = 7
	if err := s.SaveSettings(dto); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if got := s.GetTheme(); got != "catppuccin-frappe" {
		t.Fatalf("theme after SaveSettings = %q, want catppuccin-frappe", got)
	}
}

// remoteRelay is the inverse of RelayOff: absent reads as on, an untouched
// settings commit keeps it on, and switching it off persists `relay = false`
// and reads back off.
func TestSaveSettingsRemoteRelay(t *testing.T) {
	path := writeTestConfig(t, minimalConfig)
	s := &ConfigService{}
	dto, err := s.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if !dto.RemoteRelay {
		t.Fatal("an absent [remote].relay must read as on")
	}
	if err := s.SaveSettings(dto); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "relay = false") {
		t.Fatalf("an untouched relay must stay on:\n%s", data)
	}

	dto.RemoteRelay = false
	if err := s.SaveSettings(dto); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "relay = false") {
		t.Fatalf("relay off must persist, got:\n%s", data)
	}
	back, err := s.GetSettings()
	if err != nil || back.RemoteRelay {
		t.Fatalf("GetSettings after relay off = %v, %v", back.RemoteRelay, err)
	}
}

func TestGetProjectNewIsBlank(t *testing.T) {
	s := &ConfigService{}
	dto, err := s.GetProject("")
	if err != nil {
		t.Fatalf("GetProject(\"\"): %v", err)
	}
	if !dto.IsNew {
		t.Fatal("expected IsNew for empty name")
	}
}

// A project setting can block an unrelated workspace reload. Both writes
// must survive, and both forms must identify the CLI used on the next restart.
func TestSaveWithOlderDaemon(t *testing.T) {
	const rejection = `config invalid, keeping previous: project "web": port_range must be "lo-hi" (e.g. "4100-4999"), got "auto"`
	daemon := startFakeDaemon(t, func(req protocol.Request) protocol.Response {
		return protocol.Response{Error: rejection}
	})
	path, err := config.DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(minimalConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LOLA_BIN", "/custom/bin/lola")
	check := func(err error) {
		t.Helper()
		for _, want := range []string{"Settings saved", "Update the Lola CLI and restart", "/custom/bin/lola (LOLA_BIN)", rejection} {
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("want %q in %v", want, err)
			}
		}
	}
	svc := &ConfigService{}
	project, err := svc.GetProject("")
	if err != nil {
		t.Fatal(err)
	}
	project.Name, project.Path, project.PortRange = "web", "/repo/web", "auto"
	check(svc.SaveProject(project))
	settings, err := svc.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.GlobalCap = 7
	check(svc.SaveSettings(settings))
	saved, _, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if p := saved.ProjectByName("web"); p == nil || p.PortRange != "auto" || saved.Defaults.GlobalCap != 7 {
		t.Fatal("lost saved project or workspace settings")
	}
	if got := daemon.requests(); len(got) != 2 || got[0].Cmd != "reload" || got[1].Cmd != "reload" {
		t.Fatalf("unexpected daemon actions: %v", got)
	}
}

func TestReloadRejectionHint(t *testing.T) {
	isolatePATH(t)
	fakeBundle(t, true)
	path := writeTestConfig(t, minimalConfig)
	const msg = "config invalid, keeping previous: unrecognized future setting"
	if got := reloadRejectionHint(path, msg); !strings.Contains(got, "bundled") {
		t.Fatalf("missing bundled restart guidance: %q", got)
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	cli := filepath.Join(dir, "lola")
	if err := os.Symlink(bundledLolaPath(), cli); err != nil {
		t.Fatal(err)
	}
	if got := reloadRejectionHint(path, msg); !strings.Contains(got, "bundled") {
		t.Fatalf("bundled CLI linked on PATH should only need a restart: %q", got)
	}
	if got := reloadRejectionHint(path, "config.toml kept changing during reload"); got != "" {
		t.Errorf("unrelated reload failure blamed on CLI: %q", got)
	}
	for _, body := range []string{"broken = [", "[[project]]\nname = 'web'\n"} {
		if got := reloadRejectionHint(writeTestConfig(t, body), msg); got != "" {
			t.Errorf("invalid file blamed on CLI: %q", got)
		}
	}
	if got := reloadRejectionHint(filepath.Join(t.TempDir(), "missing"), msg); got != "" {
		t.Errorf("missing file blamed on CLI: %q", got)
	}
}

func TestSaveReloadResponses(t *testing.T) {
	for _, tc := range []struct {
		reply     protocol.Response
		wantError bool
	}{
		{protocol.Response{OK: true}, false},
		{protocol.Response{Error: `unknown cmd "reload"`}, false},
		{protocol.Response{Error: "config.toml kept changing during reload, keeping previous; try again"}, true},
	} {
		startFakeDaemon(t, func(protocol.Request) protocol.Response { return tc.reply })
		cfg, path, err := loadConfig()
		if err != nil {
			t.Fatal(err)
		}
		cfg.Defaults.GlobalCap = 4
		err = saveConfig(cfg, path)
		if (err != nil) != tc.wantError || err != nil && !strings.Contains(err.Error(), tc.reply.Error) {
			t.Errorf("reply %+v: %v", tc.reply, err)
		}
	}
}

// A project has two names: `label` is display-only, `name` is the id baked into
// worktree paths and tmux session names. SaveProject owns the id's final shape.
func TestSaveProjectSlugsIDAndKeepsLabel(t *testing.T) {
	writeTestConfig(t, minimalConfig)
	s := &ConfigService{}

	dto, err := s.GetProject("")
	if err != nil {
		t.Fatalf("GetProject(\"\"): %v", err)
	}
	dto.Name = "Nori App" // a client that skipped the frontend slug
	dto.Label = "Nori App"
	dto.Path = t.TempDir()
	dto.CycleMode = "none"
	dto.AssigneeMode = "anyone"
	if err := s.SaveProject(dto); err != nil {
		t.Fatalf("SaveProject: %v", err)
	}

	cfg, _, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.ProjectByName("nori-app")
	if p == nil {
		t.Fatalf("project not saved under the slugged id; got %+v", cfg.Projects)
	}
	if p.Label != "Nori App" {
		t.Errorf("Label = %q, want the verbatim label", p.Label)
	}
}

// A label identical to the id carries nothing and is dropped, so the file never
// grows a redundant key.
func TestSaveProjectDropsRedundantLabel(t *testing.T) {
	writeTestConfig(t, minimalConfig)
	s := &ConfigService{}

	dto, _ := s.GetProject("")
	dto.Name, dto.Label, dto.Path = "web", "web", t.TempDir()
	dto.CycleMode, dto.AssigneeMode = "none", "anyone"
	if err := s.SaveProject(dto); err != nil {
		t.Fatalf("SaveProject: %v", err)
	}
	cfg, _, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if l := cfg.ProjectByName("web").Label; l != "" {
		t.Errorf("Label = %q, want it dropped as redundant", l)
	}
}

// An id that slugs to nothing is refused with a message explaining the
// label -> id relationship, rather than writing an unusable project.
func TestSaveProjectRejectsUnsluggableID(t *testing.T) {
	writeTestConfig(t, minimalConfig)
	s := &ConfigService{}

	dto, _ := s.GetProject("")
	dto.Name, dto.Path = "日本語", t.TempDir()
	err := s.SaveProject(dto)
	if err == nil {
		t.Fatal("SaveProject accepted a name with no usable id")
	}
	if !strings.Contains(err.Error(), "project id is required") {
		t.Errorf("err = %v, want the id requirement", err)
	}
}

// An EXISTING project whose id is not on disk means the rename that should have
// preceded the save did not happen. Appending would fork the project in two, so
// the save must refuse.
func TestSaveProjectRefusesToForkOnUnknownID(t *testing.T) {
	writeTestConfig(t, minimalConfig+"\n[[project]]\nname = \"web\"\npath = \"/tmp/web\"\n")
	s := &ConfigService{}

	dto, err := s.GetProject("web")
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	dto.Name = "web-two" // renamed in the form, but no daemon rename ran
	if err := s.SaveProject(dto); err == nil {
		t.Fatal("SaveProject silently created a second project instead of refusing")
	}
	cfg, _, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Projects) != 1 {
		t.Errorf("projects = %d, want the original one untouched", len(cfg.Projects))
	}
}

// A directory that is not a checkout still yields a usable suggestion: the
// derived facts are empty (fail-closed) but the id/label the form prefills come
// from the folder name, so the pick is never wasted.
func TestInspectPathOnPlainDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nori-app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	got := (&ConfigService{}).InspectPath(dir)
	if got.IsRepo {
		t.Errorf("isRepo = true for %q, want false", dir)
	}
	if got.Path != dir {
		t.Errorf("path = %q, want the directory as given", got.Path)
	}
	if got.Repo != "" || got.DefaultBranch != "" {
		t.Errorf("repo/branch = %q/%q, want both empty (fail closed)", got.Repo, got.DefaultBranch)
	}
	if got.Branches == nil {
		t.Error("branches must marshal as [] rather than null")
	}
	if got.SuggestedLabel != "Nori App" || got.SuggestedID != "nori-app" {
		t.Errorf("suggestion = %q/%q, want Nori App/nori-app", got.SuggestedLabel, got.SuggestedID)
	}
}

// An empty path is answered, not errored: the form calls this on every blur.
func TestInspectPathEmpty(t *testing.T) {
	got := (&ConfigService{}).InspectPath("")
	if got.IsRepo || got.Path != "" || got.SuggestedID != "" {
		t.Errorf("InspectPath(\"\") = %+v, want the zero answer", got)
	}
}

// --- [linear] API key -------------------------------------------------------
//
// The key was settable only in the first-run wizard: neither this app's settings
// nor the TUI's had a field for it, so a hand-written config could never gain
// one and rotating a key meant editing the Keychain by hand — while a daemon
// without a key fails every poll.

// stubDesktopKeychain replaces the keychain write and records what it received.
func stubDesktopKeychain(t *testing.T, fail bool) *struct{ service, key string } {
	t.Helper()
	got := &struct{ service, key string }{}
	orig := storeLinearKey
	storeLinearKey = func(service, key string) error {
		got.service, got.key = service, key
		if fail {
			return errors.New("keychain unavailable")
		}
		return nil
	}
	t.Cleanup(func() { storeLinearKey = orig })
	return got
}

func TestSetLinearKeyStoresToKeychainAndNamesTheSource(t *testing.T) {
	path := writeTestConfig(t, minimalConfig)
	kc := stubDesktopKeychain(t, false)
	svc := &ConfigService{}

	msg, err := svc.SetLinearKey("  lin_api_secret  ")
	if err != nil {
		t.Fatalf("SetLinearKey: %v", err)
	}
	if kc.service != setupKeychainService || kc.key != "lin_api_secret" {
		t.Errorf("keychain got service=%q key=%q; the key must be trimmed", kc.service, kc.key)
	}
	if !strings.Contains(msg, "Keychain") {
		t.Errorf("message must say where the key went, got %q", msg)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Linear.APIKeyKeychain != setupKeychainService {
		t.Errorf("api_key_keychain = %q, want %q", cfg.Linear.APIKeyKeychain, setupKeychainService)
	}
	// The value must never reach the file — that is what the keychain is for.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "lin_api_secret") {
		t.Fatalf("the key leaked into config.toml:\n%s", raw)
	}
}

// Rotating from an env-var config to a keychain one must not leave BOTH sources
// named: the stale env var would keep winning or confusing the doctor.
func TestSetLinearKeyClearsTheEnvSourceOnRotation(t *testing.T) {
	path := writeTestConfig(t, minimalConfig+"\n[linear]\napi_key_env = \"OLD_VAR\"\n")
	stubDesktopKeychain(t, false)

	if _, err := (&ConfigService{}).SetLinearKey("lin_api_new"); err != nil {
		t.Fatalf("SetLinearKey: %v", err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Linear.APIKeyEnv != "" {
		t.Errorf("api_key_env = %q, want it cleared once the keychain holds the key", cfg.Linear.APIKeyEnv)
	}
}

// No keychain must still leave a WORKING configuration, and say what the user
// has left to do.
func TestSetLinearKeyFallsBackToEnvVar(t *testing.T) {
	path := writeTestConfig(t, minimalConfig)
	stubDesktopKeychain(t, true)

	msg, err := (&ConfigService{}).SetLinearKey("lin_api_secret")
	if err != nil {
		t.Fatalf("SetLinearKey: %v", err)
	}
	if !strings.Contains(msg, setupEnvVar) {
		t.Errorf("message must name the env var to export, got %q", msg)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Linear.APIKeyEnv != setupEnvVar {
		t.Errorf("api_key_env = %q, want %q", cfg.Linear.APIKeyEnv, setupEnvVar)
	}
}

func TestSetLinearKeyRejectsEmpty(t *testing.T) {
	writeTestConfig(t, minimalConfig)
	stubDesktopKeychain(t, false)
	if _, err := (&ConfigService{}).SetLinearKey("   "); err == nil {
		t.Fatal("SetLinearKey(\"   \") must fail rather than write a blank key")
	}
}

func TestLinearKeyStatusReportsSourceWithoutTheValue(t *testing.T) {
	writeTestConfig(t, minimalConfig+"\n[linear]\napi_key_env = \"LOLA_TEST_LINEAR_KEY\"\n")
	t.Setenv("LOLA_TEST_LINEAR_KEY", "lin_api_secret")

	st := (&ConfigService{}).LinearKeyStatus()
	if !st.Configured || !st.Resolvable {
		t.Fatalf("status = %+v, want configured and resolvable", st)
	}
	if !strings.Contains(st.Source, "LOLA_TEST_LINEAR_KEY") {
		t.Errorf("source = %q, want the env var named", st.Source)
	}
	// Secret discipline: nothing in the DTO may carry the key itself.
	if strings.Contains(st.Source+st.Detail, "lin_api_secret") {
		t.Fatalf("the key value leaked into the status DTO: %+v", st)
	}
}

// A config naming a source that yields nothing is the exact silent failure the
// app exists to surface: configured, but not resolvable.
func TestLinearKeyStatusReportsAnUnreadableSource(t *testing.T) {
	writeTestConfig(t, minimalConfig+"\n[linear]\napi_key_env = \"LOLA_TEST_MISSING_KEY\"\n")
	t.Setenv("LOLA_TEST_MISSING_KEY", "")

	st := (&ConfigService{}).LinearKeyStatus()
	if !st.Configured {
		t.Errorf("status = %+v, want configured", st)
	}
	if st.Resolvable {
		t.Errorf("status = %+v, want NOT resolvable", st)
	}
	if st.Detail == "" {
		t.Error("an unresolvable key must explain why")
	}
}

func TestLinearKeyStatusWithNoSource(t *testing.T) {
	writeTestConfig(t, minimalConfig)
	st := (&ConfigService{}).LinearKeyStatus()
	if st.Configured || st.Resolvable {
		t.Fatalf("status = %+v, want neither configured nor resolvable", st)
	}
}

// --- groups & layout ---------------------------------------------------------

const twoProjectConfig = `[defaults]
global_cap = 4

[[project]]
name = "okane"
path = "/tmp/okane"

[[project]]
name = "lola"
path = "/tmp/lola"
`

func TestAddGroupSlugsAndDedupes(t *testing.T) {
	path := writeTestConfig(t, minimalConfig)
	s := &ConfigService{}

	name, err := s.AddGroup("Client Work")
	if err != nil {
		t.Fatalf("AddGroup: %v", err)
	}
	if name != "client-work" {
		t.Fatalf("id = %q", name)
	}
	// A second folder a human would also call "Client Work" must coexist, not
	// silently replace the first.
	second, err := s.AddGroup("Client Work")
	if err != nil {
		t.Fatalf("AddGroup 2: %v", err)
	}
	if second != "client-work-2" {
		t.Fatalf("second id = %q", second)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Groups) != 2 || cfg.Groups[0].Label != "Client Work" {
		t.Fatalf("groups = %+v", cfg.Groups)
	}
}

// A new folder lands at the END of the top-level list — after the ungrouped
// projects and the folders already there — so adding one moves no existing row.
func TestAddGroupLandsLast(t *testing.T) {
	path := writeTestConfig(t, twoProjectConfig)
	s := &ConfigService{}
	if _, err := s.AddGroup("clients"); err != nil {
		t.Fatalf("AddGroup: %v", err)
	}
	if _, err := s.AddGroup("internal"); err != nil {
		t.Fatalf("AddGroup: %v", err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Groups[0].Position != 2 || cfg.Groups[1].Position != 3 {
		t.Fatalf("positions = %d, %d", cfg.Groups[0].Position, cfg.Groups[1].Position)
	}
}

// Filing a project is the sidebar's job (drag it onto the folder), so the form
// must leave Project.Group alone rather than carry a stale copy of it.
func TestSaveProjectLeavesTheGroupAlone(t *testing.T) {
	path := writeTestConfig(t, twoProjectConfig)
	s := &ConfigService{}
	if _, err := s.AddGroup("clients"); err != nil {
		t.Fatalf("AddGroup: %v", err)
	}
	if err := s.SetProjectLayout(ProjectLayoutDTO{
		Groups:   []GroupDTO{{Name: "clients", Position: 1}},
		Projects: []ProjectPlacementDTO{{Name: "okane", Group: "clients"}, {Name: "lola"}},
	}); err != nil {
		t.Fatalf("SetProjectLayout: %v", err)
	}
	dto, err := s.GetProject("okane")
	if err != nil {
		t.Fatal(err)
	}
	dto.Label = "Okane renamed"
	dto.InitialGroup = "stale-group"
	if err := s.SaveProject(dto); err != nil {
		t.Fatalf("SaveProject: %v", err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.ProjectByName("okane")
	if p.Group != "clients" {
		t.Fatalf("group = %q, want clients", p.Group)
	}
	if p.Label != "Okane renamed" {
		t.Fatalf("label = %q", p.Label)
	}
}

func TestSaveProjectFromGroupMenu(t *testing.T) {
	path := writeTestConfig(t, minimalConfig+"\n[[group]]\nname = \"clients\"\ncollapsed = true\n")
	s := &ConfigService{}
	dto, err := s.GetProject("")
	if err != nil {
		t.Fatal(err)
	}
	dto.Name, dto.Path, dto.InitialGroup = "web", t.TempDir(), "removed-group"
	if err := s.SaveProject(dto); err == nil {
		t.Fatal("saved project after its destination group was removed")
	}
	dto.InitialGroup = "clients"
	if err := s.SaveProject(dto); err != nil {
		t.Fatal(err)
	}
	dto.Label = "duplicate"
	if err := s.SaveProject(dto); err == nil {
		t.Fatal("accepted an existing project id from the group menu")
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if p := cfg.ProjectByName("web"); p == nil || p.Group != "clients" || p.Label == "duplicate" {
		t.Fatalf("saved project = %+v", p)
	}
	if cfg.GroupByName("clients").Collapsed {
		t.Fatal("new project hidden in collapsed group")
	}
}

// A label that already IS its id carries nothing, so it is not written — the
// same rule SaveProject applies to a project's label.
func TestAddGroupOmitsRedundantLabel(t *testing.T) {
	path := writeTestConfig(t, minimalConfig)
	s := &ConfigService{}
	if _, err := s.AddGroup("clients"); err != nil {
		t.Fatalf("AddGroup: %v", err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Groups[0].Label != "" {
		t.Fatalf("label = %q, want empty", cfg.Groups[0].Label)
	}
}

func TestAddGroupRejectsEmptyName(t *testing.T) {
	writeTestConfig(t, minimalConfig)
	s := &ConfigService{}
	if _, err := s.AddGroup("   /// "); err == nil {
		t.Fatal("want an error for a label that slugs to nothing")
	}
}

func TestRemoveGroupUngroupsItsProjects(t *testing.T) {
	path := writeTestConfig(t, twoProjectConfig)
	s := &ConfigService{}
	if _, err := s.AddGroup("clients"); err != nil {
		t.Fatalf("AddGroup: %v", err)
	}
	if err := s.SetProjectLayout(ProjectLayoutDTO{
		Groups: []GroupDTO{{Name: "clients", Position: 1}},
		Projects: []ProjectPlacementDTO{
			{Name: "okane", Group: "clients"},
			{Name: "lola"},
		},
	}); err != nil {
		t.Fatalf("SetProjectLayout: %v", err)
	}
	if err := s.RemoveGroup("clients"); err != nil {
		t.Fatalf("RemoveGroup: %v", err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Groups) != 0 {
		t.Fatalf("groups = %+v", cfg.Groups)
	}
	// Deleting a folder must never cost a project.
	if len(cfg.Projects) != 2 {
		t.Fatalf("projects = %+v", cfg.Projects)
	}
	if cfg.Projects[0].Group != "" {
		t.Fatalf("project still filed under %q", cfg.Projects[0].Group)
	}
}

func TestRenameGroupChangesLabelOnly(t *testing.T) {
	path := writeTestConfig(t, minimalConfig)
	s := &ConfigService{}
	if _, err := s.AddGroup("clients"); err != nil {
		t.Fatalf("AddGroup: %v", err)
	}
	if err := s.RenameGroup("clients", "Client Work"); err != nil {
		t.Fatalf("RenameGroup: %v", err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Groups[0].Name != "clients" || cfg.Groups[0].Label != "Client Work" {
		t.Fatalf("group = %+v", cfg.Groups[0])
	}
	if err := s.RenameGroup("nope", "x"); err == nil {
		t.Fatal("want an error renaming a group that does not exist")
	}
}

func TestSetGroupCollapsedPersists(t *testing.T) {
	path := writeTestConfig(t, minimalConfig)
	s := &ConfigService{}
	if _, err := s.AddGroup("clients"); err != nil {
		t.Fatalf("AddGroup: %v", err)
	}
	if err := s.SetGroupCollapsed("clients", true); err != nil {
		t.Fatalf("SetGroupCollapsed: %v", err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Groups[0].Collapsed {
		t.Fatal("collapse did not persist")
	}
	if err := s.SetGroupCollapsed("nope", true); err == nil {
		t.Fatal("want an error for a group that does not exist")
	}
}

func TestSetGroupsCollapsedTogether(t *testing.T) {
	path := writeTestConfig(t, minimalConfig+"\n[[group]]\nname = \"a\"\n[[group]]\nname = \"b\"\n")
	s := &ConfigService{}
	if err := s.SetGroupsCollapsed([]string{"a", "b"}, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetGroupsCollapsed([]string{"a", "missing"}, false); err == nil {
		t.Fatal("expected stale group to fail the whole write")
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Groups[0].Collapsed || !cfg.Groups[1].Collapsed {
		t.Fatal("expected both groups to remain collapsed")
	}
}

func TestSetProjectLayoutReordersAndFiles(t *testing.T) {
	path := writeTestConfig(t, twoProjectConfig)
	s := &ConfigService{}
	if _, err := s.AddGroup("clients"); err != nil {
		t.Fatalf("AddGroup: %v", err)
	}
	if err := s.SetProjectLayout(ProjectLayoutDTO{
		Groups: []GroupDTO{{Name: "clients", Position: 1, Collapsed: true}},
		Projects: []ProjectPlacementDTO{
			{Name: "lola"},
			{Name: "okane", Group: "clients"},
		},
	}); err != nil {
		t.Fatalf("SetProjectLayout: %v", err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	// The [[project]] array order IS the render order, in this app and the TUI.
	if cfg.Projects[0].Name != "lola" || cfg.Projects[1].Name != "okane" {
		t.Fatalf("order = %q, %q", cfg.Projects[0].Name, cfg.Projects[1].Name)
	}
	if cfg.Projects[1].Group != "clients" {
		t.Fatalf("group = %q", cfg.Projects[1].Group)
	}
	if !cfg.Groups[0].Collapsed {
		t.Fatal("collapse from the layout was dropped")
	}
	// The folder's PLACE among the top-level rows rides the layout too — it is
	// what lets a folder sit between two projects rather than below them.
	if cfg.Groups[0].Position != 1 {
		t.Fatalf("position = %d, want 1", cfg.Groups[0].Position)
	}
	// Everything else about the project survives a pure arrangement change.
	if cfg.Projects[1].Path != "/tmp/okane" {
		t.Fatalf("path = %q", cfg.Projects[1].Path)
	}
}

// The layout is computed by a drag handler against a snapshot that may be a
// reload behind. Anything but an exact permutation is refused whole, so a stale
// layout can neither resurrect a removed project nor drop an unknown one.
func TestSetProjectLayoutRefusesStaleLayouts(t *testing.T) {
	path := writeTestConfig(t, twoProjectConfig)
	s := &ConfigService{}

	cases := []struct {
		name string
		dto  ProjectLayoutDTO
	}{
		{"missing a project", ProjectLayoutDTO{Projects: []ProjectPlacementDTO{{Name: "lola"}}}},
		{"names an unknown project", ProjectLayoutDTO{Projects: []ProjectPlacementDTO{
			{Name: "lola"}, {Name: "ghost"},
		}}},
		{"repeats a project", ProjectLayoutDTO{Projects: []ProjectPlacementDTO{
			{Name: "lola"}, {Name: "lola"},
		}}},
		{"names an unknown group", ProjectLayoutDTO{Projects: []ProjectPlacementDTO{
			{Name: "lola", Group: "ghost"}, {Name: "okane"},
		}}},
		{"names an unknown group table", ProjectLayoutDTO{
			Groups:   []GroupDTO{{Name: "ghost"}},
			Projects: []ProjectPlacementDTO{{Name: "lola"}, {Name: "okane"}},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := s.SetProjectLayout(tc.dto); err == nil {
				t.Fatal("want an error")
			}
			cfg, err := config.Load(path)
			if err != nil {
				t.Fatal(err)
			}
			// Refused means NOTHING was written.
			if len(cfg.Projects) != 2 || cfg.Projects[0].Name != "okane" {
				t.Fatalf("config was mutated: %+v", cfg.Projects)
			}
		})
	}
}

// --- stacks ------------------------------------------------------------------

// A stack is created empty from a label, as a kind=stack project with no
// checkout; a second stack the same id would produce is refused, not suffixed,
// because the id names its worktree folder and prefixes its session ids.
func TestCreateStack(t *testing.T) {
	path := writeTestConfig(t, twoProjectConfig)
	s := &ConfigService{}
	name, err := s.CreateStack("Nori App")
	if err != nil {
		t.Fatalf("CreateStack: %v", err)
	}
	if name != "nori-app" {
		t.Fatalf("id = %q", name)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	st := cfg.ProjectByName("nori-app")
	if st == nil || !st.IsStack() || st.Path != "" || st.Label != "Nori App" {
		t.Fatalf("stack = %+v", st)
	}
	if _, err := s.CreateStack("nori app"); err == nil {
		t.Fatal("a duplicate stack id was accepted")
	}
	if _, err := s.CreateStack("okane"); err == nil {
		t.Fatal("a stack shadowing a project id was accepted")
	}
	if _, err := s.CreateStack("  "); err == nil {
		t.Fatal("an empty stack name was accepted")
	}
}

// SetProjectStack moves membership only, and refuses everything that would
// make the config invalid or nest stacks.
func TestSetProjectStack(t *testing.T) {
	path := writeTestConfig(t, twoProjectConfig)
	s := &ConfigService{}
	if _, err := s.CreateStack("nori"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateStack("other"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProjectStack("okane", "nori"); err != nil {
		t.Fatalf("SetProjectStack: %v", err)
	}
	cfg, _ := config.Load(path)
	if got := cfg.ProjectByName("okane"); got.Stack != "nori" || got.Path != "/tmp/okane" {
		t.Fatalf("member = %+v", got)
	}
	for _, tc := range []struct{ project, stack string }{
		{"okane", "lola"}, // not a stack
		{"okane", "nope"}, // unknown stack
		{"nope", "nori"},  // unknown project
		{"other", "nori"}, // stacks do not nest
		{"nori", "nori"},  // nor contain themselves
	} {
		if err := s.SetProjectStack(tc.project, tc.stack); err == nil {
			t.Errorf("SetProjectStack(%q, %q) accepted", tc.project, tc.stack)
		}
	}
	if err := s.SetProjectStack("okane", ""); err != nil {
		t.Fatalf("leave: %v", err)
	}
	cfg, _ = config.Load(path)
	if got := cfg.ProjectByName("okane"); got.Stack != "" {
		t.Fatalf("still a member: %+v", got)
	}
}

// Removing a stack frees its members instead of leaving them pointing at a
// stack that is gone (which would fail validation and block the save).
func TestRemoveStackFreesMembers(t *testing.T) {
	path := writeTestConfig(t, twoProjectConfig)
	s := &ConfigService{}
	if _, err := s.CreateStack("nori"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProjectStack("okane", "nori"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveProject("nori"); err != nil {
		t.Fatalf("RemoveProject: %v", err)
	}
	cfg, _ := config.Load(path)
	if cfg.ProjectByName("nori") != nil || cfg.ProjectByName("okane").Stack != "" {
		t.Fatalf("projects = %+v", cfg.Projects)
	}
}

// The form round-trips kind/stack/labels: labels are trimmed, the stack is
// read-only, and a DTO without labels (an older client) leaves them alone.
func TestSaveProjectStackFields(t *testing.T) {
	writeTestConfig(t, twoProjectConfig)
	s := &ConfigService{}
	if _, err := s.CreateStack("nori"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProjectStack("okane", "nori"); err != nil {
		t.Fatal(err)
	}
	dto, err := s.GetProject("okane")
	if err != nil {
		t.Fatal(err)
	}
	if dto.Stack != "nori" || dto.Kind != "" || dto.Labels == nil || len(dto.Labels) != 0 {
		t.Fatalf("member dto = %+v", dto)
	}
	dto.Labels = []string{"apps/web", " "}
	dto.Stack = "" // the form cannot move membership
	if err := s.SaveProject(dto); err != nil {
		t.Fatalf("SaveProject: %v", err)
	}
	got, _ := s.GetProject("okane")
	if got.Stack != "nori" || !reflect.DeepEqual(got.Labels, []string{"apps/web"}) {
		t.Fatalf("after save = stack %q labels %#v", got.Stack, got.Labels)
	}
	got.Labels = nil
	if err := s.SaveProject(got); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.GetProject("okane"); len(again.Labels) != 1 {
		t.Fatalf("a DTO without labels wiped them: %#v", again.Labels)
	}
	st, _ := s.GetProject("nori")
	if st.Kind != config.ProjectKindStack {
		t.Fatalf("stack kind = %q", st.Kind)
	}
	if err := s.SaveProject(st); err != nil {
		t.Fatalf("saving the stack's own form: %v", err)
	}
	if again, _ := s.GetProject("nori"); again.Kind != config.ProjectKindStack {
		t.Fatal("saving a stack's form dropped its kind")
	}
}

func TestSystemAppearancePersistsAndRejectsWrongTags(t *testing.T) {
	path := writeTestConfig(t, minimalConfig)
	svc := &ConfigService{}
	want := AppearanceDTO{Theme: "catppuccin-mocha", FollowSystem: true, LightTheme: "one-light", DarkTheme: "lola-midnight"}
	if err := svc.SetAppearance(want); err != nil {
		t.Fatal(err)
	}
	if got := svc.GetAppearance(); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	before, _ := os.ReadFile(path)
	invalid := want
	invalid.LightTheme = "lola-midnight"
	if err := svc.SetAppearance(invalid); err == nil {
		t.Fatal("accepted dark palette in light slot")
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Fatal("rejected appearance changed config")
	}
	if err := svc.SetTheme("gruvbox-light"); err != nil {
		t.Fatal(err)
	}
	got := svc.GetAppearance()
	if got.FollowSystem || got.Theme != "gruvbox-light" || got.LightTheme != want.LightTheme || got.DarkTheme != want.DarkTheme {
		t.Fatalf("fixed switch lost pair: %+v", got)
	}
}

// Creating a stack from a parent folder: the scan marks a checkout that is
// already a project, and the create adds the rest as members and makes the
// configured one join, in one write.
func TestCreateStackFromFolder(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	parent := t.TempDir()
	for _, app := range []string{"api", "okane"} {
		dir := filepath.Join(parent, app)
		if out, err := exec.Command("git", "init", "-b", "main", dir).CombinedOutput(); err != nil {
			t.Fatalf("git init: %v\n%s", err, out)
		}
	}
	okanePath := filepath.Join(parent, "okane")
	path := writeTestConfig(t, "[defaults]\nglobal_cap = 4\n\n[[project]]\nname = \"okane\"\npath = \""+okanePath+"\"\n")
	s := &ConfigService{}

	scan := s.ScanStackFolder(parent)
	if len(scan.Apps) != 2 || scan.SuggestedLabel == "" {
		t.Fatalf("scan = %+v", scan)
	}
	if scan.Apps[0].Project != "" || scan.Apps[1].Project != "okane" || scan.Apps[1].Blocked != "" {
		t.Fatalf("apps = %+v", scan.Apps)
	}

	name, err := s.CreateStackFromFolder("Nori", scan.Apps)
	if err != nil {
		t.Fatalf("CreateStackFromFolder: %v", err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if st := cfg.ProjectByName(name); st == nil || !st.IsStack() {
		t.Fatalf("stack = %+v", st)
	}
	if api := cfg.ProjectByName("api"); api == nil || api.Stack != name || api.Path != canonicalPath(filepath.Join(parent, "api")) || api.DefaultBranch != "main" {
		t.Fatalf("api = %+v", api)
	}
	if ok := cfg.ProjectByName("okane"); ok.Stack != name {
		t.Fatalf("okane did not join: %+v", ok)
	}

	// The joined project now reads as blocked for a second stack.
	if again := s.ScanStackFolder(parent); again.Apps[1].Blocked == "" {
		t.Fatalf("member of a stack not blocked: %+v", again.Apps[1])
	}
}

func TestScanAndAddExistingStackMembers(t *testing.T) {
	parent := t.TempDir()
	for _, name := range []string{"api", "web", "other"} {
		if out, err := exec.Command("git", "init", "-b", "main", filepath.Join(parent, name)).CombinedOutput(); err != nil {
			t.Fatalf("git init: %v %s", err, out)
		}
	}
	path := writeTestConfig(t, fmt.Sprintf("[defaults]\nglobal_cap = 4\n[[project]]\nname = 'nori'\nkind = 'stack'\n[[project]]\nname = 'other-stack'\nkind = 'stack'\n[[project]]\nname = 'api'\nstack = 'nori'\npath = %q\n[[project]]\nname = 'other'\nstack = 'other-stack'\npath = %q\n", filepath.Join(parent, "api"), filepath.Join(parent, "other")))
	svc := &ConfigService{}
	for _, root := range []string{"", parent} {
		scan, err := svc.ScanStackMembers("nori", root)
		if err != nil {
			t.Fatal(err)
		}
		if len(scan.Apps) != 2 || scan.Apps[0].Project != "other" || scan.Apps[0].Blocked == "" || scan.Apps[1].Label != "Web" || scan.Apps[1].Blocked != "" {
			t.Fatalf("suggestions: %+v", scan.Apps)
		}
	}
	scan, _ := svc.ScanStackMembers("nori", parent)
	before, _ := os.ReadFile(path)
	if err := svc.AddStackMembersFromFolder("nori", scan.Apps); err == nil {
		t.Fatal("accepted another stack's member")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("failed addition saved partial membership")
	}
	if err := svc.AddStackMembersFromFolder("nori", scan.Apps[1:]); err != nil {
		t.Fatal(err)
	}
	again, err := svc.ScanStackMembers("nori", "")
	if err != nil || len(again.Apps) != 1 || again.Apps[0].Blocked == "" {
		t.Fatalf("rescan: %+v, %v", again, err)
	}
	if _, err := svc.ScanStackMembers("missing", parent); err == nil {
		t.Fatal("accepted unknown stack")
	}
	if _, err := svc.ScanStackMembers("nori", filepath.Join(parent, "missing")); err == nil {
		t.Fatal("unreadable folder presented as empty")
	}
}

// A checkout reached through a symlink is the SAME project as its real path,
// both ways round: the scan marks it configured (and blocked when it is in
// another stack), and the create joins it instead of adding a duplicate.
func TestCreateStackFromFolderResolvesSymlinks(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	real := filepath.Join(t.TempDir(), "web")
	if out, err := exec.Command("git", "init", "-b", "main", real).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	parent := t.TempDir()
	if err := os.Symlink(real, filepath.Join(parent, "web")); err != nil {
		t.Fatal(err)
	}
	// Configured under the LINK, as a hand-written config might be.
	link := filepath.Join(parent, "web")
	path := writeTestConfig(t, "[defaults]\nglobal_cap = 4\n\n[[project]]\nname = \"web\"\npath = \""+link+"\"\n")
	s := &ConfigService{}

	scan := s.ScanStackFolder(parent)
	if len(scan.Apps) != 1 || scan.Apps[0].Project != "web" {
		t.Fatalf("symlinked checkout not matched to its project: %+v", scan.Apps)
	}
	name, err := s.CreateStackFromFolder("Nori", scan.Apps)
	if err != nil {
		t.Fatalf("CreateStackFromFolder: %v", err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(cfg.Projects); n != 2 {
		t.Fatalf("projects = %d (%+v), want the stack plus the joined web", n, cfg.Projects)
	}
	if web := cfg.ProjectByName("web"); web.Stack != name || web.Path != link {
		t.Fatalf("web = %+v", web)
	}
	// Now in a stack: a second stack from the same folder sees it blocked.
	if again := s.ScanStackFolder(parent); again.Apps[0].Blocked == "" {
		t.Fatalf("membership bypassed through the symlink: %+v", again.Apps[0])
	}
}

// A member with labels must be able to leave its stack: labels only apply to
// a member, and keeping them made Validate refuse the write.
func TestLeavingAStackDropsMemberLabels(t *testing.T) {
	path := writeTestConfig(t, twoProjectConfig)
	s := &ConfigService{}
	if _, err := s.CreateStack("nori"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProjectStack("okane", "nori"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStackMemberLabels("nori", map[string][]string{"okane": {"apps/app"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProjectStack("okane", ""); err != nil {
		t.Fatalf("leave stack: %v", err)
	}
	cfg, _ := config.Load(path)
	if p := cfg.ProjectByName("okane"); p.Stack != "" || len(p.Labels) != 0 {
		t.Fatalf("okane = stack %q labels %q, want both empty", p.Stack, p.Labels)
	}
}

func TestRemoveStackKeepsOnlyTheCheckedMembers(t *testing.T) {
	path := writeTestConfig(t, twoProjectConfig)
	s := &ConfigService{}
	if _, err := s.CreateStack("nori"); err != nil {
		t.Fatal(err)
	}
	cfg, _ := config.Load(path)
	var names []string
	for _, p := range cfg.Projects {
		if !p.IsStack() {
			names = append(names, p.Name)
			if err := s.SetProjectStack(p.Name, "nori"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(names) < 2 {
		t.Fatalf("fixture needs two projects, got %v", names)
	}
	if err := s.SetStackMemberLabels("nori", map[string][]string{names[0]: {"apps/app"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveStack("nori", []string{"nope"}); err == nil {
		t.Fatal("keeping a non-member must be refused")
	}
	if err := s.RemoveStack("nori", []string{names[0]}); err != nil {
		t.Fatalf("RemoveStack: %v", err)
	}
	cfg, _ = config.Load(path)
	if cfg.ProjectByName("nori") != nil || cfg.ProjectByName(names[1]) != nil {
		t.Fatalf("stack and unchecked member must be gone: %+v", cfg.Projects)
	}
	if p := cfg.ProjectByName(names[0]); p == nil || p.Stack != "" || len(p.Labels) != 0 {
		t.Fatalf("kept member = %+v, want standalone with no labels", p)
	}
}

// A new project starts disabled: with no team it would poll nothing, and the
// form turns it on only once a team is chosen.
func TestNewProjectStartsDisabled(t *testing.T) {
	writeTestConfig(t, minimalConfig)
	dto, err := (&ConfigService{}).GetProject("")
	if err != nil {
		t.Fatal(err)
	}
	if dto.Enabled || dto.TeamID != "" || !dto.IsNew {
		t.Fatalf("blank project = enabled %v team %q new %v, want disabled, no team, new", dto.Enabled, dto.TeamID, dto.IsNew)
	}
}

// The setup screen's key link opens lola's own fixed URL, never one the
// frontend names.
func TestOpenLinearKeyHelpOpensTheFixedPage(t *testing.T) {
	var got []string
	prev := openBrowser
	openBrowser = func(url string) error { got = append(got, url); return nil }
	t.Cleanup(func() { openBrowser = prev })
	if err := (&ConfigService{}).OpenLinearKeyHelp(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "https://linear.app/settings/account/security" {
		t.Fatalf("opened %v", got)
	}
}

// [defaults].require_plan and the [linear_agent] keys round-trip through the
// settings form; an untouched table is never grown, and the secret SOURCES the
// file names survive a save the form knows nothing about.
func TestSaveSettingsRequirePlanAndLinearAgent(t *testing.T) {
	path := writeTestConfig(t, minimalConfig)
	s := &ConfigService{}
	dto, err := s.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSettings(dto); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "linear_agent") || strings.Contains(string(data), "require_plan") {
		t.Fatalf("an untouched form must not grow keys:\n%s", data)
	}

	dto.RequirePlan = true
	dto.LinearAgentEnabled = true
	dto.LinearAgentClientID = " cid "
	dto.LinearAgentPollInterval = "30s"
	if err := s.SaveSettings(dto); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	a := cfg.LinearAgent
	if !cfg.Defaults.RequirePlan || !a.Enabled || a.ClientID != "cid" || a.PollInterval != 30*time.Second ||
		a.TokenKeychain != config.DefaultLinearAgentTokenKeychain || a.RedirectPort != config.DefaultLinearAgentRedirectPort {
		t.Fatalf("saved = %+v / require_plan %v", a, cfg.Defaults.RequirePlan)
	}

	// A hand-written secret source is preserved by the next form save.
	writeTestConfig(t, minimalConfig+"\n[linear_agent]\nenabled = true\nclient_id = \"c\"\nclient_secret_env = \"MY_SECRET\"\nclient_secret_keychain = \"\"\n")
	dto, _ = s.GetSettings()
	if err := s.SaveSettings(dto); err != nil {
		t.Fatal(err)
	}
	cfg, _, _ = loadConfig()
	if cfg.LinearAgent.ClientSecretEnv != "MY_SECRET" || cfg.LinearAgent.ClientSecretKeychain != "" {
		t.Fatalf("secret source changed: %+v", cfg.LinearAgent)
	}
	if err := s.SetLinearAgentSecret("bogus", "x"); err == nil {
		t.Fatal("an unknown secret kind must be refused")
	}
}

// require_plan is inheritable in the project form, and a save keeps the
// inherit bits the form does not surface.
func TestSaveProjectRequirePlanInheritance(t *testing.T) {
	path := writeTestConfig(t, minimalConfig+"require_plan = true\n\n[[project]]\nname = \"p\"\npath = \"/tmp/p\"\nreview = []\n")
	s := &ConfigService{}
	dto, err := s.GetProject("p")
	if err != nil {
		t.Fatal(err)
	}
	if !dto.RequirePlan || !dto.Inherits.RequirePlan {
		t.Fatalf("inherited = %v / bit %v", dto.RequirePlan, dto.Inherits.RequirePlan)
	}
	if err := s.SaveProject(dto); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if strings.Count(string(data), "require_plan") != 1 {
		t.Fatalf("an inherited require_plan must not be frozen into the project:\n%s", data)
	}
	if !strings.Contains(string(data), "review = []") {
		t.Fatalf("an explicit review override must survive a form save:\n%s", data)
	}

	dto.RequirePlan, dto.Inherits.RequirePlan = false, false
	if err := s.SaveProject(dto); err != nil {
		t.Fatal(err)
	}
	cfg, _, _ := loadConfig()
	if p := cfg.ProjectByName("p"); p.RequirePlan || p.Inherits.RequirePlan {
		t.Fatalf("override not saved: %v / %v", p.RequirePlan, p.Inherits.RequirePlan)
	}
}

func TestSaveProjectWorkRoutingKeepsExistingIdentity(t *testing.T) {
	writeTestConfig(t, minimalConfig+`[[project]]
name="Okane"
path="/repo/okane"
work_manager="lola"
work_auto_label_id="quick"
`)
	s := &ConfigService{}
	dto, err := s.GetProject("Okane")
	if err != nil || dto.WorkManager == nil || *dto.WorkManager != "lola" || dto.WorkAutoLabel == nil || *dto.WorkAutoLabel != "quick" {
		t.Fatal("routing not exposed", dto, err)
	}
	for _, tc := range []struct {
		manager, label         *string
		wantManager, wantLabel string
	}{
		{nil, nil, "lola", "quick"},
		{new("manager-3"), new("docs"), "manager-3", "docs"},
		{new(""), new(""), "", ""},
	} {
		dto.WorkManager, dto.WorkAutoLabel = tc.manager, tc.label
		if err := s.SaveProject(dto); err != nil {
			t.Fatal(err)
		}
		cfg, _, err := loadConfig()
		if err != nil {
			t.Fatal(err)
		}
		p := cfg.ProjectByName("Okane")
		if p == nil || len(cfg.Projects) != 1 || p.WorkManager != tc.wantManager || p.WorkAutoLabel != tc.wantLabel {
			t.Fatalf("unexpected routing: %+v", p)
		}
	}
}
