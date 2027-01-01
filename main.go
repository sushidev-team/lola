package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"
	"github.com/sushidev-team/lola/internal/agent"
	"github.com/sushidev-team/lola/internal/board"
	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/daemon"
	"github.com/sushidev-team/lola/internal/doctor"
	"github.com/sushidev-team/lola/internal/hook"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/review"
	"github.com/sushidev-team/lola/internal/reviewagent"
	"github.com/sushidev-team/lola/internal/reviewrun"
	"github.com/sushidev-team/lola/internal/taskboard"
	"github.com/sushidev-team/lola/internal/tui"
)

// Build metadata, injected by goreleaser ldflags (-X main.version=…). Plain
// `go build` leaves the dev defaults.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	// The default sandbox image's tag follows this build (config.DefaultSandboxImage).
	config.SetLolaVersion(version)
	root := &cobra.Command{
		Use:   "lola",
		Short: "Lola — manage projects, local tickets and coding agents",
		// Runtime failures (daemon not running, bad config) are not usage
		// errors; print them once ourselves below.
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       fmt.Sprintf("%s (commit %s, built %s)", version, commit, date),
		RunE:          func(c *cobra.Command, _ []string) error { return tui.Run() }, // bare `lola` opens TUI
	}

	root.AddCommand(
		&cobra.Command{Use: "tui", Short: "Open the TUI",
			RunE: func(c *cobra.Command, _ []string) error { return tui.Run() }},
		&cobra.Command{Use: "run", Short: "Start the daemon (launchd calls this)",
			RunE: func(c *cobra.Command, _ []string) error { return daemon.Run(context.Background()) }},
		&cobra.Command{Use: "stop", Short: "Stop the daemon",
			RunE: func(c *cobra.Command, _ []string) error { return tui.Send(`{"cmd":"stop"}`) }},
		&cobra.Command{Use: "status", Short: "Show poll status",
			RunE: func(c *cobra.Command, _ []string) error { return tui.Send(`{"cmd":"status"}`) }},
		&cobra.Command{Use: "reload", Short: "Reload config",
			RunE: func(c *cobra.Command, _ []string) error { return tui.Send(`{"cmd":"reload"}`) }},
		enableCmd("enable"), enableCmd("disable"),
		pollCmd(),
		projectsCmd(),
		hubCmd(),
		webCmd(),
		pairCmd(),
		devicesCmd(),
		sandboxCmd(),
		openCmd(),
		attachCmd(),
		killCmd(),
		reviveCmd(),
		answerCmd(),
		broadcastCmd(),
		reviewCmd(),
		reviewPackageCmd(),
		devCmd(),
		planCmd(),
		goalCmd(),
		workCmd(),
		learnCmd(),
		profileCmd(),
		comparisonCmd(),
		bestofCmd(),
		switchAgentCmd(),
		addAppCmd(),
		checkpointCmd(),
		coderabbitCmd(),
		configCmd(),
		logsCmd(),
		doctorCmd(),
		setupCmd(),
		hookCmd(),
		reportCmd(),
		planGateCmd(),
		linearAgentCmd(),
		sshCmd(),
		sshPostVerb(), // lola post: the same verb, because every agent is told about it
		reviewRunCmd(),
	)

	if err := root.Execute(); err != nil {
		// lola ssh's exit codes are its contract with the agent, and it has already
		// said why on stderr.
		var ex sshExitError
		if errors.As(err, &ex) {
			os.Exit(ex.code)
		}
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func enableCmd(verb string) *cobra.Command {
	return &cobra.Command{
		Use: verb + " <poll>", Short: verb + " a poll (live pause/resume)", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			return tui.Send(fmt.Sprintf(`{"cmd":%q,"poll":%q}`, verb, a[0]))
		},
	}
}

func pollCmd() *cobra.Command {
	var once, dry bool
	cmd := &cobra.Command{
		Use: "poll <poll>", Short: "Run one tick now (--once, optionally --dry-run)", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			if !once {
				return fmt.Errorf("use --once")
			}
			return tui.Send(fmt.Sprintf(`{"cmd":"pollOnce","poll":%q,"dryRun":%t}`, a[0], dry))
		},
	}
	cmd.Flags().BoolVar(&once, "once", false, "run one tick now")
	cmd.Flags().BoolVar(&dry, "dry-run", false, "print matches, no side effects")
	return cmd
}

