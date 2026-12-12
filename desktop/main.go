// Command Lola is the native macOS companion to the lola TUI. It is a
// Wails 3 app: a Go backend that speaks the daemon's unix-socket protocol and a
// Svelte frontend that renders the same flight-deck the TUI does, with live
// terminal tiles. The backend is a *client* of the daemon — it never embeds the
// daemon — so the TUI and this app observe and drive the exact same sessions.
package main

import (
	"context"
	"embed"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/notify"
	"github.com/sushidev-team/lola/internal/preview"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// The native WKWebView exists once the window becomes main. Configuration is
// idempotent so the Retina scale can follow the window between displays.
func configureWebViewOnReady(win *application.WebviewWindow) {
	win.OnWindowEvent(events.Mac.WindowDidBecomeMain, func(*application.WindowEvent) {
		configureNativeWebView(win.NativeWindow())
	})
}

//go:embed all:frontend/dist
var assets embed.FS

// trayIcon includes the runner and flowing hair, rasterized at 4x for Retina.
// Native template rendering matches the actual menu bar's foreground contrast.
//
//go:embed build/trayicon.png
var trayIcon []byte

// version is the compiled-in app version, injected at build time via
// -ldflags "-X main.version=<tag>" (see build/darwin/Taskfile.yml and the
// release workflow). The "dev" default marks an un-tagged local build; the
// update checker treats a non-semver version as "always offer the release".
var version = "dev"

// canvasByTheme is the native-window twin of the frontend's --color-canvas: for
// every [ui].theme id, the Catppuccin `mantle` that catppuccin.ts maps that
// token to. It is a MIRROR of TypeScript data, which is normally the wrong
// shape — but the window is built here in main(), long before a webview exists
// to ask, so Go cannot read the palette from its real home. What makes the
// mirror safe is TestCanvasMatchesFrontendPalette: it parses catppuccin.ts and
// fails if either side moves. Do not add an id here without adding it to
// config.UIThemes; the same test pins the two sets equal.
var canvasByTheme = map[string]application.RGBA{
	"lola-midnight":        application.NewRGB(0x12, 0x16, 0x24),
	"catppuccin-latte":     application.NewRGB(0xed, 0xf0, 0xf7),
	"catppuccin-frappe":    application.NewRGB(0x29, 0x2c, 0x3c),
	"catppuccin-macchiato": application.NewRGB(0x1e, 0x20, 0x30),
	"catppuccin-mocha":     application.NewRGB(0x18, 0x18, 0x25),
	"github-light":         application.NewRGB(0xf6, 0xf8, 0xfa),
	"solarized-light":      application.NewRGB(0xee, 0xe8, 0xd5),
	"rose-pine-dawn":       application.NewRGB(0xfa, 0xf4, 0xed),
	"gruvbox-light":        application.NewRGB(0xf2, 0xe5, 0xbc),
	"one-light":            application.NewRGB(0xf1, 0xf4, 0xfb),
}

// canvasFor maps a [ui].theme id to its native-window background. An unknown or
// empty id falls back to config.DefaultUITheme's canvas, never the zero RGBA:
// zero is transparent-black, the one outcome worse than the wrong flavor. The
// miss covers both an id that config.Load accepted but Validate would reject and
// a flavor added on the frontend but not here (TestCanvasMatchesFrontendPalette
// keeps the two sets in step).
func canvasFor(themeID string) application.RGBA {
	if c, ok := canvasByTheme[themeID]; ok {
		return c
	}
	return canvasByTheme[config.DefaultUITheme]
}

func systemIsDark() bool {
	if app := application.Get(); app != nil {
		return app.Env.IsDarkMode()
	}
	return true
}

// windowCanvas resolves the configured fixed/system preference for native chrome.
// The frontend also updates it when the OS changes or a theme is previewed.
func windowCanvas() application.RGBA {
	cfg, _, err := loadConfig()
	if err != nil {
		return canvasFor(config.DefaultUITheme)
	}
	return canvasFor(cfg.UIThemeFor(systemIsDark()))
}

// repaintWindowCanvas tracks a runtime flavor switch on the native window:
// ConfigService.SetTheme calls it after persisting, because BackgroundColour is
// set once at window construction and would otherwise show the old canvas — a
// seam at the title bar and during resize — until the next launch, even though
// the webview itself repaints immediately via the frontend applier. Best-effort:
// a no-op before the app or its window exists (unit tests, early startup), where
// windowCanvas has already painted the correct colour anyway. SetBackgroundColour
// marshals to the main thread itself (InvokeSync), so this is safe from the
// bound-service goroutine SetTheme runs on.
func repaintWindowCanvas(themeID string) {
	app := application.Get()
	if app == nil {
		return
	}
	if win := app.Window.Current(); win != nil {
		win.SetBackgroundColour(canvasFor(themeID))
	}
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == notify.DesktopNotificationArg {
		if err := postDesktopNotification(os.Stdin); err != nil {
			log.Fatal(err)
		}
		return
	}
	ensurePATH()
	// The default sandbox image's tag follows this build (config.DefaultSandboxImage).
	config.SetLolaVersion(version)

	daemon := &DaemonService{}
	previews := &PreviewService{sessions: daemon.Sessions, srv: preview.New()}
	term := NewTermService()
	updater := NewUpdateService()
	login := &SandboxLoginService{}

	app := application.New(application.Options{
		// Name drives the app menu's Hide/Quit/About role labels ("Quit Lola").
		// The Dock/Finder/Cmd-Tab label comes from the .app bundle DIRECTORY
		// name instead — see desktop/Taskfile.yml's APP_NAME.
		Name:        "Lola",
		Description: "Native cockpit for the lola coding-agent orchestrator",
		Services: []application.Service{
			application.NewService(&ContextService{}),
			application.NewService(daemon),
			application.NewService(term),
			application.NewService(&SSHService{}),
			application.NewService(&PhonesService{}),
			application.NewService(&HubService{}),
			application.NewService(&TalkService{}),
			application.NewService(&ConfigService{}),
			application.NewService(&ProjectGitService{}),
			application.NewService(login),
			application.NewService(&DoctorService{}),
			application.NewService(NewLinearService()),
			application.NewService(updater),
			application.NewService(previews),
		},
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(assets),
			Middleware: runtimeCallGuard,
		},
	})

	// Give the terminal service the emitter it streams PTY bytes over.
	term.SetApp(app)
	// The sandbox login streams its (token-free) screen as events.
	login.emit = func(name string, data any) { app.Event.Emit(name, data) }
	// The updater emits download-progress events and quits for the install swap.
	updater.SetApp(app)

	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "Lola",
		Width:  1280,
		Height: 832,
		// 1000, not 920: the kanban lens has to keep fitting next to the 248px
		// sidebar.
		MinWidth:         1000,
		MinHeight:        560,
		BackgroundColour: windowCanvas(),
		Mac: application.MacWindow{
			// The frontend owns title-bar dragging and double-click maximise via
			// --wails-draggable. An invisible native drag band consumes clicks.
			// Opaque, not vibrancy: the TUI theme is deliberately one cohesive
			// opaque canvas, so we match it rather than letting the desktop bleed
			// through.
			Backdrop: application.MacBackdropNormal,
			// Hidden (not HiddenInset): HiddenInset adds a toolbar that insets the
			// traffic lights downward, leaving too much space above them. Hidden
			// keeps them at the standard top-left position, like Ghostty/Terminal.
			TitleBar: application.MacTitleBarHidden,
		},
		// Dropped files reach the Go side only through this flag; the page's own drop event
		// cannot name a file's path. Only an element marked data-file-drop-target takes a drop.
		EnableFileDrop: true,
		URL:            "/",
	})
	// AppKit's terminate-after-last-window check can fire before Wails shows
	// this window while a cold Vite server compiles the frontend. Quit on an
	// actual close of our window instead of AppKit's temporary no-window state.
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		app.Quit()
	})
	win.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		target := ""
		if d := e.Context().DropTargetDetails(); d != nil {
			target = d.ElementID
		}
		app.Event.Emit(evtFilesDropped, FilesDroppedDTO{Target: target, Files: e.Context().DroppedFiles()})
	})

	if err := listenForNotificationClicks(func(id string) {
		daemon.notificationMu.Lock()
		daemon.notificationSession = id
		daemon.notificationMu.Unlock()
		go func() {
			win.Show()
			if win.IsMinimised() {
				win.UnMinimise()
			}
			win.Focus()
			app.Event.Emit("app:notification-click")
		}()
	}); err != nil {
		log.Printf("desktop notifications: %v", err)
	}

	newStatusBarMenu(app, win)

	// Install the app menu, repointing its Zoom In/Out/Actual Size items to
	// reflowing page zoom (see installAppMenu / zoomController).
	installAppMenu(app, newZoomController(win))

	// Install the external Preview bridge and match the screen’s Retina scale.
	configureWebViewOnReady(win)

	// Live push loop: the daemon has no push channel, so the desktop backend
	// polls its cheap in-memory caches and emits typed events the frontend
	// subscribes to. When the daemon is down we emit only the liveness flag so
	// the UI can show its "start daemon" banner without spamming dial errors.
	go pushLoop(app, daemon, previews)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// newStatusBarMenu puts lola in the macOS menu bar, so the cockpit is reachable
