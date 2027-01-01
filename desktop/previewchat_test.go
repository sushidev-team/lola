package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sushidev-team/lola/internal/protocol"
)

func TestPreviewQuestionUsesSessionsProviderAndQuotedInput(t *testing.T) {
	writeTestConfig(t, minimalConfig)
	bin := t.TempDir()
	// Echo stdin from a stand-in for the session's CLI. A real provider is never invoked.
	if err := os.WriteFile(filepath.Join(bin, "codex"), []byte("#!/bin/sh\nexec /bin/cat\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	s := &PreviewService{sessions: func() (protocol.SessionsData, error) {
		return protocol.SessionsData{Sessions: []protocol.SessionInfo{{ID: "order", Agent: "codex"}}}, nil
	}}
	evidence := `{"selection":{"text":"01.12.2026"}}`
	out, err := s.AskQuestion(t.Context(), "order", "What does this mean?", evidence)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Question string
		Preview  json.RawMessage
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Question != "What does this mean?" || string(got.Preview) != evidence {
		t.Fatalf("helper received %q", out)
	}
	for _, tc := range []struct{ session, question, context string }{
		{"missing", "question", evidence}, {"order", "  ", evidence}, {"order", "question", strings.Repeat("x", 100*1024)},
	} {
		if _, err := s.AskQuestion(t.Context(), tc.session, tc.question, tc.context); err == nil {
			t.Fatalf("accepted invalid request for %q", tc.session)
		}
	}
}

func TestPreviewQuestionSearchesOnlyThePreviewApp(t *testing.T) {
	writeTestConfig(t, minimalConfig)
	app := t.TempDir()
	if err := os.Mkdir(filepath.Join(app, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	source := strings.Repeat("\n", 30) + "<section v-if=\"expiries.length\">{{ t('expiresAfter') }}</section>"
	for name, content := range map[string]string{
		"Pool.vue": source, "de.ts": "expiresAfter: 'Verfällt nach'",
	} {
		if err := os.WriteFile(filepath.Join(app, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const url = "http://localhost:4200"
	session := protocol.SessionInfo{ID: "pool", Agent: "codex", Sandbox: "docker", Stack: true, Apps: []protocol.SessionApp{
		{Name: "other", Worktree: t.TempDir(), DevURLs: []string{"http://localhost:4300"}},
		{Name: "hours", Worktree: app, DevURLs: []string{url + "/pools"}},
	}}
	svc := &PreviewService{sessions: func() (protocol.SessionsData, error) {
		return protocol.SessionsData{Sessions: []protocol.SessionInfo{session}}, nil
	}}
	bin := t.TempDir()
	// The provider can request literal lookups, but gets neither shell tools
	// nor a working directory inside the app. Follow a translation key.
	const script = `#!/bin/sh
case "$PWD" in */helpers) ;; *) exit 5;; esac
case "$*" in *"--disable shell_tool"*"Continue in Conversation"*) ;; *) exit 6;; esac
input=$(/bin/cat)
case "$input" in
  *"Pool.vue"*"31 "*"expiries.length"*) echo 'Shown for nonempty expiries. See Pool.vue:31.' ;;
  *"de.ts"*"expiresAfter"*) echo '{"search":["expiresAfter","expiries"]}' ;;
  *'"lookups"'*) exit 7 ;;
  *) echo '{"search":["Verfällt nach"]}' ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "codex"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	answer, err := svc.AskQuestion(t.Context(), "pool", "When is this shown?", `{"origin":"http://localhost:4200","canHandoff":true,"selection":{"text":"Verfällt nach"}}`)
	if err != nil || !strings.Contains(answer, "Pool.vue:31") {
		t.Fatalf("answer = %q, err = %v", answer, err)
	}
	if b, err := os.ReadFile(filepath.Join(app, "Pool.vue")); err != nil || string(b) != source {
		t.Fatal("preview modified its worktree")
	}
}

func TestPreviewWorktreeRequiresOwnedDevOrigin(t *testing.T) {
	const url = "http://localhost:3000"
	session := protocol.SessionInfo{ID: "orders", Project: "orders", Worktree: "/orders", DevURLs: []string{url}}
	dir := func(origin string) string {
		return previewWorktree(protocol.SessionsData{Sessions: []protocol.SessionInfo{session}}, session, origin)
	}
	if dir(url) != "/orders" {
		t.Fatal("missing dev worktree")
	}
	for _, origin := range []string{"", "https://example.com", "http://localhost:3001"} {
		if dir(origin) != "" {
			t.Fatalf("allowed %q", origin)
		}
	}
	session.Stack = true
	session.Apps = []protocol.SessionApp{{Name: "a", DevURLs: []string{url}, Worktree: "/a"}, {Name: "b", DevURLs: []string{url}, Worktree: "/b"}}
	if dir(url) != "" {
		t.Fatal("ambiguous app should have no repo access")
	}
}