// openCmd manually checks out a branch or PR of a project into a throwaway
// worktree with a plain shell so it can be run and tested (`lola open <project>
// <branch|PR#>`): a bare number is a PR (fetched via refs/pull/<n>/head), any
// other value a branch. No coding agent runs — the worktree is DETACHED, so
// teardown never touches the upstream branch. Tear it down later with `lola kill
// <session-id>` (the printed message names it). Send prints the outcome.
func openCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "open <project> <branch|PR#>",
		Short: "Open a branch or PR of a project in a throwaway worktree + shell to run and test it",
		Args:  cobra.ExactArgs(2),
		RunE: func(c *cobra.Command, a []string) error {
			raw, err := json.Marshal(protocol.Request{Cmd: "open", Project: a[0], Ref: a[1]})
			if err != nil {
				return err
			}
			return tui.Send(string(raw))
		},
	}
}

// attachCmd hands the terminal to tmux on lola's isolated server (`lola attach
// [session]`). With no argument it (re)builds a viewer session with one tab per
// live agent and attaches to it — "attach once, tab through every agent"; with a
// session id it attaches straight to that one. It drives tmux directly (no
// daemon needed) and blocks until you detach (Ctrl-b d). Unlike the other
// subcommands it does not go over the socket, so it lives outside the tui.Send
// path.
func attachCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "attach [session]",
		Short: "Attach to agents: no arg opens a tab-per-agent viewer; a session id attaches to just that one",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			session := ""
			if len(a) == 1 {
				session = a[0]
			}
			return tui.RunAttach(session)
		},
	}
}

// killCmd terminates one native session and cleans up after it: `lola kill
// <session-id>` kills the agent's tmux session and, when the worktree is clean,
// removes the worktree and frees the issue's slot. A dirty worktree (uncommitted
// changes) is kept and the command exits nonzero telling you to rerun with
// --force; --force removes it anyway. The outcome message is printed by Send.
func killCmd() *cobra.Command {
	var force, keep bool
	cmd := &cobra.Command{
		Use: "kill <session-id>", Short: "Kill a session; remove its clean worktree (--force removes a dirty one)", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			return tui.Send(fmt.Sprintf(`{"cmd":"kill","session":%q,"force":%t,"keepWorktree":%t}`, a[0], force, keep))
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "remove the worktree even with uncommitted changes")
	cmd.Flags().BoolVar(&keep, "keep-worktree", false, "stop the agent and its tmux sessions but keep the worktree (revive later)")
	return cmd
}

// reviveCmd relaunches a dead session's coding agent on the worktree that was
// kept for inspection (`lola revive <session-id>`). It is the inverse of kill:
// where kill tears a session down, revive brings one back — Claude resumes its
// prior conversation via --continue when a transcript survived, otherwise the
// agent restarts fresh on the same worktree. The daemon refuses if the session
// is already running. Send prints the outcome or the daemon's error (e.g.
// "unknown session", "worktree is gone").
func reviveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "revive <session-id>",
		Short: "Revive a dead session: relaunch its agent on the kept worktree (Claude resumes via --continue)",
		Args:  cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			raw, err := json.Marshal(protocol.Request{Cmd: "revive", Session: a[0]})
			if err != nil {
				return err
			}
			return tui.Send(string(raw))
		},
	}
}

// answerCmd delivers a human's inline reply to a session that stopped for input
// (`lola answer <session> <text...>`): it joins the remaining args into one line
// and sends cmd=answer, which the daemon types into the agent's pane — but only
// while that session is needs_input (the send-keys safety gate). The trailing
// args are the answer, so `lola answer FE-1 2` picks option 2 and `lola answer
// FE-1 use the smaller migration` types a free-form reply. Send prints ok or the
// daemon's error (e.g. "not waiting for input").
func answerCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "answer <session> <text...>",
		Short: "Answer a session that is waiting for input (only when it is needs_input)",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(c *cobra.Command, a []string) error {
			raw, err := json.Marshal(protocol.Request{Cmd: "answer", Session: a[0], Text: strings.Join(a[1:], " ")})
			if err != nil {
				return err
			}
			return tui.Send(string(raw))
		},
	}
}