// (and Settings openable) without hunting for the window — the app keeps running
// with its window closed, and this is the way back to it.
//
// Settings is emitted rather than opened directly: the overlay is frontend nav
// state, and showing the window first means the overlay is not opened behind a
// hidden window.
func newStatusBarMenu(app *application.App, win application.Window) {
	tray := app.SystemTray.New()
	tray.SetTemplateIcon(trayIcon)
	tray.SetTooltip("Lola — coding-agent orchestrator")

	menu := app.Menu.New()
	menu.Add("Open Lola").OnClick(func(*application.Context) {
		win.Show()
		win.Focus()
	})
	menu.Add("Settings…").OnClick(func(*application.Context) {
		win.Show()
		win.Focus()
		app.Event.Emit(evtOpenSettings, struct{}{})
	})
	menu.Add("Check for Updates…").OnClick(func(*application.Context) {
		win.Show()
		win.Focus()
		app.Event.Emit(evtOpenUpdate, struct{}{})
	})
	menu.AddSeparator()
	menu.Add("Quit Lola").OnClick(func(*application.Context) { app.Quit() })

	tray.SetMenu(menu)
}

// Page-zoom bounds. Steps of 0.1 land on 1.0 exactly, and the range matches a
// browser's usual zoom span.
const (
	zoomMin  = 0.5
	zoomMax  = 3.0
	zoomStep = 0.1
)

