# Lola (desktop)

A native macOS companion to the lola TUI, built with **Wails 3 + Svelte 5 +
Tailwind v4 + xterm.js**. It renders the same flight-deck the TUI does — projects,
sessions, triage, activity, PR/ticket pickers, config editors — plus a
**live-terminal overview grid** that shows every agent session as a small,
refreshing terminal at a glance, and lets you expand any one into a full,
interactive xterm.

It is a **client of the daemon**, exactly like the TUI: the Go backend speaks the
same `~/.lola/lola.sock` protocol (`internal/protocol`) and drives tmux
(`tmux -L lola`) directly for terminal streaming. Run it alongside the TUI or on
its own — they observe and drive the same sessions.

## Layout

```
desktop/
├── app/main.go        # Wails entry point, window and native services
├── events.go          # live push loop for desktop and web
├── client.go          # daemon socket round-trip (internal/protocol)
├── daemonsvc.go       # DaemonService — every daemon command, + daemon lifecycle
├── termsvc.go         # TermService — tmux snapshots (grid) + live PTY attach (focus)
├── sshsvc.go          # SSHService — a human's side of agent-assisted ssh (docs/ssh-sessions.md)
├── sshhosts.go        # ConfigService — the [[ssh_host]] catalog for Settings › SSH hosts
├── configsvc.go       # ConfigService — read/write config.toml (settings/project/poll)
├── doctorsvc.go       # DoctorService — internal/doctor health checks
├── *_test.go          # Go backend tests (fake-socket daemon, config helpers)
└── frontend/
    ├── src/
    │   ├── App.svelte           # shell: title bar, view router, overlays, global keys
    │   ├── lib/
    │   │   ├── store.svelte.ts  # reactive state fed by push events + action wrappers
    │   │   ├── nav.svelte.ts     # view / overlay / selection / lens state
    │   │   ├── theme.ts          # status → color/pill/badge (ported from theme.go)
    │   │   ├── ansi.ts           # ANSI-SGR → HTML for the snapshot tiles
    │   │   ├── components/       # Sidebar, Panel, Modal, StatusPill, terminals, …
    │   │   └── views/            # Cockpit, Home, ProjectDetail, PRPicker, …
    │   └── app.css               # Tailwind v4 + theme tokens
    └── bindings/                 # generated TS bindings (wails3 generate bindings)
```

The app is a package **inside** the lola Go module (not a separate module) so it
can reuse `internal/protocol`, `internal/config`, `internal/doctor`, etc.