// broadcastCmd sends one message to every live coding agent of a project
// (`lola broadcast <project> <text...>`) — "rebase on main", "stop touching X".
// Agents resting at their prompt get it now; busy ones get it queued and
// delivered when they are idle. Send prints the delivered/deferred split.
func broadcastCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "broadcast <project> <text...>",
		Short: "Send one message to every live agent of a project (busy ones get it when idle)",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(c *cobra.Command, a []string) error {
			args, err := json.Marshal(protocol.BroadcastArgs{Project: a[0], Message: strings.Join(a[1:], " ")})
			if err != nil {
				return err
			}
			raw, err := json.Marshal(protocol.Request{Cmd: "broadcast", Args: args})
			if err != nil {
				return err
			}
			return tui.Send(string(raw))
		},
	}
}

// switchAgentCmd replaces a session's coding agent with a different kind on the
// same worktree and branch (`lola switch-agent <session> <claude|codex|
// opencode>`) — the manual half of the agent fallback: the old pane is stopped,
// a .lola/handoff.md briefing is written, and the new agent launches fresh on
// the kept checkout. Send prints the daemon's outcome or its refusal (unknown
// session, shell session, same kind, binary missing).
func switchAgentCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "switch-agent <session> <claude|codex|opencode>",
		Short: "Switch a session's coding agent to a different kind on the same worktree",
		Args:  cobra.ExactArgs(2),
		RunE: func(c *cobra.Command, a []string) error {
			args, err := json.Marshal(protocol.SwitchAgentArgs{Session: a[0], Agent: a[1]})
			if err != nil {
				return err
			}
			raw, err := json.Marshal(protocol.Request{Cmd: "switchAgent", Args: args})
			if err != nil {
				return err
			}
			return tui.Send(string(raw))
		},
	}
}

// addAppCmd checks further members of its stack out into a running stack
// session (`lola add-app <session> <app>...`) — for an issue whose labels
// missed a repository it needs. A sandboxed session's agent is restarted to
// mount it, so the daemon refuses while that agent is mid-turn.
func addAppCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "add-app <session> <app>...",
		Short: "Add further repositories of its stack to a running stack session",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(c *cobra.Command, a []string) error {
			args, err := json.Marshal(protocol.AddAppsArgs{Session: a[0], Apps: a[1:]})
			if err != nil {
				return err
			}
			raw, err := json.Marshal(protocol.Request{Cmd: "addApps", Args: args})
			if err != nil {
				return err
			}
			return tui.Send(string(raw))
		},
	}
}

// checkpointCmd is `lola checkpoint list|diff|restore|fork`: the CLI face of
// turn checkpoints — the worktree snapshot the daemon records every time a
// session's agent ends a turn. Restore puts the files back (the current state is
// kept as a new checkpoint first, so it is undoable); fork starts a new agent
// session from one.
func checkpointCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "checkpoint",
		Short: "List, inspect, restore or fork from a session's turn checkpoints",
	}
	send := func(name, session string, seq int, agentKind string) error {
		args, err := json.Marshal(protocol.CheckpointArgs{Session: session, Seq: seq, Agent: agentKind})
		if err != nil {
			return err
		}
		raw, err := json.Marshal(protocol.Request{Cmd: name, Args: args})
		if err != nil {
			return err
		}
		return tui.Send(string(raw))
	}
	seqArg := func(s string) (int, error) {
		n, err := strconv.Atoi(strings.TrimPrefix(s, "#"))
		if err != nil || n < 1 {
			return 0, fmt.Errorf("checkpoint number must be a positive integer, got %q", s)
		}
		return n, nil
	}
	cmd.AddCommand(&cobra.Command{
		Use: "list <session>", Short: "List a session's checkpoints, oldest first", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			raw, err := json.Marshal(protocol.Request{Cmd: "checkpoints", Session: a[0]})
			if err != nil {
				return err
			}
			return tui.Send(string(raw))
		},
	})
	for _, sub := range []struct{ use, short, cmd string }{
		{"diff <session> <n>", "Show what the turn ending in checkpoint n changed", "checkpointDiff"},
		{"restore <session> <n>", "Restore the worktree's files to checkpoint n (undoable; refused mid-turn)", "restoreCheckpoint"},
	} {
		cmd.AddCommand(&cobra.Command{
			Use: sub.use, Short: sub.short, Args: cobra.ExactArgs(2),
			RunE: func(c *cobra.Command, a []string) error {
				n, err := seqArg(a[1])
				if err != nil {
					return err
				}
				return send(sub.cmd, a[0], n, "")
			},
		})
	}
	var agentKind string
	fork := &cobra.Command{
		Use: "fork <session> <n>", Short: "Start a new agent session from checkpoint n on its own branch", Args: cobra.ExactArgs(2),
		RunE: func(c *cobra.Command, a []string) error {
			n, err := seqArg(a[1])
			if err != nil {
				return err
			}
			return send("forkCheckpoint", a[0], n, agentKind)
		},
	}
	fork.Flags().StringVar(&agentKind, "agent", "", "coding agent for the fork (claude|codex|opencode); default: the parent's")
	cmd.AddCommand(fork)
	return cmd
}

