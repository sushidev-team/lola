package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sushidev-team/lola/internal/agent"
	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/hook"
	"github.com/sushidev-team/lola/internal/lolaenv"
	"github.com/sushidev-team/lola/internal/session"
	"github.com/sushidev-team/lola/internal/state"
)

// LocationAgentTab borrows the checkout and gives the provider a distinct log identity.
const LocationAgentTab = "agent-tab"

func localArtifacts(id string) (string, error) {
	home, err := config.Home()
	if err != nil {
		return "", err
	}
	dir := lolaenv.LocalSessionDir(home, id)
	if dir == "" {
		return "", errors.New("invalid local session id")
	}
	return dir, nil
}

// OpenDirectory attaches a session to a borrowed directory. All Lola artifacts
// live in a per-session directory outside it; even failed launches never alter
// the checkout or run its worktree setup/cleanup hooks.
func (n *Native) OpenDirectory(ctx context.Context, p config.Project, id, dir, location, kindName string, useAgent bool) (session.Session, error) {
	return n.OpenDirectoryPrompt(ctx, p, id, dir, location, kindName, useAgent, "")
}

// OpenDirectoryPrompt is OpenDirectory with the human's opening words, which go to the
// agent as its first turn. See LocalFirstTurn for exactly what is typed.
func (n *Native) OpenDirectoryPrompt(ctx context.Context, p config.Project, id, dir, location, kindName string, useAgent bool, prompt string) (session.Session, error) {
	return n.OpenDirectoryProfile(ctx, p, id, dir, location, kindName, useAgent, prompt, "", "")
}

func (n *Native) OpenDirectoryProfile(ctx context.Context, p config.Project, id, dir, location, kindName string, useAgent bool, prompt, model, effort string) (result session.Session, launchErr error) {
	return n.openDirectory(ctx, p, id, dir, location, kindName, useAgent, prompt, model, effort, nil)
}

func (n *Native) OpenAgentTab(ctx context.Context, p config.Project, id string, owner session.Session) (session.Session, error) {
	if owner.Sandbox != "" && owner.Sandbox != config.SandboxDocker || owner.Sandbox == "" && owner.GitPin != nil {
		return session.Session{}, errors.New("unknown agent tab launch environment")
	}
	return n.openDirectory(ctx, p, id, owner.Worktree, LocationAgentTab, owner.Agent, true, "", "", "", &owner)
}

func (n *Native) openDirectory(ctx context.Context, p config.Project, id, dir, location, kindName string, useAgent bool, prompt, model, effort string, owner *session.Session) (result session.Session, launchErr error) {
	if model != "" && !agent.ValidModel(model) || !agent.ValidEffort(agent.Parse(kindName), effort) {
		return session.Session{}, errors.New("invalid AI model profile")
	}

	if !strings.HasPrefix(id, "lola-local-") || filepath.Base(id) != id {
		return session.Session{}, errors.New("invalid local session id")
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return session.Session{}, fmt.Errorf("session directory unavailable: %s", dir)
	}
	sandboxTab := owner != nil && owner.Sandbox == config.SandboxDocker
	if owner == nil && useAgent && n.sandboxProject(p.Name) != nil {
		return session.Session{}, errors.New("sandboxed agents require an isolated worktree; choose New worktree")
	}
	kind := agent.Parse(kindName)
	artifacts, err := localArtifacts(id)
	if err != nil {
		return session.Session{}, err
	}
	if err := os.MkdirAll(artifacts, 0700); err != nil {
		return session.Session{}, err
	}
	defer func() {
		if launchErr != nil {
			_ = os.RemoveAll(artifacts)
			n.releasePorts(id)
		}
	}()
	vars := EnvVars{Session: id, Project: p.Name, Worktree: dir}
	if owner != nil {
		vars.Session, vars.Branch, vars.Issue = owner.ID, owner.Branch, owner.Issue
		if sandboxTab {
			vars.Worktree = filepath.Join(artifacts, "work")
		}
		if lease, ok := n.Ports.Get(owner.ID); ok {
			vars.Ports = lease.Ports
		}
		p = withSessionEnv(p, vars)
	} else {
		p = n.sessionProject(p, vars)
	}
	if owner != nil && owner.WithoutLinear {
		n = n.withoutLinear()
		p.Env = maps.Clone(p.Env)
		for _, k := range n.omitLinear {
			delete(p.Env, k)
		}
	}
	env := append([]byte(n.unsetLinear()), manualEnvFile(p)...)
	if err := os.WriteFile(filepath.Join(artifacts, "shell-env"), env, 0600); err != nil {
		return session.Session{}, err
	}
	if useAgent {
		// Reserved values follow project env so another session cannot inherit
		// a stale callback target. No Linear credential is needed here.
		env = append(env, []byte("LOLA_SESSION="+shQuote(id)+"\n")...)
		if sandboxTab {
			// Use the private launch directory for state lookup, including legacy-home detection.
			cwd := filepath.Join(artifacts, "work")
			env = append(env, "LOLA_WORKTREE="+shQuote(cwd)+"\n"...)
			env = append(env, n.sandboxEnv(p, id, cwd, kind)...)
		} else if kind == agent.Codex {
			home := userCodexHome()
			if owner != nil && p.Env["CODEX_HOME"] != "" {
				home = p.Env["CODEX_HOME"]
			}
			env = append(env, "CODEX_HOME="+shQuote(home)+"\n"...)
		}
		if kind == agent.Claude {
			if err := os.WriteFile(filepath.Join(artifacts, "settings.json"), hook.SettingsJSON(n.lolaBin()), 0600); err != nil {
				return session.Session{}, err
			}
		}
		if kind == agent.OpenCode {
			plugins := filepath.Join(artifacts, "plugins")
			if err := os.MkdirAll(plugins, 0700); err != nil {
				return session.Session{}, err
			}
			if err := os.WriteFile(filepath.Join(plugins, "lola-hook.js"), agent.OpenCodePluginJS(n.lolaBin()), 0600); err != nil {
				return session.Session{}, err
			}
			env = append(env, []byte("OPENCODE_CONFIG_DIR="+shQuote(artifacts)+"\n")...)
		}
	}
	if err := os.WriteFile(filepath.Join(artifacts, "env"), env, 0600); err != nil {
		return session.Session{}, err
	}
	s := session.Session{ID: id, Source: "native", Kind: session.KindLocal, Location: location, Project: p.Name, Worktree: dir, TmuxName: id, Agentless: !useAgent, Agent: string(kind), Model: model, ModelEffort: effort, Title: "Shell · " + filepath.Base(dir)}
	if owner != nil {
		s.WithoutLinear = owner.WithoutLinear
		s.AgentTabParent = owner.ID
		if p.RequirePlan || owner.PlanGate.Blocks() {
			s.PlanGate = session.PlanPlanning
		}
		s.Sandbox = owner.Sandbox
		s.GitPin = owner.GitPin
		s.AgentCWD = filepath.Join(artifacts, "work")
		if err := os.Mkdir(s.AgentCWD, 0700); err != nil {
			return session.Session{}, err
		}
		if !sandboxTab {
			n.trustAgentDir("", id, s.AgentCWD, kind) // a host tab in Lola’s private scratch directory
			defer func() {
				if launchErr != nil {
					n.untrustAgentDir(id, s.AgentCWD)
				}
			}()
		}
	}
	if useAgent {
		s.Title = kind.Binary() + " · " + filepath.Base(dir)
	}
	return n.startLocal(ctx, s, false, prompt)
}