// zoomController drives WKWebView page zoom in response to the View-menu Zoom
// items. It exists because Wails' built-in Zoom roles call
// -[WKWebView setMagnification:], which visually scales the surface WITHOUT
// reflowing — so past 100% the fixed-origin content spills off the right edge
// of our frameless, scrollbar-less window. setPageZoom shrinks the layout
// viewport by 1/factor and repaints, so the responsive flight-deck reflows and
// keeps fitting the width. Menu clicks are serialized on the main thread, but a
// mutex guards `factor` cheaply since setPageZoom itself may hop threads.
type zoomController struct {
	win    *application.WebviewWindow
	mu     sync.Mutex
	factor float64
}

func newZoomController(win *application.WebviewWindow) *zoomController {
	return &zoomController{win: win, factor: 1.0}
}

func (z *zoomController) set(f float64) {
	f = math.Round(f*10) / 10 // snap to a clean 0.1 step so presses hit 1.0
	if f < zoomMin {
		f = zoomMin
	}
	if f > zoomMax {
		f = zoomMax
	}
	z.mu.Lock()
	z.factor = f
	z.mu.Unlock()
	setPageZoom(z.win.NativeWindow(), f)
}

func (z *zoomController) in() {
	z.mu.Lock()
	f := z.factor
	z.mu.Unlock()
	z.set(f + zoomStep)
}