// reviewCmd forces the P9 QA review pass for one session now (`lola review
// <session>`): it runs a bounded CodeRabbit review of the session's worktree,
// ignoring the once-per-PR guard, and routes the findings (human notification +
// optionally the worker agent and a Linear comment, per [review] config). Send
// prints the outcome — found issues / clean / skipped (review not enabled) — or
// the daemon's error.
func reviewCmd() *cobra.Command {
	var provider string
	cmd := &cobra.Command{
		Use:   "review <session>",
		Short: "Run the QA review pass for a session now (ignores the once-per-PR guard)",
		Args:  cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			raw, err := json.Marshal(protocol.Request{Cmd: "review", Session: a[0], Provider: provider})
			if err != nil {
				return err
			}
			return tui.Send(string(raw))
		},
	}
	cmd.Flags().StringVar(&provider, "provider", "",
		"which pass provider to force ("+strings.Join(config.ReviewProviderPassKinds(), " | ")+"); default: the primary enabled one")
	return cmd
}

// coderabbitCmd forces the [coderabbit] PR-comment watch for one session now
// (`lola coderabbit <session>`): it polls the session's open PR for CodeRabbit
// (GitHub-app) comments, ignoring the watermark, and routes any it finds (human
// notification + optionally the worker agent and a Linear comment, per
// [coderabbit] config). Send prints the outcome — routed feedback / none found /
// skipped (watch not enabled or no open PR) — or the daemon's error.
func coderabbitCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "coderabbit <session>",
		Short: "Poll a session's PR for CodeRabbit comments now (ignores the watermark)",
		Args:  cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			raw, err := json.Marshal(protocol.Request{Cmd: "coderabbit", Session: a[0]})
			if err != nil {
				return err
			}
			return tui.Send(string(raw))
		},
	}
}

