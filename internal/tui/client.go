// Socket client for CLI subcommands (status/stop/reload/enable/disable/
// pollOnce) plus the daemon.log tail. The interactive TUI reuses request().
package tui

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/timefmt"
)

var errDaemonDown = errors.New("daemon not running (start with: lola run)")

// Palette-derived text styles, rebuilt by rebuildClientStyles whenever the theme
// changes (see theme.go). Declared bare so applyTheme's palette repaint is the
// single source of their colors.
var (
	tblHeader lipgloss.Style // muted uppercase column heads
	badText   lipgloss.Style
	goodText  lipgloss.Style
	warnText  lipgloss.Style
	faintText lipgloss.Style
)

func rebuildClientStyles() {
	tblHeader = lipgloss.NewStyle().Foreground(lipgloss.Color(colFaint))
	badText = lipgloss.NewStyle().Foreground(lipgloss.Color(colBad))
	goodText = lipgloss.NewStyle().Foreground(lipgloss.Color(colGood))
	warnText = lipgloss.NewStyle().Foreground(lipgloss.Color(colWarn))
	faintText = lipgloss.NewStyle().Foreground(lipgloss.Color(colFaint))
}

func socketPath() (string, error) {
	home, err := config.Home()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "lola.sock"), nil
}

// requestRaw writes one raw JSON request line to the daemon socket and
// decodes the single JSON response line.
func requestRaw(raw string) (*protocol.Response, error) {
	sock, err := socketPath()
	if err != nil {
		return nil, err
	}
	conn, err := net.Dial("unix", sock)
	if err != nil {
		return nil, errDaemonDown
	}
	defer conn.Close()
	// pollOnce runs a full tick synchronously; leave generous room.
	_ = conn.SetDeadline(time.Now().Add(5 * time.Minute))

	if _, err := conn.Write([]byte(strings.TrimRight(raw, "\n") + "\n")); err != nil {
		return nil, err
	}
	line, err := bufio.NewReaderSize(conn, 1<<20).ReadBytes('\n')
	// Accept a response the daemon terminated by closing instead of "\n".
	if err != nil && !(errors.Is(err, io.EOF) && len(line) > 0) {
		return nil, fmt.Errorf("read daemon response: %w", err)
	}
	var resp protocol.Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return nil, fmt.Errorf("bad daemon response: %w", err)
	}
	return &resp, nil
}

func request(req protocol.Request) (*protocol.Response, error) {
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	return requestRaw(string(raw))
}

// requestFn is the socket round-trip used by the interactive pane/answer
// commands, indirected so model-level tests can inject canned daemon responses
// (and assert the request they issued) without a live socket.
var requestFn = request

// Send writes one JSON request line to the daemon socket and pretty-prints
// the response. A non-OK response is returned as an error so the CLI exits 1.
func Send(raw string) error {
	var req protocol.Request
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		return fmt.Errorf("bad request: %w", err)
	}
	resp, err := requestRaw(raw)
	if err != nil {
		return err
	}
	if !resp.OK {
		if resp.Error == "" {
			return errors.New("daemon reported failure")
		}
		return errors.New(resp.Error)
	}

	switch req.Cmd {
	case "status":
		var d protocol.StatusData
		if err := json.Unmarshal(resp.Data, &d); err != nil {
			return fmt.Errorf("bad status data: %w", err)
		}
		fmt.Print(renderStatus(&d))
	case "pollOnce":
		var d protocol.PollOnceData
		if err := json.Unmarshal(resp.Data, &d); err != nil {
			return fmt.Errorf("bad pollOnce data: %w", err)
		}
		fmt.Print(renderMatches(&d))
	case "kill":
		var d protocol.KillData
		if err := json.Unmarshal(resp.Data, &d); err != nil {
			return fmt.Errorf("bad kill data: %w", err)
		}
		if d.Message != "" {
			fmt.Println(d.Message)
		} else {
			fmt.Println("ok")
		}
	case "review":
		var d protocol.ReviewData
		if err := json.Unmarshal(resp.Data, &d); err != nil {
			return fmt.Errorf("bad review data: %w", err)
		}
		if d.Message != "" {
			fmt.Println(d.Message)
		} else {
			fmt.Println("ok")
		}
	case "coderabbit":
		var d protocol.CodeRabbitData
		if err := json.Unmarshal(resp.Data, &d); err != nil {
			return fmt.Errorf("bad coderabbit data: %w", err)
		}
		if d.Message != "" {
			fmt.Println(d.Message)
		} else {
			fmt.Println("ok")
		}
	case "checkpoints":
		var d protocol.CheckpointsData
		if err := json.Unmarshal(resp.Data, &d); err != nil {
			return fmt.Errorf("bad checkpoints data: %w", err)
		}
		fmt.Print(renderCheckpoints(&d))
	case "checkpointDiff":
		var d protocol.DiffData
		if err := json.Unmarshal(resp.Data, &d); err != nil {
			return fmt.Errorf("bad diff data: %w", err)
		}
		fmt.Print(renderDiffText(&d))
	case "restoreCheckpoint":
		var d protocol.RestoreCheckpointData
		if err := json.Unmarshal(resp.Data, &d); err != nil {
			return fmt.Errorf("bad restore data: %w", err)
		}
		fmt.Println(d.Message)
	case "broadcast":
		var d protocol.BroadcastData
		if err := json.Unmarshal(resp.Data, &d); err != nil {
			return fmt.Errorf("bad broadcast data: %w", err)
		}
		fmt.Print(renderBroadcast(&d))
	case "open", "forkCheckpoint":
		var d protocol.OpenData
		if err := json.Unmarshal(resp.Data, &d); err != nil {
			return fmt.Errorf("bad open data: %w", err)
		}
		if d.Message != "" {
			fmt.Println(d.Message)
		} else {
			fmt.Println("ok")
		}
	default:
		fmt.Println("ok")
	}
	return nil
}