func (z *zoomController) out() {
	z.mu.Lock()
	f := z.factor
	z.mu.Unlock()
	z.set(f - zoomStep)
}

func (z *zoomController) reset() { z.set(1.0) }

// installAppMenu builds the macOS app menu. It is DefaultApplicationMenu's role
// list, assembled by hand only so the "Session" submenu lands in its
// conventional slot (before Window/Help) — Menu has no insert-at API — and
// swaps the three View-menu Zoom items from Wails' magnification handlers to
// reflowing page zoom. Repointing keeps the role items' labels and their
// Cmd+/-/0 accelerators, so that part reads exactly like the default.
//
// The Session items are the app's ONE set of modifier shortcuts, and they live
// in the menu rather than in the frontend's key handler on purpose:
//   - AppKit dispatches a menu key equivalent before the WKWebView sees it, so
//     ⌘⇧R works while a live terminal holds the keyboard — a JS handler there
//     never fires, because xterm's hidden textarea counts as "typing".
//   - the menu is where a macOS user looks for what a chord does, and AppKit
//     refuses a duplicate accelerator loudly instead of two silent handlers.
//
// Every accelerator here is Cmd-based and none is a system or Edit-menu one
// (⌘C/⌘V/⌘X/⌘A/⌘Z/⌘Q, and ⌘⌫ which deletes to line start in a text field).
// File > Close Tab owns ⌘W; closing the last tab must never close Lola.
// Cmd chords are also the one class tmux/zellij inside a pane never receive, so
// these can't collide with a shell binding either.
func installAppMenu(app *application.App, zoom *zoomController) {
	menu := application.NewMenu()
	menu.AddRole(application.AppMenu)
	file := menu.AddSubmenu("File")
	// A CloseWindow role keeps AppKit's performClose: selector even if its Go
	// callback is replaced. Use a plain item so ⌘W reaches the frontend.
	file.Add("Close Tab").SetAccelerator("CmdOrCtrl+w").OnClick(func(*application.Context) {
		app.Event.Emit(evtSessionAction, actionCloseTab)
	})
	// AppKit routes these even when a cross-origin preview frame owns focus.
	// Disable the preview-only items elsewhere so editors retain their chords.
	var previewItems []*application.MenuItem
	for _, item := range []struct{ label, shortcut, action string }{
		{"Duplicate Preview Tab", "CmdOrCtrl+d", actionPreviewDuplicate},
		{"Previous Preview Tab", "CmdOrCtrl+OptionOrAlt+Left", actionPreviewPrevious},
		{"Next Preview Tab", "CmdOrCtrl+OptionOrAlt+Right", actionPreviewNext},
	} {
		mi := file.Add(item.label).SetAccelerator(item.shortcut).SetEnabled(false)
		mi.OnClick(func(*application.Context) { app.Event.Emit(evtSessionAction, item.action) })
		previewItems = append(previewItems, mi)
	}
	sendFeedback := file.Add("Send Preview Feedback").SetAccelerator("CmdOrCtrl+Shift+Enter").SetEnabled(false)
	sendFeedback.OnClick(func(*application.Context) { app.Event.Emit(evtSessionAction, actionSendFeedback) })
	app.Event.On("app:preview-feedback-ready", func(e *application.CustomEvent) {
		if ready, ok := e.Data.(bool); ok {
			application.InvokeSync(func() { sendFeedback.SetEnabled(ready) })
		}
	})
	if runtime.GOOS != "darwin" {
		file.AddRole(application.Quit)
	}
	menu.AddRole(application.EditMenu)
	menu.AddRole(application.ViewMenu)
	// Route ⌥⌘I through AppKit so Lola can toggle its own preview sidebar
	// even while a page in a separate webview has focus. Reuse Wails' development-build item to avoid a duplicate chord.
	inspector := menu.FindByRole(application.OpenDevTools)
	if inspector == nil {
		view := menu.FindByRole(application.ViewMenu).GetSubmenu()
		inspector = view.Add("Toggle Preview Developer Tools").SetAccelerator("CmdOrCtrl+OptionOrAlt+i").SetEnabled(false)
		previewItems = append(previewItems, inspector)
	}
	inspector.OnClick(func(*application.Context) { app.Event.Emit(evtSessionAction, actionPreviewInspector) })
	talkItem := newSessionMenu(app, menu.AddSubmenu("Session"))
	app.Event.On(evtPreviewOpen, func(e *application.CustomEvent) {
		open, ok := e.Data.(bool)
		if !ok {
			return
		}
		application.InvokeSync(func() {
			if open {
				talkItem.SetLabel("Open Preview Address…")
			} else {
				talkItem.SetLabel("Talk to Agent")
			}
			for _, item := range previewItems {
				item.SetEnabled(open)
			}
		})
	})
	menu.AddRole(application.WindowMenu)
	menu.AddRole(application.HelpMenu)

	// Reload follows the focused surface. Force Reload remains native so it
	// still recovers a webview whose JavaScript has stopped responding.
	if it := menu.FindByRole(application.Reload); it != nil {
		it.OnClick(func(*application.Context) { app.Event.Emit(evtSessionAction, actionReload) })
	}
	if it := menu.FindByRole(application.ZoomIn); it != nil {
		it.OnClick(func(*application.Context) { zoom.in() })
	}
	if it := menu.FindByRole(application.ZoomOut); it != nil {
		it.OnClick(func(*application.Context) { zoom.out() })
	}
	if it := menu.FindByRole(application.ResetZoom); it != nil {
		it.OnClick(func(*application.Context) { zoom.reset() })
	}
	// Force Reload ships on ⌘⇧R, which Session > Trigger Review now owns — a
	// duplicate accelerator would go to whichever item AppKit finds first. The
	// item stays (it is a genuine escape hatch for a wedged webview), moved to
	// ⌥⌘R next to Reload's ⌘R.
	if it := menu.FindByRole(application.ForceReload); it != nil {
		it.SetAccelerator("CmdOrCtrl+OptionOrAlt+r")
	}
	app.Menu.SetApplicationMenu(menu)
}

