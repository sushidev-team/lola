// Package brain runs Lola's bounded, opt-in headless summaries and structured
// completions.
//
// Hard contract — read before wiring this anywhere:
//
//   - Caller-owned opt-in: notifications and PR comments use [brain].enabled;
//     explicitly requested planning has its own entry point.
//     This package has no global state and changes no behavior on its own; a
//     disabled brain is simply never constructed.
//   - READ-ONLY + BOUNDED. Each summary is exactly one configured agent invocation
//     with a hard context.WithTimeout (default 120s), a size-capped context
//     (~12KB) on STDIN, and a bounded stdout read (~8KB). No loops, no
//     retries: on any error or timeout the caller falls back to its generic
//     template. Callers use one-shot guards or content caches so polling
//     does not repeatedly summarize unchanged context.
//   - Complete requires the entire input and output and refuses overflow.
//     Callers must validate the structured result before acting on it.
//   - UNTRUSTED OUTPUT. The context fed to claude is attacker-influenceable.
//     A summary is for human display. It must NEVER be fed back into the
//     worker agent (tmux send-keys) — that would be prompt-injection straight
//     into the control path.
//
// Auth is inherited from the selected CLI. This package never reads or logs
// credentials; errors retain the CLI’s own diagnostic text.
package brain

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sushidev-team/lola/internal/agent"
	"github.com/sushidev-team/lola/internal/lolaenv"
)

const (
	// defaultBin is the claude executable resolved via PATH when Client.Bin
	// is empty. launchd contexts should set an absolute path.
	defaultBin = "claude"
	// defaultTimeout bounds a single Summarize call when Client.Timeout == 0.
	defaultTimeout = 120 * time.Second
	// maxContextBytes caps the context delivered on stdin. Oversized context
	// is truncated with truncMarker so a runaway diff/log can never blow the
	// prompt (or memory) up.
	maxContextBytes = 12 * 1024
	// maxOutputBytes bounds the prefix retained for a short summary.
	maxOutputBytes = 8 * 1024
	// A full report can include four tasks and JSON-escaped Unicode text.
	maxCompleteBytes = 1 << 20
	// maxStderrBytes bounds retained stderr surfaced in error messages.
	maxStderrBytes = 4 * 1024
	// truncMarker terminates a truncated context so the human (and claude)
	// can see the input was cut.
	truncMarker = "\n…[truncated]"
)

// Distinct, testable error classes. Callers key on these to skip gracefully
// (any of them means "fall back to the generic template").
var (
	// ErrNotFound: the claude binary was not found on PATH.
	ErrNotFound = errors.New("brain: claude not found on PATH")
	// ErrTimeout: the invocation hit its hard deadline and was killed.
	ErrTimeout = errors.New("brain: summarize timed out")
	// ErrNonZeroExit: claude ran but exited nonzero.
	ErrNonZeroExit = errors.New("brain: claude exited nonzero")
	// ErrOutputTooLarge means Complete discarded an oversized response.
	ErrOutputTooLarge = errors.New("brain: AI output exceeds 1 MiB")
)

// Client runs bounded headless claude summaries. The zero value is usable and
// resolves "claude" via PATH with a 120s timeout.
type Client struct {
	Agent  agent.Kind
	Effort string
	// OmitEnv leaves named daemon credentials out of this helper process.
	OmitEnv []string
	// Bin is the claude executable; empty resolves "claude" via PATH.
	Bin string
	// Model, when non-empty, is passed as `--model <m>`; empty lets claude
	// pick its configured default. This is the "field" in "set via a
	// field/param".
	Model string
	// Timeout bounds one Summarize call; 0 means defaultTimeout.
	Timeout time.Duration
	// Dir is the working directory the run starts in; "" inherits the
	// daemon's. lola points it at a fixed directory of its own so claude-code
	// files every helper transcript under ONE ~/.claude/projects slug, which
	// is how internal/usage attributes this spend (see daemon/usage.go).
	Dir string
}

func (c *Client) bin() string {
	if c.Bin != "" {
		return c.Bin
	}
	if c.Agent != "" {
		return agent.Parse(string(c.Agent)).Binary()
	}
	return defaultBin
}

