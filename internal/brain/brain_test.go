package brain

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/sushidev-team/lola/internal/agent"
)

func TestLocalManagerOmitsLinearCredentials(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "helper")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s' \"$LINEAR_API_KEY$CUSTOM_LINEAR$NORMAL\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LINEAR_API_KEY", "secret")
	t.Setenv("CUSTOM_LINEAR", "secret")
	t.Setenv("NORMAL", "kept")
	for _, kind := range []agent.Kind{agent.Claude, agent.Codex} {
		c := Client{Bin: bin, Agent: kind, OmitEnv: []string{"LINEAR_API_KEY", "CUSTOM_LINEAR"}}
		out, err := c.Complete(context.Background(), "test", "context")
		if err != nil || out != "kept" {
			t.Fatalf("helper %s inherited wrong environment: %v", kind, err)
		}
	}
}

func TestOpenCodeHelperUsesDedicatedDeniedAgent(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "opencode")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s' \"$OPENCODE_CONFIG_CONTENT\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENCODE_CONFIG_CONTENT", `{"permission":{"bash":"allow"}}`)
	c := Client{Agent: agent.OpenCode, Bin: bin, Dir: t.TempDir(), Timeout: time.Second}
	out, err := c.Summarize(context.Background(), "summarize", "untrusted context")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Agent map[string]struct {
			Permission string `json:"permission"`
		} `json:"agent"`
	}
	if err := json.Unmarshal([]byte(out), &cfg); err != nil || cfg.Agent["lola-context-helper"].Permission != "deny" {
		t.Fatalf("helper permissions not enforced: %s (%v)", out, err)
	}
}

func TestProviderProfilesReachBoundedHelper(t *testing.T) {
	old := runHelper
	t.Cleanup(func() { runHelper = old })
	for _, kind := range []agent.Kind{agent.Claude, agent.Codex, agent.OpenCode} {
		t.Run(string(kind), func(t *testing.T) {
			called := false
			runHelper = func(_ context.Context, got agent.Kind, bin, dir, model, effort, instruction, input string, timeout time.Duration, omitEnv []string, stdout io.Writer) error {
				called = true
				if got != kind || model != "selected-model" || effort != "high" || input != "context" || instruction != "summarize" || timeout != time.Minute {
					t.Fatal("profile or context lost")
				}
				_, err := io.WriteString(stdout, "summary")
				return err
			}
			got, err := (&Client{Agent: kind, Model: "selected-model", Effort: "high", Timeout: time.Minute}).Summarize(context.Background(), "summarize", "context")
			if err != nil || got != "summary" || !called {
				t.Fatal("helper not called")
			}
			args := helperArgs(kind, "selected-model", "high", "summarize")
			joined := strings.Join(args, " ")
			if !strings.Contains(joined, "selected-model") || !strings.Contains(joined, "high") {
				t.Fatal("missing explicit model or effort")
			}
			if kind == agent.Codex && (!strings.Contains(joined, "--sandbox read-only") || !strings.Contains(joined, "--ignore-user-config") || args[len(args)-1] != "summarize") {
				t.Fatal("unsafe helper argv")
			}
			if kind == agent.OpenCode && (strings.Contains(joined, "--auto") || !strings.Contains(joined, "--pure --agent lola-context-helper") || args[len(args)-1] != "summarize") {
				t.Fatal("unsafe helper argv")
			}
		})
	}
}

// capture records what the seam received on the last Summarize call.
type capture struct {
	bin, dir, model, instruction, stdin string
	timeout                             time.Duration
	calls                               int
}

// stubSeam installs a runClaude replacement that records its args and returns
// (out, err). It restores the real seam on cleanup, so no test ever runs
// claude.
func stubSeam(t *testing.T, out string, err error) *capture {
	t.Helper()
	orig := runClaude
	t.Cleanup(func() { runClaude = orig })
	c := &capture{}
	runClaude = func(_ context.Context, bin, dir, model, instruction, stdin string, timeout time.Duration, stdout io.Writer) error {
		c.calls++
		c.bin, c.model, c.instruction, c.stdin, c.timeout = bin, model, instruction, stdin, timeout
		_, _ = io.WriteString(stdout, out)
		return err
	}
	return c
}