// newSessionMenu fills the Session submenu. Each item only ASKS the frontend to
// act (evtSessionAction): the target is the cockpit's current selection, which
// is frontend nav state the backend has no view of — the same reason the
// status-bar menu emits for Settings instead of opening it.
func newSessionMenu(app *application.App, menu *application.Menu) *application.MenuItem {
	ask := func(action string) func(*application.Context) {
		return func(*application.Context) { app.Event.Emit(evtSessionAction, action) }
	}
	menu.Add("Switch to Git or Back").SetAccelerator("CmdOrCtrl+Shift+g").OnClick(ask("toggle-git"))
	menu.Add("Switch to Preview or Back").SetAccelerator("CmdOrCtrl+Shift+p").OnClick(ask("toggle-preview"))
	menu.Add("Show or Hide Sidebar").SetAccelerator("CmdOrCtrl+b").OnClick(ask("toggle-sidebar"))
	menu.Add("Show or Hide Right Sidebar").SetAccelerator("CmdOrCtrl+n").OnClick(ask("toggle-right-sidebar"))
	menu.Add("Focus Sessions").SetAccelerator("CmdOrCtrl+Shift+e").OnClick(ask("focus-sessions"))
	menu.Add("Keyboard Shortcuts…").SetAccelerator("CmdOrCtrl+/").OnClick(ask("shortcuts"))
	menu.AddSeparator()
	menu.Add("Find in Project History…").SetAccelerator("CmdOrCtrl+f").OnClick(ask("find-project-history"))
	menu.Add("Search Projects and Sessions…").SetAccelerator("CmdOrCtrl+k").OnClick(ask("commands"))
	// No accelerator: ⌘N is the right sidebar. The frontend's bare `c` opens the form.
	menu.Add("New Session…").OnClick(ask("new-session"))
	menu.Add("New Temporary Shell").SetAccelerator("CmdOrCtrl+Shift+n").OnClick(ask("temporary-shell"))
	menu.AddSeparator()
	menu.Add("Trigger Review").
		SetTooltip("run the configured QA review provider on the selected session").
		SetAccelerator("CmdOrCtrl+Shift+r").
		OnClick(ask(actionReview))
	menu.Add("Open PR in Browser").
		SetAccelerator("CmdOrCtrl+Shift+o").
		OnClick(ask(actionOpenPR))
	menu.Add("New Tab").
		SetAccelerator("CmdOrCtrl+t").
		OnClick(ask(actionNewShell))
	menu.AddSeparator()
	// The session loop. Like the ssh chords below these must work from inside a focused
	// terminal, which is why they are menu accelerators and not frontend keys.
	menu.Add("Next Waiting").
		SetAccelerator("CmdOrCtrl+j").
		OnClick(ask(actionNext))
	menu.Add("Previous Waiting").SetAccelerator("CmdOrCtrl+Shift+j").OnClick(ask("previous"))
	menu.Add("Stop This Turn").
		SetAccelerator("CmdOrCtrl+.").
		OnClick(ask(actionStop))
	menu.Add("Show or Hide Changes").
		SetAccelerator("CmdOrCtrl+Shift+d").
		OnClick(ask(actionChanges))
	menu.AddSeparator()
	// Agent-assisted ssh. These live here because they must work from inside a
	// focused terminal, where a bare key belongs to the shell, and AppKit delivers
	// a menu accelerator before the web view sees it. Nothing here approves
	// anything: an approval needs a focused card and its arming delay, so a
	// keyboard held by a terminal can never answer one (docs/ssh-sessions-ux.md).
	menu.Add("New SSH Session…").
		SetAccelerator("CmdOrCtrl+Shift+h").
		OnClick(ask(actionSSHNew))
	menu.Add("Take or Return the Wheel").
		SetAccelerator("CmdOrCtrl+Shift+l").
		OnClick(ask(actionSSHWheel))
	menu.Add("Review Next Approval").
		SetAccelerator("CmdOrCtrl+Shift+a").
		OnClick(ask(actionSSHApproval))
	talkItem := menu.Add("Talk to Agent").
		SetAccelerator("CmdOrCtrl+l").
		OnClick(ask(actionSSHTalk))
	menu.Add("Show or Hide Terminal").
		SetAccelerator("CmdOrCtrl+\\").
		OnClick(ask(actionSSHTerminal))
	menu.AddSeparator()
	menu.Add("Kill Session…").
		SetAccelerator("CmdOrCtrl+Shift+k").
		OnClick(ask(actionKill))
	return talkItem
}