// renderBroadcast prints a broadcast's outcome: the summary line, then which
// sessions got it now and which will get it when their agent is idle.
func renderBroadcast(d *protocol.BroadcastData) string {
	var b strings.Builder
	b.WriteString(d.Message + "\n")
	for _, g := range []struct {
		label string
		ids   []string
	}{{"delivered", d.Delivered}, {"deferred", d.Queued}, {"skipped", d.Skipped}} {
		if len(g.ids) > 0 {
			fmt.Fprintf(&b, "  %-9s %s\n", g.label+":", strings.Join(g.ids, ", "))
		}
	}
	return b.String()
}

// renderCheckpoints prints a session's checkpoints, newest last.
func renderCheckpoints(d *protocol.CheckpointsData) string {
	if len(d.Checkpoints) == 0 {
		return "no checkpoints yet — one is recorded each time the agent ends a turn\n"
	}
	var b strings.Builder
	for _, c := range d.Checkpoints {
		fmt.Fprintf(&b, "#%-4d %s  %-8.8s  %s\n", c.Seq, c.Created.Local().Format("2006-01-02 15:04:05"), c.SHA, c.Label)
	}
	if !d.Restorable {
		b.WriteString("(the agent is mid-turn — restore is refused until it finishes)\n")
	}
	return b.String()
}

// renderDiffText prints a DiffData as a plain unified diff.
func renderDiffText(d *protocol.DiffData) string {
	var b strings.Builder
	fmt.Fprintf(&b, "against %s (%.8s), %d file(s)\n", d.Base, d.MergeBase, len(d.Files))
	for _, f := range d.Files {
		old := f.OldPath
		if old == "" {
			old = f.Path
		}
		fmt.Fprintf(&b, "--- a/%s\n+++ b/%s\n", old, f.Path)
		switch {
		case f.Binary:
			b.WriteString("(binary file)\n")
		case f.TooLarge:
			b.WriteString("(diff too large to show)\n")
		default:
			b.WriteString(f.Patch)
		}
	}
	if d.Truncated {
		b.WriteString("(truncated — too large to show in full)\n")
	}
	return b.String()
}

func renderStatus(d *protocol.StatusData) string {
	var b strings.Builder
	runtimeState := "ok"
	if !d.RuntimeOK {
		runtimeState = "missing tools"
		if d.RuntimeErr != "" {
			runtimeState = d.RuntimeErr
		}
	}
	fmt.Fprintf(&b, "runtime: %s   linear: %s\n\n",
		yesNoStyled(d.RuntimeOK, runtimeState, runtimeState),
		linearHealth(d.LinearDisabled, d.LinearOK, "ok", "error"))
	rows := make([][]string, 0, len(d.Polls))
	for _, p := range d.Polls {
		rows = append(rows, []string{
			p.Name, yesNo(p.Enabled), fmtAgo(p.LastRun), fmtAgo(p.LastSpawn), yesNo(p.Running), p.LastError,
		})
	}
	b.WriteString(renderTable([]string{"POLL", "ENABLED", "LAST RUN", "LAST SPAWN", "RUNNING", "ERROR"}, rows))
	if s := spendSummary(d.Usage); s != "" {
		b.WriteString("\n" + s)
	}
	if a := d.LinearAgent; a != nil {
		state := yesNoStyled(a.Connected, "connected", "not connected")
		fmt.Fprintf(&b, "\nlinear agent: %s", state)
		if a.AgentName != "" {
			fmt.Fprintf(&b, " as %s", a.AgentName)
		}
		fmt.Fprintf(&b, "   last poll: %s", fmtAgo(a.LastPoll))
		if a.Webhook != "" {
			fmt.Fprintf(&b, "   webhook: %s", a.Webhook)
		}
		if a.OnlyMine {
			b.WriteString("   only mine")
		}
		if a.HubClaim != "" {
			fmt.Fprintf(&b, "   hub claim: %s", a.HubClaim)
		}
		if a.Waiting > 0 {
			fmt.Fprintf(&b, "   waiting on others: %d", a.Waiting)
		}
		b.WriteString("\n")
		if a.LastError != "" {
			b.WriteString(badText.Render("✗ "+a.LastError) + "\n")
		}
	}
	return b.String()
}