// hookCmd is the hidden callback target every coding agent's lifecycle wiring
// invokes as `lola hook <event>`. It serves all three agent kinds:
//   - Claude Code hooks (wired via hook.SettingsJSON) call it directly with a
//     normalized event and write the payload to stdin.
//   - The opencode plugin (OpenCodePluginJS) also calls it directly with a
//     normalized event ("stop"/"notification"/"tool_use") and empty stdin.
//   - Codex's per-process `notify` override calls `lola hook codex-notify
//     '<json>'`, passing its payload as the NEXT argv element, not stdin; we
//     translate it via agent.ParseCodexNotify and skip unknown notify types.
//
// It best-effort extracts a detail string and posts the event to the daemon.
// It ALWAYS succeeds: a broken lola must never break the agent's turn, so
// failures go to stderr only and the process exits 0. DisableFlagParsing keeps
// even malformed argv (e.g. a JSON payload starting with `-`) from producing a
// cobra error.
func hookCmd() *cobra.Command {
	return &cobra.Command{
		Use:                "hook <event>",
		Short:              "Coding-agent lifecycle callback (internal)",
		Hidden:             true,
		DisableFlagParsing: true,
		RunE: func(c *cobra.Command, args []string) error {
			event := ""
			if len(args) > 0 {
				event = args[0]
			}
			// The status line (Claude Code only): record the subscription
			// limits and print the user's own status line. Needs no session
			// and never touches the socket.
			if event == "statusline" {
				hook.StatusLine(c.InOrStdin(), c.OutOrStdout())
				return nil
			}
			// Codex delivers its notify payload as the next argv element, not
			// stdin. Normalize it; an unknown notify type maps to "" — ignore
			// it and exit 0 without touching the daemon.
			if event == "codex-notify" {
				payload := ""
				if len(args) > 1 {
					payload = args[1]
				}
				normEvent, message, notifyType := agent.ParseCodexNotify(payload)
				if normEvent == "" {
					return nil
				}
				p := protocol.HookPayload{
					Message: capHookField(message),
					Reason:  capHookField(notifyType),
				}
				if err := hook.Post(normEvent, p); err != nil {
					fmt.Fprintln(c.ErrOrStderr(), "lola hook:", err)
				}
				return nil
			}
			if event == "pre_tool_use" {
				// The plan gate. Drain stdin (claude writes the tool payload there)
				// and ask the daemon; deny only on a definite "blocked" answer — an
				// unreachable daemon allows, because a hook must never wedge a turn.
				_ = hookPayload(c.InOrStdin())
				if g, err := hook.PlanGate(); err == nil && g.Blocked {
					_, _ = c.OutOrStdout().Write(hook.PreToolUseDeny(g.Reason))
				}
				return nil
			}
			if err := hook.Post(event, hookPayload(c.InOrStdin())); err != nil {
				fmt.Fprintln(c.ErrOrStderr(), "lola hook:", err)
			}
			return nil
		},
	}
}

// reportCmd is the coding agent's self-report channel: `lola report <verb>
// [args]` updates the session's board (todo list, phase, progress, blocker,
// note, checks) shown in the app and the TUI. The verbs are parsed and
// validated by the DAEMON (internal/board), so this only forwards argv.
//
// Exit status follows from who the caller is — an agent, mid-turn:
//   - the daemon REJECTED the report (bad verb, bad index): exit 1 with its
//     usage message, so the agent learns the right call;
//   - the daemon could not be REACHED (not a lola session, dead socket, an old
//     daemon): a one-line stderr note and exit 0, because a progress report is
//     never worth failing the command an agent chained it onto.
//
// DisableFlagParsing so a todo text starting with "-" is a todo, not a flag.
func reportCmd() *cobra.Command {
	return &cobra.Command{
		Use:                "report <verb> [args]",
		Short:              "Report the agent's own progress to lola (todo, phase, progress, blocked, note, check)",
		Long:               board.Usage,
		DisableFlagParsing: true,
		RunE: func(c *cobra.Command, args []string) error {
			if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
				fmt.Fprintln(c.OutOrStdout(), board.Usage)
				return nil
			}
			if len(args) == 2 && args[0] == "task" && (args[1] == "help" || args[1] == "--help") {
				fmt.Fprintln(c.OutOrStdout(), taskboard.Briefing("lola"))
				return nil
			}
			data, err := hook.ReportData(args)
			if err == nil && len(args) > 0 && args[0] == "task" && len(data) > 0 {
				fmt.Fprintln(c.OutOrStdout(), string(data))
			}
			switch {
			case err == nil:
				return nil
			case errors.Is(err, hook.ErrNoDaemon):
				fmt.Fprintln(c.ErrOrStderr(), "lola report: not delivered:", err)
				return nil
			default:
				return err
			}
		},
	}
}

// maxHookField caps every extracted hook payload field before it reaches the
// wire: enough for any real notification/tool name, small enough that a
// hostile payload cannot bloat the socket line or the session store.
const maxHookField = 2048

// capHookField truncates one extracted field to maxHookField bytes, trimming a
// torn trailing rune.
func capHookField(s string) string {
	if len(s) > maxHookField {
		s = strings.ToValidUTF8(s[:maxHookField], "")
	}
	return s
}