// pathProbeTimeout bounds the login-shell PATH probe. A shell with a heavy rc
// can take a moment; anything past this is a wedged profile we must not block
// app startup on, and the static fallbacks below still apply.
//
// A var rather than a const so the tests that drive the REAL probe can widen
// it. They spawn an actual shell, and 3 seconds is a startup budget, not a
// safe margin on a machine running the whole test suite at once — the probe
// then times out, reports "" like any other failure, and a test asserting on
// its answer fails for reasons that have nothing to do with the code.
var pathProbeTimeout = 3 * time.Second

// pathSentinel brackets the PATH the probe asks for. Login rc files print
// banners, version notices and `motd` to stdout, so reading "the output" would
// hand exec a directory list made of someone's shell greeting. The sentinel
// makes the answer findable regardless of what surrounds it.
const pathSentinel = "__LOLA_PATH__"

// staticPATHDirs are the directories added when (or in addition to) the probe.
// The Homebrew prefixes are where tmux/gh/git live; the Go and local bins are
// where a `go install`ed lola lands, which is the single most common way to
// have a CLI the app could not see.
var staticPATHDirs = []string{
	"/opt/homebrew/bin",
	"/opt/homebrew/sbin",
	"/usr/local/bin",
	"~/go/bin",
	"~/.local/bin",
	"~/bin",
}