func (c *Client) timeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return defaultTimeout
}

// Available reports whether the configured claude binary resolves on PATH.
// Callers use it to decide up front whether to attempt a summary at all
// (doctor performs the richer version check).
func (c *Client) Available() bool {
	_, err := exec.LookPath(c.bin())
	return err == nil
}

// Summarize runs `<bin> -p <instruction> --output-format text` (plus
// `--model <Model>` when set), delivering contextText on STDIN — never on
// argv, because it can be large and secret-adjacent. contextText is capped to
// ~12KB before sending. It returns claude's trimmed stdout, or one of
// ErrNotFound / ErrTimeout / ErrNonZeroExit on failure. It makes exactly one
// attempt with a hard timeout; it never retries.
func (c *Client) Summarize(ctx context.Context, instruction, contextText string) (string, error) {
	stdout := &cappedBuffer{cap: maxOutputBytes}
	if err := c.complete(ctx, instruction, capContext(contextText, maxContextBytes), stdout); err != nil {
		return "", err
	}
	return strings.TrimSpace(stdout.String()), nil
}

// Complete uses the same tool-free invocation as Summarize. It rejects inputs
// over 128 KiB and outputs over 1 MiB so callers never parse a partial result.
func (c *Client) Complete(ctx context.Context, instruction, contextText string) (string, error) {
	if len(contextText) > 128*1024 {
		return "", errors.New("AI input exceeds 128 KiB; split the changes into a smaller batch")
	}
	stdout := &cappedBuffer{cap: maxCompleteBytes}
	if err := c.complete(ctx, instruction, contextText, stdout); err != nil {
		return "", err
	}
	if stdout.overflow {
		return "", ErrOutputTooLarge
	}
	return strings.TrimSpace(stdout.String()), nil
}

func (c *Client) complete(ctx context.Context, instruction, contextText string, stdout io.Writer) error {
	if (c.Agent == "" || c.Agent == agent.Claude) && c.Effort == "" && len(c.OmitEnv) == 0 {
		return runClaude(ctx, c.bin(), c.Dir, c.Model, instruction, contextText, c.timeout(), stdout)
	}
	return runHelper(ctx, c.Agent, c.bin(), c.Dir, c.Model, c.Effort, instruction, contextText, c.timeout(), c.OmitEnv, stdout)
}