// hookPayload drains the hook's stdin (Claude Code writes the event payload
// there; it must be consumed either way) and best-effort extracts the
// structured fields lola uses: tool name (PostToolUse), notification message,
// submitted prompt, the transcript path + agent conversation id, and the most
// specific reason. Any read or parse failure yields the zero payload.
//
// A TTY on stdin is never drained: TTYs do not EOF, so io.ReadAll on one
// blocks forever — and the blocked read competes with the agent TUI for the
// pane's keystrokes. Diagnosed live: two `lola hook stop` children of an
// opencode agent (the plugin's Bun `$` shell inherits the pane TTY as stdin)
// sat blocked in read() for 7+ minutes eating ~4 of every 5 keystrokes the
// user typed into the TUI, and never delivered their events to the daemon
// (they block BEFORE the socket post — the source of stale AtPrompt states).
// A character-device check is the classic isatty guard: no piped payload is
// coming, so post immediately with an empty payload. Claude's path is
// unaffected — it pipes JSON on stdin (a pipe, not a char device) and closes
// it after. Codex is covered too: its payload arrives as argv
// (set by the runtime), and stdin there is whatever codex hands the notify
// program, so reading it was always pointless.
func hookPayload(r io.Reader) protocol.HookPayload {
	if f, ok := r.(*os.File); ok {
		if fi, err := f.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
			return protocol.HookPayload{}
		}
	}
	raw, err := io.ReadAll(io.LimitReader(r, 1<<20))
	if err != nil {
		return protocol.HookPayload{}
	}
	var p struct {
		SessionID        string `json:"session_id"`
		TranscriptPath   string `json:"transcript_path"`
		ToolName         string `json:"tool_name"`         // PostToolUse
		Message          string `json:"message"`           // Notification
		Prompt           string `json:"prompt"`            // UserPromptSubmit
		NotificationType string `json:"notification_type"` // Notification
		StopReason       string `json:"stop_reason"`       // Stop
		EndReason        string `json:"end_reason"`        // SessionEnd
	}
	_ = json.Unmarshal(raw, &p)
	reason := p.NotificationType
	if reason == "" {
		reason = p.StopReason
	}
	if reason == "" {
		reason = p.EndReason
	}
	return protocol.HookPayload{
		ToolName:       capHookField(p.ToolName),
		Message:        capHookField(p.Message),
		Prompt:         capHookField(p.Prompt),
		TranscriptPath: capHookField(p.TranscriptPath),
		AgentSessionID: capHookField(p.SessionID),
		Reason:         capHookField(reason),
	}
}

// configCmd groups low-level config maintenance. Its only (hidden) subcommand
// is the one-way `migrate-review`, which folds the legacy [review]/[coderabbit]
// tables into the canonical [[review.provider]] catalog — the explicit,
// opt-in resolution for the mutually-exclusive legacy+catalog hard error.
func configCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "config",
		Short:  "Config maintenance commands",
		Hidden: true,
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "migrate-review",
		Short: "Migrate the legacy [review]/[coderabbit] tables into the [[review.provider]] catalog",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			path, err := config.DefaultPath()
			if err != nil {
				return err
			}
			cfg, err := config.Load(path)
			if err != nil {
				return err
			}
			had := cfg.Review != (config.ReviewConfig{}) || cfg.CodeRabbit != (config.CodeRabbitConfig{})
			if !had {
				fmt.Fprintln(c.OutOrStdout(), "nothing to migrate: no legacy [review]/[coderabbit] tables")
				return nil
			}
			config.MigrateLegacyReview(cfg)
			if err := cfg.Validate(); err != nil {
				return fmt.Errorf("migrated config is invalid: %w", err)
			}
			if err := cfg.Save(path); err != nil {
				return err
			}
			fmt.Fprintf(c.OutOrStdout(), "migrated legacy review tables into %d provider(s); run `lola reload`\n", len(cfg.ReviewProviders))
			return nil
		},
	})
	return cmd
}