// loginShellPATH is the exec seam over the probe, so tests can drive ensurePATH
// without a shell. It returns "" whenever it cannot answer — every caller
// treats that as "use the static list", never as an error.
var loginShellPATH = func() string {
	sh := strings.TrimSpace(os.Getenv("SHELL"))
	if sh == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), pathProbeTimeout)
	defer cancel()
	// -l (login) but NOT -i (interactive): the login profile is where PATH is
	// built, and an interactive shell additionally loads prompt/plugin machinery
	// that is slow and can block on a tty we do not have.
	out, err := exec.CommandContext(ctx, sh, "-l", "-c",
		"printf '\\n%s%s\\n' "+pathSentinel+" \"$PATH\"").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), pathSentinel); ok {
			return v
		}
	}
	return ""
}

// ensurePATH rebuilds the process PATH so child execs can find the user's
// tools. A .app launched from Finder inherits a MINIMAL PATH (/usr/bin:/bin:
// /usr/sbin:/sbin) — not the login shell's — so tmux/git/gh/claude/lola are all
// "command not found" no matter where they are installed. Every child exec
// (tmux capture/attach, `lola run`, the doctor's LookPath probes) inherits this,
// so it is fixed once at startup.
//
// Two sources, in this order:
//
//  1. the LOGIN SHELL's PATH, which is the only thing that knows about version
//     managers (mise, asdf, fnm, volta) — and `claude` is very often installed
//     through one of those, so the old two-directory list could not find it;
//  2. a static list of well-known directories, as the floor when the probe
//     fails (no $SHELL, a wedged profile, a sandbox).
//
// Both go AHEAD of the inherited entries, matching the previous behaviour where
// a Homebrew tool won over a system one — a user who installed a newer git
// meant to use it. Order within each source is preserved and duplicates are
// dropped, so the result stays the user's own precedence.
func ensurePATH() {
	var ordered []string
	seen := map[string]bool{}
	add := func(dirs []string) {
		for _, d := range dirs {
			d = expandHome(strings.TrimSpace(d))
			if d == "" || seen[d] {
				continue
			}
			seen[d] = true
			ordered = append(ordered, d)
		}
	}
	add(filepath.SplitList(loginShellPATH()))
	add(staticPATHDirs)
	add(filepath.SplitList(os.Getenv("PATH")))
	_ = os.Setenv("PATH", strings.Join(ordered, string(os.PathListSeparator)))
}

// Event names the frontend subscribes to. Kept in one place so the binding
// generator and the Svelte store agree on the strings.
const (
	evtAlive    = "daemon:alive"    // bool
	evtSessions = "daemon:sessions" // protocol.SessionsData
	evtProjects = "daemon:projects" // protocol.ProjectsData
	evtStatus   = "daemon:status"   // protocol.StatusData
	// evtFilesDropped names the drop target's element id and the paths dropped on it.
	evtFilesDropped = "files:dropped" // FilesDroppedDTO
	// evtPushErr carries a push-loop command failure so the frontend can explain
	// a blanked read (an out-of-date daemon answering `unknown cmd`) instead of
	// swallowing it. A non-empty Msg means failure; "" means the command recovered.
	evtPushErr = "daemon:pusherr" // PushErrDTO

	// evtOpenSettings is fired by the status-bar menu. The overlay lives in the
	// frontend's nav state, so the menu cannot open it directly — it asks.
	evtOpenSettings = "app:open-settings" // no payload
	// evtOpenUpdate opens the software-update overlay from the status-bar menu.
	evtOpenUpdate = "app:open-update" // no payload
	// evtSessionAction carries one of the action* names below from the Session
	// menu (and its accelerator) to the frontend, which applies it to the
	// cockpit's selected session. See newSessionMenu.
	evtSessionAction = "app:session-action" // string
	evtPreviewOpen   = "app:preview-open"   // bool
)