// runClaude is the exec seam. Tests override it to assert the bin, model,
// instruction (the -p arg), stdin (the context — asserted to NOT be on argv),
// and timeout WITHOUT running claude. The real implementation applies the
// hard timeout and streams context on stdin and results to the caller's buffer.
//
// The `model` parameter is threaded through the seam deliberately: it is the
// only way an optional `--model` can reach the real argv, since this is a
// package-level var with no access to the Client value.
var runClaude = func(ctx context.Context, bin, dir, model, instruction, stdin string, timeout time.Duration, stdout io.Writer) error {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(cctx, bin, buildArgs(model, instruction)...)
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second
	cmd.Stdin = strings.NewReader(stdin) // context on stdin, never argv
	stderr := &cappedBuffer{cap: maxStderrBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	// cmd.Env left nil: the child inherits the daemon env (claude auth /
	// ANTHROPIC_API_KEY). This package never touches that key.

	err := cmd.Run()
	return classifyRunErr(err, cctx.Err(), stderr.String(), timeout)
}

// runHelper keeps helper work bounded and independent of interactive agent settings.
var runHelper = func(ctx context.Context, kind agent.Kind, bin, dir, model, effort, instruction, stdin string, timeout time.Duration, omitEnv []string, stdout io.Writer) error {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	kind = agent.Parse(string(kind))
	args := helperArgs(kind, model, effort, instruction)
	cmd := exec.CommandContext(cctx, bin, args...)
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second
	cmd.Stdin = strings.NewReader(stdin)
	if kind == agent.OpenCode {
		// This dedicated agent's deny rules apply after global user permissions.
		cmd.Env = append(os.Environ(), `OPENCODE_CONFIG_CONTENT={"agent":{"lola-context-helper":{"mode":"primary","permission":"deny"}}}`)
	}
	if len(omitEnv) > 0 {
		cmd.Env = lolaenv.Omit(cmd.Environ(), omitEnv)
	}
	stderr := &cappedBuffer{cap: maxStderrBytes}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()
	return classifyRunErr(err, cctx.Err(), stderr.String(), timeout)
}

func helperArgs(kind agent.Kind, model, effort, instruction string) []string {
	if kind == agent.Claude {
		return append(buildArgs(model, instruction), agent.EffortArgs(kind, effort)...)
	}
	args := []string{"exec", "--sandbox", "read-only", "--skip-git-repo-check", "--ignore-user-config", "--disable", "shell_tool", "--disable", "apps", "--disable", "multi_agent", "-c", `web_search="disabled"`}
	if kind == agent.OpenCode {
		args = []string{"run", "--pure", "--agent", "lola-context-helper"}
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, agent.EffortArgs(kind, effort)...)
	return append(args, instruction)
}

// buildArgs assembles the claude argv. The instruction is the `-p` prompt;
// the context is NEVER here (it goes on stdin). Output is forced to text.
func buildArgs(model, instruction string) []string {
	// Context is untrusted data; helpers must have no tools or MCP servers.
	args := []string{"-p", instruction, "--output-format", "text", "--tools", "", "--strict-mcp-config", "--disable-slash-commands", "--settings", `{"disableAllHooks":true}`}
	if model != "" {
		args = append(args, "--model", model)
	}
	return args
}

// classifyRunErr maps a raw exec result to a distinct sentinel. Deadline is
// checked first because a killed process surfaces as "signal: killed", not as
// a deadline error. Surfaced stderr is claude's own text; this package never
// puts a key in it.
func classifyRunErr(runErr, ctxErr error, stderr string, timeout time.Duration) error {
	if errors.Is(ctxErr, context.DeadlineExceeded) {
		return fmt.Errorf("%w after %s", ErrTimeout, timeout)
	}
	if runErr == nil {
		return nil
	}
	if errors.Is(runErr, exec.ErrNotFound) {
		return fmt.Errorf("%w: %v", ErrNotFound, runErr)
	}
	var ee *exec.ExitError
	if errors.As(runErr, &ee) {
		if s := strings.TrimSpace(stderr); s != "" {
			return fmt.Errorf("%w (%s): %s", ErrNonZeroExit, exitStatus(ee), s)
		}
		return fmt.Errorf("%w (%s)", ErrNonZeroExit, exitStatus(ee))
	}
	return fmt.Errorf("brain: AI helper run failed: %w", runErr)
}

// exitStatus renders an ExitError's code, guarding a nil ProcessState (which
// a synthetic ExitError may carry) so classification never panics.
func exitStatus(ee *exec.ExitError) string {
	if ee.ProcessState == nil {
		return "exit status unknown"
	}
	return fmt.Sprintf("exit status %d", ee.ExitCode())
}

// capContext truncates s to at most max bytes, appending truncMarker (on a
// UTF-8 rune boundary) when it cuts. Short input is returned unchanged.
func capContext(s string, max int) string {
	if len(s) <= max {
		return s
	}
	keep := max - len(truncMarker)
	if keep < 0 {
		keep = 0
	}
	return trimPartialRune(s[:keep]) + truncMarker
}

// trimPartialRune drops a trailing partial UTF-8 sequence left by a byte-slice
// cut, so the truncated context never ends mid-rune.
func trimPartialRune(s string) string {
	for len(s) > 0 {
		if r, size := utf8.DecodeLastRuneInString(s); r == utf8.RuneError && size <= 1 {
			s = s[:len(s)-1]
			continue
		}
		break
	}
	return s
}

// cappedBuffer accumulates at most cap bytes but keeps accepting (and
// discarding) the rest, so a chatty child never blocks on a full pipe while
// memory stays bounded.
type cappedBuffer struct {
	buf      bytes.Buffer
	cap      int
	overflow bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	room := b.cap - b.buf.Len()
	if len(p) > room {
		b.overflow = true
	}
	b.buf.Write(p[:min(room, len(p))])
	return len(p), nil
}

func (b *cappedBuffer) String() string { return b.buf.String() }