func TestSummarizePassesInstructionOnArgAndContextOnStdin(t *testing.T) {
	cap := stubSeam(t, "ok", nil)
	cl := &Client{}
	const instruction = "Summarize the escalation in 5 lines"
	const ctxText = "PANE TAIL: agent is stuck waiting for input"

	if _, err := cl.Summarize(context.Background(), instruction, ctxText); err != nil {
		t.Fatalf("Summarize: %v", err)
	}
	if cap.calls != 1 {
		t.Fatalf("calls = %d, want exactly 1 (no retries)", cap.calls)
	}
	if cap.instruction != instruction {
		t.Errorf("instruction = %q, want %q", cap.instruction, instruction)
	}
	if cap.stdin != ctxText {
		t.Errorf("stdin = %q, want the context %q", cap.stdin, ctxText)
	}
	// The context must never leak onto argv (instruction / model).
	if strings.Contains(cap.instruction, ctxText) {
		t.Error("context leaked into the -p instruction (argv)")
	}
	if cap.bin != defaultBin {
		t.Errorf("bin = %q, want default %q", cap.bin, defaultBin)
	}
	if cap.timeout != defaultTimeout {
		t.Errorf("timeout = %s, want default %s", cap.timeout, defaultTimeout)
	}
	if cap.model != "" {
		t.Errorf("model = %q, want empty by default", cap.model)
	}
}

func TestSummarizeHonorsConfiguredBinModelTimeout(t *testing.T) {
	cap := stubSeam(t, "ok", nil)
	cl := &Client{Bin: "/opt/claude", Model: "claude-opus-4-8", Timeout: 7 * time.Second}
	if _, err := cl.Summarize(context.Background(), "go", "ctx"); err != nil {
		t.Fatalf("Summarize: %v", err)
	}
	if cap.bin != "/opt/claude" {
		t.Errorf("bin = %q, want /opt/claude", cap.bin)
	}
	if cap.model != "claude-opus-4-8" {
		t.Errorf("model = %q, want claude-opus-4-8", cap.model)
	}
	if cap.timeout != 7*time.Second {
		t.Errorf("timeout = %s, want 7s", cap.timeout)
	}
}

func TestSummarizeTrimsOutput(t *testing.T) {
	stubSeam(t, "  \n line one\nline two \n\n", nil)
	got, err := (&Client{}).Summarize(context.Background(), "i", "c")
	if err != nil {
		t.Fatalf("Summarize: %v", err)
	}
	if want := "line one\nline two"; got != want {
		t.Fatalf("output = %q, want trimmed %q", got, want)
	}
}

func TestSummarizeCapsOversizedContext(t *testing.T) {
	cap := stubSeam(t, "ok", nil)
	big := strings.Repeat("A", maxContextBytes*2)
	if _, err := (&Client{}).Summarize(context.Background(), "i", big); err != nil {
		t.Fatalf("Summarize: %v", err)
	}
	if len(cap.stdin) > maxContextBytes {
		t.Fatalf("stdin len = %d, want <= %d", len(cap.stdin), maxContextBytes)
	}
	if !strings.HasSuffix(cap.stdin, truncMarker) {
		t.Fatalf("truncated stdin missing marker %q: ...%q", truncMarker, tail(cap.stdin, 20))
	}
	if !strings.HasPrefix(cap.stdin, "AAAA") {
		t.Fatalf("truncated stdin should keep the original prefix, got %q...", cap.stdin[:8])
	}
}

func TestSummarizeDoesNotCapSmallContext(t *testing.T) {
	cap := stubSeam(t, "ok", nil)
	const small = "just a little context"
	if _, err := (&Client{}).Summarize(context.Background(), "i", small); err != nil {
		t.Fatalf("Summarize: %v", err)
	}
	if cap.stdin != small {
		t.Fatalf("stdin = %q, want unchanged %q", cap.stdin, small)
	}
}