// setupCmd always runs the first-run configuration wizard, even when a config
// already exists (bare `lola` only enters the wizard when none does). The help
// names exactly the wizard's steps (internal/tui/setup.go): it has no project
// step, so it says projects come afterwards rather than promising one.
func setupCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Run the first-run configuration wizard (optional Linear key, agent, theme, limits, poll interval); add projects afterwards",
		Long: "Run the first-run configuration wizard: the optional Linear API key (checked against Linear, " +
			"saved in the macOS Keychain), the default coding agent, the theme, the agent limits " +
			"per project and in total, and the poll interval.\n\n" +
			"It does not add a project. Add one afterwards in the app or the TUI (`n` on the " +
			"project list): pick its folder. Optionally connect a Linear team and enable automatic pickup.",
		RunE: func(c *cobra.Command, _ []string) error { return tui.Setup() },
	}
}

// doctorCmd runs the structured health checks and prints an aligned report.
// It exits 1 when a critical check failed (Report.OK() is false). The Linear
// API key value is never printed — doctor reports only where a key was found.
func doctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check lola's runtime health (tools, keychain key, daemon, config)",
		RunE: func(c *cobra.Command, _ []string) error {
			if !runDoctor(context.Background(), c.OutOrStdout()) {
				os.Exit(1)
			}
			return nil
		},
	}
}

// runDoctor loads the config best-effort, runs the checks, writes the rendered
// report to w, and reports whether every critical check passed. Split out from
// doctorCmd so tests can assert the outcome without os.Exit.
func runDoctor(ctx context.Context, w io.Writer) bool {
	rep := doctor.Check(ctx, loadConfigBestEffort())
	fmt.Fprint(w, renderDoctorReport(rep))
	return rep.OK()
}

// loadConfigBestEffort returns the loaded config, or nil when the config is
// absent or unreadable. A nil config makes doctor skip the config-dependent
// checks with a single explanatory note rather than hard-failing on defaults.
func loadConfigBestEffort() *config.Config {
	path, err := config.DefaultPath()
	if err != nil {
		return nil
	}
	if _, err := os.Stat(path); err != nil {
		return nil // no config yet (first run): skip config-dependent checks
	}
	cfg, err := config.Load(path)
	if err != nil {
		return nil
	}
	return cfg
}

var (
	doctorOK   = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	doctorWarn = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	doctorFail = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
)

// renderDoctorReport formats the report as aligned "<glyph> <name> <detail>"
// lines followed by the one-line summary. lipgloss auto-degrades the color to
// plain text when stdout is not a terminal.
func renderDoctorReport(rep doctor.Report) string {
	nameW := 0
	for _, r := range rep.Results {
		if w := lipgloss.Width(r.Name); w > nameW {
			nameW = w
		}
	}
	var b strings.Builder
	for _, r := range rep.Results {
		var glyph string
		switch {
		case r.OK:
			glyph = doctorOK.Render("✓")
		case r.Critical:
			glyph = doctorFail.Render("✗")
		default:
			glyph = doctorWarn.Render("⚠")
		}
		pad := strings.Repeat(" ", nameW-lipgloss.Width(r.Name))
		fmt.Fprintf(&b, "%s  %s%s  %s\n", glyph, r.Name, pad, r.Detail)
	}
	b.WriteString("\n" + rep.Summary() + "\n")
	return b.String()
}

func logsCmd() *cobra.Command {
	var follow bool
	cmd := &cobra.Command{
		Use: "logs [poll]", Args: cobra.MaximumNArgs(1),
		Short: "Tail the daemon log (optionally filtered by poll)",
		RunE: func(c *cobra.Command, a []string) error {
			poll := ""
			if len(a) == 1 {
				poll = a[0]
			}
			return tui.Logs(poll, follow)
		},
	}
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "follow the log")
	return cmd
}