// localLaunchLead opens every first turn of an agent in a borrowed directory. It is the
// session's own id, so IsLaunchPrompt hiding what starts with it can only hide that
// session's own forgery.
func localLaunchLead(id string) string {
	return "You are Lola session " + id + ". You are in an existing checkout, which may be shared with other sessions."
}

// LocalFirstTurn is exactly what an agent in a borrowed directory is given as its first
// turn. There is no prompt.md here, because nothing of lola's may be written to a borrowed
// checkout, so the briefing travels with it. The daemon hashes this text to recognize the
// log's record of it.
func (n *Native) LocalFirstTurn(id, prompt string) string {
	text := localLaunchLead(id) + "\n\n" + n.talkBriefing() + "\n"
	if prompt == "" {
		return text + "Wait for the user's task."
	}
	return text + "The user's task:\n\n" + prompt
}

// RemoveLocalArtifacts forgets only Lola's private launch files. It never
// signals a process or touches the borrowed working directory.
func RemoveLocalArtifacts(id string) error {
	dir, err := localArtifacts(id)
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

// startLocal launches a local session. prompt is the human's opening words on the very
// first launch, and "" on a revive, because a reopened agent must not redo a task.
func (n *Native) startLocal(ctx context.Context, s session.Session, resume bool, prompt string) (session.Session, error) {
	artifacts, err := localArtifacts(s.ID)
	if err != nil {
		return session.Session{}, err
	}
	// The line below mounts the sandbox's linux lola, so it must exist first.
	if err := n.prepareSandbox(ctx, s.Project, s.Sandbox != "" && !s.IsAgentless()); err != nil {
		return session.Session{}, err
	}
	posix := "set -a; . " + shQuote(filepath.Join(artifacts, "env")) + " || exit; set +a; " + n.unsetLinear()
	if s.Location == LocationSSH && !s.IsAgentless() {
		posix = n.sshPosix(ctx, s, artifacts, resume)
	} else if s.IsAgentless() {
		posix += `exec "${SHELL:-/bin/sh}" -l`
	} else {
		kind := agent.Parse(s.Agent)
		// No cwd-based --continue: two agents can share this directory, so that
		// would resume an unrelated conversation. Reopen starts a fresh agent.
		args := append(agent.LaunchModelArgs(kind, s.Model), agent.EffortArgs(kind, s.ModelEffort)...)
		firstTurn := n.LocalFirstTurn(s.ID, prompt)
		if s.Location == LocationAgentTab && s.Sandbox == "" {
			// The providers index history by launch directory. Give tools access to the
			// actual checkout while keeping this tab out of the owner's history/resume.
			args = append(args, "--add-dir", s.Worktree)
			firstTurn = n.LocalFirstTurn(s.ID, "") + fmt.Sprintf("\nYour shared project checkout is %q. Read its project instructions and use that directory for all project commands and edits. Other agents may be editing it concurrently.", s.Worktree)
		}
		if s.PlanGate.Blocks() {
			firstTurn = string(n.withPlanBriefing([]byte(firstTurn)))
		}
		args = append(args, agent.LaunchArgs(kind, firstTurn)...)
		for i, arg := range args {
			if arg == ".lola/settings.json" {
				args[i] = filepath.Join(artifacts, "settings.json")
			}
		}
		if kind == agent.Codex {
			args = append(codexNotifyArgs(n.lolaBin()), args...)
		}
		bin := kind.Binary()
		if kind == agent.Claude && n.ClaudeBin != "" && s.Sandbox == "" {
			bin = n.ClaudeBin
		}
		if s.Location == LocationAgentTab && kind == agent.Codex {
			// Codex needs both the checkout and its shared Git index for commits.
			// Only a Docker tab has a pinned layout. Resolve a host tab's store
			// from inside its host launch, as launchLine does for primary agents.
			if s.GitPin != nil {
				posix += "lola_git_common_dir=" + shQuote(s.GitPin.CommonDir) + "; " + codexTrustPrelude
			} else {
				posix += "lola_git_common_dir=$(git -C " + shQuote(s.Worktree) + " rev-parse --path-format=absolute --git-common-dir 2>/dev/null); set --; "
				args = append([]string{"-c", "projects={" + strconv.Quote(s.AgentCWD) + "={trust_level=\"trusted\"}}"}, args...)
			}
			posix += `if test -d "$lola_git_common_dir"; then set -- "$@" --add-dir "$lola_git_common_dir"; fi; `
			posix += "exec " + shQuote(bin) + ` "$@"`
		} else {
			posix += "exec " + shQuote(bin)
		}
		for _, arg := range args {
			posix += " " + shQuote(arg)
		}
	}
	if s.Location == LocationAgentTab && s.Sandbox == config.SandboxDocker {
		posix, err = n.agentTabContainer(ctx, s, artifacts, posix)
		if err != nil {
			return session.Session{}, err
		}
	}
	line, err := localLaunchLine(artifacts, posix)
	if err != nil {
		return session.Session{}, err
	}

	cwd := s.Worktree
	if s.AgentCWD != "" {
		cwd = s.AgentCWD
	}
	if err := n.Tmux.NewSession(ctx, s.ID, cwd, line); err != nil {
		if n.Tmux.Has(ctx, s.ID) {
			_ = n.Tmux.KillSession(ctx, s.ID)
		}
		return session.Session{}, err
	}
	_ = n.Tmux.ConfigureSession(ctx, s.ID, n.Cfg.SessionChrome(s.DisplayTitle()))
	a := state.AgentStarting
	if s.IsAgentless() {
		a = state.AgentShell
	}
	s.SetAgentState(a, "", time.Now())
	return s, nil
}

// localLaunchLine puts a launch on tmux's command line. tmux refuses a command past about 16 KB
// and the first turn carries a person's brief, quoted twice at up to 13 bytes an apostrophe, so
// a pasted 7 KB of SQL can reach that. The line therefore goes in a private file the shell
// removes as it starts, which leaves tmux a short command. The brief still reaches the agent as
// its argument, because a file for the agent to read would make it ask permission to leave the
// borrowed directory on its very first turn.
func localLaunchLine(artifacts, posix string) (string, error) {
	path := filepath.Join(artifacts, "launch")
	if err := os.WriteFile(path, []byte("rm -f "+shQuote(path)+"\n"+posix+"\n"), 0o600); err != nil {
		return "", err
	}
	return "exec sh " + shQuote(path), nil
}

// codexNotifyArgs is the per-process lifecycle callback for a codex launch.
func codexNotifyArgs(lolaBin string) []string {
	notify, _ := json.Marshal([]string{lolaBin, "hook", "codex-notify"})
	return []string{"-c", "notify=" + string(notify)}
}

func (n *Native) reviveLocal(ctx context.Context, s session.Session) (session.Session, error) {
	if !s.IsAgentless() && s.Location != LocationAgentTab && n.sandboxProject(s.Project) != nil {
		return session.Session{}, errors.New("sandboxed agents require an isolated worktree; create a new worktree session")
	}
	if fi, err := os.Stat(s.Worktree); err != nil || !fi.IsDir() {
		return session.Session{}, errors.New("session directory is no longer available")
	}
	artifacts, err := localArtifacts(s.ID)
	if err != nil {
		return session.Session{}, err
	}
	if _, err := os.Stat(filepath.Join(artifacts, "env")); err != nil {
		return session.Session{}, errors.New("session launch settings are missing; create a new session")
	}
	return n.startLocal(ctx, s, s.Location == LocationSSH, "")
}