// The evtSessionAction payloads. Mirrored by the switch in App.svelte's
// sessionAction — keep the two lists in step.
const (
	actionReview           = "review"
	actionOpenPR           = "open-pr"
	actionNewShell         = "new-shell"
	actionCloseTab         = "close-tab"
	actionReload           = "reload"
	actionPreviewDuplicate = "preview-duplicate"
	actionPreviewPrevious  = "preview-previous"
	actionPreviewNext      = "preview-next"
	actionPreviewInspector = "preview-inspector"
	actionSendFeedback     = "send-preview-feedback"
	actionKill             = "kill"
	actionNext             = "next"
	actionStop             = "stop"
	actionChanges          = "changes"

	actionSSHNew      = "ssh-new"
	actionSSHWheel    = "ssh-wheel"
	actionSSHApproval = "ssh-approval"
	actionSSHTalk     = "ssh-talk"
	actionSSHTerminal = "ssh-terminal"
)

// PushErrDTO is the payload of evtPushErr: which push-loop command failed and
// the daemon's error text. Emitted only on a change (see pushLoop) so a
// persistent failure is announced once, not every 2s.
type PushErrDTO struct {
	Cmd string `json:"cmd"`
	Msg string `json:"msg"`
}

// FilesDroppedDTO is a drop on a data-file-drop-target element: its id, and the files' paths.
type FilesDroppedDTO struct {
	Target string   `json:"target"`
	Files  []string `json:"files"`
}

func init() {
	application.RegisterEvent[FilesDroppedDTO](evtFilesDropped)
	application.RegisterEvent[ProjectGitQueueEvent](evtProjectGitQueue)
	application.RegisterEvent[bool](evtAlive)
	application.RegisterEvent[struct{}](evtOpenSettings)
	application.RegisterEvent[struct{}](evtOpenUpdate)
	application.RegisterEvent[string](evtSessionAction)
	application.RegisterEvent[bool](evtPreviewOpen)
	application.RegisterEvent[protocol.SessionsData](evtSessions)
	application.RegisterEvent[protocol.ProjectsData](evtProjects)
	application.RegisterEvent[protocol.StatusData](evtStatus)
	application.RegisterEvent[PushErrDTO](evtPushErr)
	application.RegisterEvent[UpdateProgressDTO](evtUpdateProgress)
}

func pushLoop(app *application.App, d *DaemonService, previews *PreviewService) {
	const fast = 2 * time.Second // sessions cadence; projects/status every other tick
	tick := time.NewTicker(fast)
	defer tick.Stop()

	// Last push error surfaced per command, so a persistent failure (an
	// out-of-date daemon) is announced once rather than every 2s — the banner is
	// dismissible and re-emitting would resurrect it. emitPushErr diffs against
	// this and fires evtPushErr only on a change (including recovery → "").
	lastErr := map[string]string{}
	emitPushErr := func(cmd string, err error) {
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		if lastErr[cmd] == msg {
			return
		}
		lastErr[cmd] = msg
		app.Event.Emit(evtPushErr, PushErrDTO{Cmd: cmd, Msg: msg})
	}

	var lastAlive bool
	var first = true
	var i int
	for range tick.C {
		alive := daemonAlive()
		if alive != lastAlive || first {
			app.Event.Emit(evtAlive, alive)
			lastAlive = alive
			first = false
		}
		if !alive {
			// A down daemon isn't "out of date" — the frontend's offline state
			// covers it. Reset the dedup so a still-out-of-date daemon re-announces
			// its errors when it comes back up.
			clear(lastErr)
			i++
			continue
		}
		if sd, err := previews.refreshSessions(); err != nil {
			emitPushErr("sessions", err)
		} else {
			app.Event.Emit(evtSessions, sd)
			emitPushErr("sessions", nil)
		}
		if i%2 == 0 {
			if pd, err := d.Projects(); err != nil {
				emitPushErr("projects", err)
			} else {
				app.Event.Emit(evtProjects, pd)
				emitPushErr("projects", nil)
			}
			if st, err := d.Status(); err != nil {
				emitPushErr("status", err)
			} else {
				app.Event.Emit(evtStatus, st)
				emitPushErr("status", nil)
			}
		}
		i++
	}
}