// reviewRunCmd is the CHILD half of a visible review pass (hidden, internal):
// the daemon starts it inside a tmux session named "<session>-review" so the
// pass can be watched while it runs, and reads its result from --state rather
// than from the pane (a pane is a display — it wraps, scrolls and is eventually
// overwritten, so nothing may be parsed back out of it).
//
// Everything it prints is for a HUMAN: a header, the streamed progress lines,
// and the findings under a heading. The daemon meanwhile gets the findings
// verbatim plus an outcome class from the two files reviewrun writes. It always
// exits 0 — the status file, not the exit code, is the signal, and a nonzero
// exit would only make tmux tear the pane down before anyone could read it.
func reviewRunCmd() *cobra.Command {
	var (
		kind     string
		dir      string
		base     string
		state    string
		model    string
		command  string
		baseFlag string
		timeout  int
	)
	cmd := &cobra.Command{
		Use:    "review-run",
		Short:  "Run one review pass in this terminal (internal)",
		Hidden: true,
		RunE: func(c *cobra.Command, _ []string) error {
			if dir == "" || base == "" || state == "" {
				return fmt.Errorf("--dir, --base and --state are required")
			}
			out := c.OutOrStdout()
			fmt.Fprintf(out, "lola review — %s\n%s onto %s\n\n", kind, dir, base)

			findings, err := runVisibleReview(c.Context(), kind, dir, base, model, command, baseFlag, timeout, out)
			printReviewOutcome(out, findings, err)
			if werr := reviewrun.Write(state, findings, err); werr != nil {
				fmt.Fprintf(out, "\n! could not hand the result back to lola: %v\n", werr)
			}
			holdPane(out)
			return nil
		},
	}
	cmd.Flags().StringVar(&kind, "kind", "claude-session",
		"provider kind: "+strings.Join(config.ReviewProviderPassKinds(), " | "))
	cmd.Flags().StringVar(&dir, "dir", "", "worktree to review in")
	cmd.Flags().StringVar(&base, "base", "", "base branch to diff against")
	cmd.Flags().StringVar(&state, "state", "", "directory to write findings + status into")
	cmd.Flags().StringVar(&model, "model", "", "optional --model for an agent kind")
	cmd.Flags().StringVar(&command, "command", "", "argv for a cli kind (required for custom-cli)")
	cmd.Flags().StringVar(&baseFlag, "base-flag", config.DefaultReviewBaseFlag,
		"cli kinds: flag the base branch is passed with; empty appends no base at all")
	cmd.Flags().IntVar(&timeout, "timeout-seconds", 0, "hard cap on the pass; 0 = the client default")
	return cmd
}

// runVisibleReview dispatches to the right client's STREAMING entry point, so
// the pane shows work as it happens instead of ten silent minutes. The dispatch
// is on the kind's FAMILY (config.ReviewAgentFor), so a new review agent needs no
// case of its own here.
func runVisibleReview(ctx context.Context, kind, dir, base, model, command, baseFlag string, timeout int, out io.Writer) (string, error) {
	if a, isAgent := config.ReviewAgentFor(kind); isAgent {
		cl := &reviewagent.Client{Agent: agent.Kind(a), Model: model}
		if timeout > 0 {
			cl.Timeout = time.Duration(timeout) * time.Second
		}
		return cl.ReviewStream(ctx, dir, base, out)
	}
	cl := &review.Client{BaseFlag: baseFlag}
	if argv := (config.ReviewConfig{Command: command}).CommandArgs(); len(argv) > 0 {
		cl.Bin, cl.Args = argv[0], argv[1:] // ReviewStream appends the base flag itself
	}
	if timeout > 0 {
		cl.Timeout = time.Duration(timeout) * time.Second
	}
	return cl.ReviewStream(ctx, dir, base, out)
}

// printReviewOutcome closes the pane's transcript with what a human wants to
// see: the findings in full, or why there are none.
func printReviewOutcome(out io.Writer, findings string, err error) {
	switch {
	case err != nil:
		fmt.Fprintf(out, "\n✗ the review could not run: %v\n", err)
	case strings.TrimSpace(findings) == "":
		fmt.Fprintln(out, "\n✓ clean — no findings.")
	default:
		fmt.Fprintf(out, "\n─── findings ───\n\n%s\n", findings)
	}
}

// holdPane keeps the tmux pane alive after the pass so its output stays
// readable; the daemon replaces the whole session on the next review, and
// killing the worker session takes this one with it.
//
// It blocks on a SIGNAL, never on a bare `select {}`: with every other goroutine
// parked, Go's deadlock detector would panic the process, tear the pane down and
// destroy exactly the output this exists to preserve. Waiting on a signal is
// also what makes the advertised ctrl-c work.
func holdPane(out io.Writer) {
	fmt.Fprintln(out, "\n(this pane stays until the next review — ctrl-c to close it)")
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
}