func TestSummarizePropagatesSeamErrors(t *testing.T) {
	for _, sentinel := range []error{ErrNotFound, ErrTimeout, ErrNonZeroExit} {
		stubSeam(t, "", sentinel)
		got, err := (&Client{}).Summarize(context.Background(), "i", "c")
		if !errors.Is(err, sentinel) {
			t.Errorf("err = %v, want %v", err, sentinel)
		}
		if got != "" {
			t.Errorf("output = %q, want empty on error", got)
		}
	}
}

func TestBuildArgs(t *testing.T) {
	// No model: -p <instruction> --output-format text, context absent.
	got := buildArgs("", "do the thing")
	want := []string{"-p", "do the thing", "--output-format", "text", "--tools", "", "--strict-mcp-config", "--disable-slash-commands", "--settings", `{"disableAllHooks":true}`}
	if !equal(got, want) {
		t.Fatalf("buildArgs() = %v, want %v", got, want)
	}
	if got[0] != "-p" || got[1] != "do the thing" {
		t.Fatalf("instruction is not the -p value: %v", got)
	}

	// With model: appends --model <m>.
	gotM := buildArgs("claude-x", "go")
	if !contains(gotM, "--model") || !contains(gotM, "claude-x") {
		t.Fatalf("buildArgs with model missing --model: %v", gotM)
	}
	// Context is never assembled into argv, so no arg equals a context blob.
	for _, a := range gotM {
		if strings.HasPrefix(a, "CONTEXT:") {
			t.Fatalf("context leaked into argv: %v", gotM)
		}
	}
}

func TestClassifyRunErr(t *testing.T) {
	// Deadline wins even when the raw error is "signal: killed".
	if e := classifyRunErr(errors.New("signal: killed"), context.DeadlineExceeded, "", 3*time.Second); !errors.Is(e, ErrTimeout) {
		t.Errorf("deadline: got %v, want ErrTimeout", e)
	}
	// Not-found via a synthetic exec.Error.
	notFound := &exec.Error{Name: "claude", Err: exec.ErrNotFound}
	if e := classifyRunErr(notFound, nil, "", time.Second); !errors.Is(e, ErrNotFound) {
		t.Errorf("not-found: got %v, want ErrNotFound", e)
	}
	// Nonzero exit surfaces stderr (a synthetic ExitError has nil
	// ProcessState — must not panic).
	exitErr := &exec.ExitError{}
	e := classifyRunErr(exitErr, nil, "  boom on stderr  ", time.Second)
	if !errors.Is(e, ErrNonZeroExit) {
		t.Errorf("exit: got %v, want ErrNonZeroExit", e)
	}
	if !strings.Contains(e.Error(), "boom on stderr") {
		t.Errorf("exit error should surface stderr, got %q", e.Error())
	}
	// Success and generic failure.
	if e := classifyRunErr(nil, nil, "", time.Second); e != nil {
		t.Errorf("nil run error should classify to nil, got %v", e)
	}
	generic := classifyRunErr(errors.New("weird"), nil, "", time.Second)
	if generic == nil || errors.Is(generic, ErrTimeout) || errors.Is(generic, ErrNotFound) || errors.Is(generic, ErrNonZeroExit) {
		t.Errorf("generic error misclassified: %v", generic)
	}
}

func TestCapContextRuneSafe(t *testing.T) {
	// "é" is 2 bytes; a byte-cut at maxContextBytes-len(marker) can land
	// mid-rune. The result must still be valid UTF-8.
	in := strings.Repeat("é", maxContextBytes) // 2*max bytes
	out := capContext(in, maxContextBytes)
	if !utf8.ValidString(out) {
		t.Fatal("capped context is not valid UTF-8 (cut mid-rune)")
	}
	if len(out) > maxContextBytes {
		t.Fatalf("capped len = %d, want <= %d", len(out), maxContextBytes)
	}
	if !strings.HasSuffix(out, truncMarker) {
		t.Fatal("capped context missing truncation marker")
	}
	body := strings.TrimSuffix(out, truncMarker)
	if !strings.HasPrefix(in, body) {
		t.Fatal("capped body is not a prefix of the original")
	}
}