The daemon’s [browser UI](../README.md#browser-access-on-a-lan) runs the same
Svelte app and generated service bindings. Its separate entry point installs
the authenticated WebSocket transport before mounting the app. New Go methods
are desktop-only until explicitly included in `internal/webui/bridge.go`.
Run `make build` at the repository root to update the UI embedded in the daemon.

## Setup and settings

Choose **Start Lola** to open a local Git folder. General settings offer
optional defaults for the coding agent, theme, agent limits and polling
interval. Open [Work](../docs/work.md) to create managers and draft local
tickets. In the TUI, press Enter to skip the key, then Enter to start. Press
**p** and **n** to add a project or **W** to inspect Work.

To browse Linear issues, add an API key during setup or in **Settings →
Linear**, then choose the project's team. Automatic pickup is a separate
project setting and starts off for new projects. Existing projects keep their
settings.

Model, polling, executable, branch-prefix and review base-flag fields offer
presets plus a Custom option. Existing values outside the preset list remain
editable and are never replaced on load. Branch options come from the checkout.
Claude aliases follow the installed provider's model selection; Codex model
suggestions are dated in `settingPresets.ts`. OpenCode keeps the agent-default
and custom choices because its configured provider catalog varies by machine.
Secrets, shell commands and environment variables remain free text, and numeric
limits retain their bounded number controls.

General settings are grouped under Workspace, Connections and Automation. Its
sidebar and content scroll independently, with Save and errors always outside
the scrolling content. Help stays brief; click the ⓘ button for a floating help popover. Click outside or press Escape
to close the popover without closing settings. The
project editor separates General, Worktree setup, Issue pickup and Linear
updates. Old links to the Labels tab still open the combined Issue pickup page.

The settings cleanup keeps the configuration format and saved values intact:

| Settings | Why they remain / where to find them |
| --- | --- |
| Coding agent and session limits | Control which tool runs and resource use; General. |
| Polling frequency | Useful for rate/latency tuning; collapsed under General. |
| Project identity and repository | Folder-derived details; the internal ID is under Advanced identity. |
| Scripts, symlinks, environment and dev commands | Necessary for reproducible checkouts and local testing; Worktree setup. |
| Team, project, cycle, assignee, states and labels | Together define issue pickup; one project tab. |
| Deduplication, shared labels and priority order | Preserve existing dispatch workflows; project/shared defaults. |
| Linear state updates and comments | Optional workflow automation; Linear updates. |
| Reviews | Compact provider cards group run settings and findings. Timeout, live viewing and fallback order are under Advanced settings; disabled cards retain their configuration. |
| Summaries and status interpretation | Optional AI features; tuning appears only when enabled and survives disabling. |
| Linear credentials, notifications, Phones and themes | Separate connections and presentation choices; grouped navigation. Phones edits `[remote]` (including `relay`) and, through `PhonesService`, pairs a phone (QR, then type the code the phone shows), lists devices, edits tiers and revokes. |

This removes redundant first-run decisions and implementation-oriented prose
without removing supported workflows or rewriting advanced settings on save.

## Develop

```sh
cd desktop
wails3 dev            # Vite HMR + Go rebuild/live-reload
```

`wails3 dev` runs from your shell, so `tmux`/`git`/`gh`/`lola` resolve from your
normal PATH. (The bundled `.app` inherits a minimal PATH from Finder; `path.go`'s
`ensurePATH` prepends `/opt/homebrew/bin` and `/usr/local/bin` to fix that.)

Regenerate the TS bindings after changing a Go service signature:

```sh
cd desktop && wails3 generate bindings -ts -i -d frontend/bindings ./app
```

## Build

```sh
cd desktop
wails3 task build      # compiles the binary
wails3 task package    # → bin/Lola.app  (ad-hoc signed, fine for local use)

# Stamp the in-app version (defaults to "dev" otherwise). The release workflow
# passes the git tag; do the same locally to test the update flow end-to-end:
wails3 task darwin:package:universal VERSION=1.2.3
```

`VERSION` is injected into `main.version` (`-ldflags -X main.version=…`, see
`build/darwin/Taskfile.yml`) and read by the update checker. A `dev` build is
treated as "older than every release", so it always offers the latest.

### The bundled `lola` CLI

`package` also runs `darwin:build:cli`, which builds the repo-root CLI
**universal** (`CGO_ENABLED=0`, both slices, `lipo`'d) and copies it into
`Contents/Resources/bin/lola`. The app is a *client* — it starts a daemon by
exec'ing `lola run` and cannot re-exec itself the way the TUI does — so without
this a DMG-only install had no daemon to start and the first-run wizard failed
with "lola binary not found on PATH".

- The path is a contract with `desktop/lolabin.go`'s `bundledRelPath`;
  `TestBundledPathMatchesThePackagingTask` pins the two together, because
  changing one alone breaks the fallback silently.
- Resolution is `$LOLA_BIN` → `PATH` → bundled. **PATH wins over the bundle**
  so `go install` still drives the dev loop; `CLIInfo` reports which one was
  chosen and flags a version mismatch, and `InstallCLI` symlinks the bundled
  copy onto PATH for terminal use.
- CI's nested-code signing sweep (`find … -perm +111`) picks the CLI up before
  the bundle is sealed, so notarization covers it.
- `wails3 dev` copies the CLI only if `bin/lola-cli` already exists — rebuilding
  a universal binary every dev restart would tax the loop for something dev does
  not need (a dev machine has `lola` on PATH, which wins anyway). Run
  `wails3 task darwin:build:cli` once to exercise the fallback.

Nothing else is vendored. `tmux` in particular must not be: `tmux -L lola` is a
client/server pair shared with the CLI, and mixing builds hits a
protocol-version mismatch — `git`/`gh`/the coding agent carry the user's own
auth and installs. `ensurePATH` (in `main.go`) is what makes them reachable from
a Finder-launched bundle.

## Self-update

The app updates itself from this repo's **GitHub Releases**. Releases are cut by
**release-please**: merging its release PR tags the repo and creates the GitHub
Release, which triggers `.github/workflows/build.yml` — goreleaser attaches the
CLI archives, and the `desktop` job builds a **universal** `.app`, signs +
notarizes it, wraps it in `lola-desktop-<version>-universal.dmg`, and attaches
that. (`workflow_dispatch` on `build.yml` re-runs the artifact build against an
existing tag — useful the first time the signing secrets land.)

In the app (`internal/update` + `updatesvc.go` → `UpdateService`):

- **Check** — `CheckForUpdates` hits `GET /repos/sushidev-team/lola/releases/latest`
  **anonymously**. That works only because the repo is **public**; there is no
  separate `*-releases` repo and no token (contrast rize-reporting, whose private
  source repo forces a public mirror). Make the repo private again and the check
  returns 404.
- **Download** — streams the DMG into `~/Downloads`, emitting
  `update:download-progress` events the footer/overlay render.
- **Install** — `installer.go` mounts the DMG, `ditto`-stages the new bundle,
  writes a detached script that waits for this PID to exit, swaps the `.app`, and
  relaunches. `InstallAndRestart` then quits the app so the script can proceed.

UI: the sidebar's **status row** shows `v<version>` (an `↑ update` chip when one
is out) and opens the **software-update overlay**
(`views/UpdateOverlay.svelte`); the macOS
status-bar menu has **Check for Updates…**. A once-a-day auto-check
(interval-gated in `Prefs`, persisted at `~/.lola/desktop-update.json` — NOT the
daemon's `config.toml`) drives the badge; a skipped version is remembered there.

**Signing secrets** the `desktop` job needs (same names as rize-reporting):
`APPLE_CERTIFICATE`, `APPLE_CERTIFICATE_PASSWORD`, `APPLE_TEAM_ID`,
`APP_STORE_CONNECT_PRIVATE_KEY`, `APP_STORE_CONNECT_KEY_ID`,
`APP_STORE_CONNECT_ISSUER_ID`. Without them that job fails while the CLI release
still succeeds; the notarized DMG is what lets Gatekeeper open an auto-installed
update without a warning.

## Test

```sh
# Go backend (from the repo root, Makefile env)
GOCACHE=$PWD/.gocache GOFLAGS='-mod=mod -buildvcs=false' go test ./desktop/

# Frontend
cd desktop/frontend && npm test        # vitest
npm run check                          # svelte-check
```

## Terminal rendering — why two paths

Browsers cap live WebGL contexts at ~16 per page, so we cannot give 40 sessions a
WebGL terminal. The app tiers it:

- **Overview grid** — read-only `tmux capture-pane -e` snapshots (`TermService.
  CaptureMany`), rendered as styled DOM via `ansi.ts`. Cheap; scales to dozens.
- **Focused terminal** — a real interactive `tmux attach` in a PTY, streamed as
  coalesced base64 chunks on `pty:<id>` into a single xterm.js **WebGL** instance.

Snapshots never attach a tmux client, so they can't resize or disturb a running
agent; only the focused terminal does.

## Project label vs id

The Repo tab of the project overlay has two name fields, and they behave very
differently.

- **Label** — free text (`Nori App`), shown everywhere in the app. Nothing keys
  by it, so renaming it is an ordinary `ConfigService.SaveProject`, safe at any
  time. `displayName()` in `lib/slug.ts` applies the "label, else id" fallback;
  `store.displayNameFor(id)` does the same from an id.
- **ID** — the `[[project]].name`: a path segment (`worktrees/<id>/`,
  `state/<id>.seen`) and the prefix of every session and tmux name. It is slugged
  as you type (`slugTyping`, which deliberately does not trim so a hyphen can be
  entered), and on a NEW project it is derived from the label until you type an
  id yourself.

Changing the ID is a **rename**, not a field edit. The form calls
`DaemonService.RenameProject(from, to)` *before* `SaveProject`, because the
daemon is the only thing that knows whether a session still holds the old id — it
refuses while any session or leftover worktree does, then migrates the seen file
and reloads. A refusal aborts the whole save; the fields are never written
against a stale id.

`lib/slug.ts` is a deliberate duplicate of Go's `config.Slug`/`SlugTyping` (a
Wails round-trip per keystroke would make the field feel dead). Go stays the
authority — `SaveProject` re-slugs whatever arrives — so drift can only make the
preview disagree, never write an unsafe name. `slug.test.ts` mirrors the Go test
case for case; change both together.

### Custom sessions and quick navigation

Use **New session…** on a project, its sidebar actions menu, or **C** to
create an agent or shell session. **Location** selects the project's main
checkout or a new worktree. A worktree can use an existing branch or create
one from the project default. To choose a different starting point for a new
branch, open **Options → Base branch**. **Open shell here** skips the form. Names can be changed from
the session context menu or by clicking the terminal header's title; renaming
does not change branch names, directories, or session IDs.

For a quick preview, choose **Start dev and preview…** from the project menu
and select the main checkout or a branch. Lola reuses a running server in that
checkout or starts the project's dev commands, then opens the reported address
in the regular desktop preview. On macOS 14 and later, the page loads at its
original URL, so absolute save requests use the same origin and login. Tabs
for the same session and dev-server origin share a temporary browser store.
On macOS 12 and 13, Preview uses its loopback iframe proxy.

Lola remembers open tabs, their current URLs and the selected tab locally for
each session. If Preview is visible when you quit, it reopens on launch.
Otherwise **Open preview** brings those tabs back. Local pages wait for their
dev server and follow port changes when Lola can identify the same server.
Closing a tab removes it from the saved set. Restoring a page does not replay
prepared review steps or restore temporary browser cookies.

Open **Quick chat** or pick an element and choose **Ask in chat** to ask about
the page. For a session's dev server, the helper can request up to two read-only
source lookups in the checkout serving that page. Lola sends matching excerpts
to the session's AI provider. Searches include local edits and can include
untracked source files. They skip symlinks, hidden paths and nested repositories.
External pages get no repository lookup. **Continue in Conversation** opens the
chat in an editable draft for the coding agent. Review it before sending.

Sending preview annotations from a shell uses
an agent tab in that checkout or starts one with the project's configured agent.
Choose **+ → New agent conversation…** in the session tab bar to start Claude
or Codex with a separate conversation history. The tab shares the session’s
files and branch, so both agents can see each other’s edits. In a host-run
stack, the tab shares the stack folder and its checked-out apps. The action
is disabled when the checkout can’t be shared, including Docker stacks.
The session’s Dev panel shows server controls and output, and **Open preview**
returns to the page.

**⌘K** opens or closes the command palette. Search for a project by name,
repository, or path, or search for a session or action. **⌘L** shows or hides
actions for the selected result. With a project selected, **⌘Enter** creates a
session and **⌘O** opens a shell there. **⌘⇧N**, the temporary-sessions **+**, and the
command palette open a dialog for a temporary, project-free shell: give it a
name and optionally type a directory or use **Choose folder…**.
Set its default directory in **Settings → General → Temporary shell directory**
(`[defaults].temporary_directory`, empty means the user's home). Closing the
app leaves running sessions available. Explicitly closing a main-checkout or
temporary session stops its terminals and preserves the directory and files.
Typing `exit` in the last shell of a temporary session closes that session and
leaves fullscreen. Other running shell tabs are kept open.
Reopening a stopped agent in a shared checkout starts a new conversation,
avoiding accidental resumption of another session in the same directory.

Main-checkout sessions do not run worktree setup/cleanup hooks, automatic PR
reactions, checkpoint restoration, or automatic agent switching. In a main
or existing project checkout, **Overview → Start dev** runs the project's
configured dev commands there. Sandboxed agents still require isolated worktrees.
Activity is collapsed by default; expand it for a bounded feed, or choose
**View all activity** for the larger view.

### Local time-tracker context

The native window title follows the displayed session, for example
`ENG-123 · Fix login · Donso · Lola`. Sessions without a Linear ticket omit the
key. Home, Settings and other non-session views use `Lola`; a PR review uses
the reviewed session. Session renames update the title too.

For trackers such as Donso, the desktop also atomically replaces
`~/.lola/desktop-context.json` (`$LOLA_HOME/desktop-context.json` when set).
This is a private, mode-0600 snapshot with no history, network listener, or
extra visible UI. Example:

```json
{"version":1,"pid":12345,"updatedAt":"2026-11-10T12:00:00Z","view":"cockpit","sessionId":"donso-eng-123","title":"Fix login","projectId":"donso","projectName":"Donso","issueKey":"ENG-123"}
```

Only `version`, `pid`, `updatedAt` and `view` are always present. Session
fields disappear when a non-session view covers the workspace, or the session
cannot be resolved. `projectId` and `sessionId` are stable identities;
`projectName` and `title` are display text. `issueKey` is optional.

Read the file afresh on a foreground/window-title change, or poll it while
Lola is foreground. **Match `pid` to the foreground Lola process** and apply
the tracker's own idle detection before counting time. `updatedAt` records a
context update, not a heartbeat or proof of human activity. The file is removed
on normal app shutdown; after a crash, a stale record must be ignored unless
its PID belongs to the current foreground Lola process. The snapshot describes
the desktop only, not the TUI or background agents.

### Local test logins

In a dev preview, open **Logins → Add login** to save a named test account for that project. Stack members use the same accounts as their standalone project. Choose an account on the local sign-in page to fill its username and password. Lola submits a recognized local sign-in form when possible. Use the pencil to edit the account or change its password. Passwords are stored in macOS Keychain.

Check **Auto-login** beside a saved account to use it automatically on the same local hostname and scheme, even when a dev restart assigns a new port. Choosing another account replaces the selection for the project. The active preview tries once per tab load when an empty sign-in form appears.

Enable **Allow local agents to use this login** on any account you want to share. In a Mac host session, `lola dev login list` lists the shared names. Run `lola dev login run NAME -- COMMAND [ARG...]` to give the test process `LOLA_TEST_USERNAME` and `LOLA_TEST_PASSWORD`. In a stack, pass `--app MEMBER` before the name or after `list`. Docker agents have no access to the Mac’s Keychain.