func renderMatches(d *protocol.PollOnceData) string {
	var b strings.Builder
	mode := ""
	if d.DryRun {
		mode = " (dry-run)"
	}
	fmt.Fprintf(&b, "poll %s%s: %d match(es)\n\n", d.Poll, mode, len(d.Matches))
	for _, pr := range d.Problems {
		b.WriteString(badText.Render("✗ "+pr) + "\n")
	}
	if len(d.Problems) > 0 {
		b.WriteString("\n")
	}
	rows := make([][]string, 0, len(d.Matches))
	for _, m := range d.Matches {
		rows = append(rows, []string{m.Identifier, m.Title, m.Action, m.Reason})
	}
	b.WriteString(renderTable([]string{"IDENTIFIER", "TITLE", "ACTION", "REASON"}, rows))
	return b.String()
}

func colWidths(headers []string, rows [][]string) []int {
	w := make([]int, len(headers))
	for i, h := range headers {
		w[i] = lipgloss.Width(h)
	}
	for _, r := range rows {
		for i, c := range r {
			if i < len(w) && lipgloss.Width(c) > w[i] {
				w[i] = lipgloss.Width(c)
			}
		}
	}
	return w
}

func padCells(cells []string, w []int) string {
	parts := make([]string, len(cells))
	for i, c := range cells {
		n := 0
		if i < len(w) {
			n = w[i] - lipgloss.Width(c)
		}
		if n < 0 {
			n = 0
		}
		parts[i] = c + strings.Repeat(" ", n)
	}
	return strings.TrimRight(strings.Join(parts, "  "), " ")
}

func renderTable(headers []string, rows [][]string) string {
	w := colWidths(headers, rows)
	var b strings.Builder
	b.WriteString(tblHeader.Render(padCells(headers, w)) + "\n")
	if len(rows) == 0 {
		b.WriteString(faintText.Render("(none)") + "\n")
	}
	for _, r := range rows {
		b.WriteString(padCells(r, w) + "\n")
	}
	return b.String()
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

func yesNoStyled(v bool, yes, no string) string {
	if v {
		return goodText.Render(yes)
	}
	return badText.Render(no)
}

func fmtAgo(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return timefmt.Phrase(t, time.Now())
}

// Logs prints daemon.log lines, filtered to lines containing "[<poll>]" when
// poll is non-empty. With follow it re-reads appended bytes every 500ms until
// SIGINT/SIGTERM.
func Logs(poll string, follow bool) error {
	home, err := config.Home()
	if err != nil {
		return err
	}
	path := filepath.Join(home, "daemon.log")
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("no log file at %s (has the daemon run yet?)", path)
	}
	if err != nil {
		return err
	}
	defer f.Close()

	match := func(line string) bool {
		return poll == "" || strings.Contains(line, "["+poll+"]")
	}

	var (
		off     int64
		partial string
	)
	readNew := func() error {
		fi, err := f.Stat()
		if err != nil {
			return err
		}
		size := fi.Size()
		if size < off { // truncated/rotated in place: start over
			off, partial = 0, ""
		}
		if size == off {
			return nil
		}
		buf := make([]byte, size-off)
		n, err := f.ReadAt(buf, off)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		off += int64(n)
		lines := strings.Split(partial+string(buf[:n]), "\n")
		partial = lines[len(lines)-1] // incomplete tail (or "")
		for _, ln := range lines[:len(lines)-1] {
			if match(ln) {
				fmt.Println(ln)
			}
		}
		return nil
	}

	if err := readNew(); err != nil {
		return err
	}
	if !follow {
		if partial != "" && match(partial) {
			fmt.Println(partial)
		}
		return nil
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-sig:
			return nil
		case <-ticker.C:
			if err := readNew(); err != nil {
				return err
			}
		}
	}
}

// RequestResponse sends one request and returns the daemon's whole Response.
// The error is the TRANSPORT's only (no daemon, a broken socket); a daemon
// that refused the request answers with OK=false. For callers that fall back
// to a local path when the daemon is not running.
func RequestResponse(req protocol.Request) (*protocol.Response, error) { return request(req) }

// Request sends one request to the daemon and returns its Data payload, or the
// daemon's error. For CLI subcommands that act on the reply themselves instead
// of letting Send print it.
func Request(req protocol.Request) (json.RawMessage, error) {
	resp, err := request(req)
	if err != nil {
		return nil, err
	}
	if !resp.OK {
		if resp.Error == "" {
			return nil, errors.New("daemon reported failure")
		}
		return nil, errors.New(resp.Error)
	}
	return resp.Data, nil
}

func linearHealth(disabled, ok bool, healthy, unhealthy string) string {
	if disabled {
		return faintText.Render("off")
	}
	return yesNoStyled(ok, healthy, unhealthy)
}