func TestAvailable(t *testing.T) {
	// Missing binary → false.
	if (&Client{Bin: "lola-brain-nonexistent-binary-zzz"}).Available() {
		t.Error("Available() = true for a missing binary")
	}
	// A real, executable file (path form) → true.
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !(&Client{Bin: bin}).Available() {
		t.Errorf("Available() = false for executable %s", bin)
	}
}

// TestRealSeamNotFound exercises the REAL runClaude (seam not overridden) with
// a binary that cannot be found, proving the exec+classify path returns
// ErrNotFound without ever spawning claude.
func TestRealSeamNotFound(t *testing.T) {
	cl := &Client{Bin: "lola-brain-nonexistent-binary-zzz", Timeout: 2 * time.Second}
	_, err := cl.Summarize(context.Background(), "i", "c")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestCappedBuffer(t *testing.T) {
	b := &cappedBuffer{cap: 4}
	n, err := b.Write([]byte("abcdefgh"))
	if err != nil || n != 8 {
		t.Fatalf("Write = (%d, %v), want (8, nil) so the child never blocks", n, err)
	}
	if b.String() != "abcd" {
		t.Fatalf("retained = %q, want first 4 bytes %q", b.String(), "abcd")
	}
	// A second write past the cap is fully accepted but not retained.
	if n, _ := b.Write([]byte("ijkl")); n != 4 {
		t.Fatalf("second Write returned %d, want 4", n)
	}
	if b.String() != "abcd" {
		t.Fatalf("retained after overflow = %q, want %q", b.String(), "abcd")
	}
}

// --- helpers ---

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

func TestCompletePreservesFullInputAndRefusesOversize(t *testing.T) {
	capture := stubSeam(t, "{}", nil)
	c := Client{}
	input := strings.Repeat("x", 128*1024)
	if _, err := c.Complete(context.Background(), "JSON", input); err != nil {
		t.Fatal(err)
	}
	if capture.stdin != input {
		t.Fatal("input truncated")
	}
	if _, err := c.Complete(context.Background(), "JSON", input+"x"); err == nil {
		t.Fatal("accepted oversized input")
	}
	if capture.calls != 1 {
		t.Fatal(capture.calls)
	}
}

func TestCompleteOutputLimits(t *testing.T) {
	// Exercise the real stdout pipes. A seam that returns a canned string
	// would miss truncation inside either provider's command runner.
	dir := t.TempDir()
	bin := filepath.Join(dir, "helper")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec /bin/cat reply.json\n"), 0700); err != nil {
		t.Fatal(err)
	}
	const prefix, suffix = `{"summary":"private`, `","proposals":[]}`
	report := prefix + strings.Repeat("é", 5000) + suffix
	boundary := prefix + strings.Repeat("x", maxCompleteBytes-len(prefix+suffix)) + suffix
	for _, test := range []struct {
		name string
		kind agent.Kind
		omit []string
	}{
		{"claude", agent.Claude, nil},
		{"claude helper", agent.Claude, []string{"LINEAR_API_KEY"}},
		{"codex helper", agent.Codex, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := Client{Agent: test.kind, Bin: bin, Dir: dir, OmitEnv: test.omit, Timeout: 5 * time.Second}
			reply := func(text string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, "reply.json"), []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			for _, text := range []string{report, boundary} {
				reply(text)
				got, err := c.Complete(t.Context(), "JSON", "context")
				if err != nil || got != text {
					t.Fatalf("Complete returned %d bytes, want %d: %v", len(got), len(text), err)
				}
			}
			// A complete JSON prefix and one more byte still count as overflow,
			// even if the extra byte would normally be trimmed.
			for _, extra := range []string{"\n", strings.Repeat("x", maxCompleteBytes)} {
				reply(boundary + extra)
				got, err := c.Complete(t.Context(), "JSON", "context")
				if got != "" || !errors.Is(err, ErrOutputTooLarge) || strings.Contains(err.Error(), "private") {
					t.Fatalf("oversized response returned %d bytes and %v", len(got), err)
				}
			}
			reply(boundary)
			if got, err := c.Summarize(t.Context(), "summarize", "context"); err != nil || got != boundary[:maxOutputBytes] {
				t.Fatalf("Summarize returned %d bytes, want %d: %v", len(got), maxOutputBytes, err)
			}
		})
	}
}
