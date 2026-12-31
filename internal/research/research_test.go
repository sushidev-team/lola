package research

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sushidev-team/lola/internal/agent"
)

func TestWebOnlyInvocation(t *testing.T) {
	for k, want := range map[agent.Kind][]string{
		agent.Claude: {"--restricted", "--strict-mcp-config", "--tools WebSearch,WebFetch", "--allowedTools WebSearch,WebFetch", "--disable-slash-commands", "--no-session-persistence", "--permission-mode dontAsk", "--output-format stream-json"},
		agent.Codex:  {"--sandbox read-only", "--ignore-user-config", "--ephemeral", "--no-read-memories", "--disable shell_tool", "--disable apps", "--disable multi_agent", `web_search="live"`, "--json"},
	} {
		got := strings.Join(Client{Kind: k, Model: "model"}.args(), " ")
		for _, part := range append(want, "--model model") {
			if !strings.Contains(got, part) {
				t.Fatal(got)
			}
		}
	}
	if (Client{Kind: agent.OpenCode}).args() != nil {
		t.Fatal("unrestricted provider")
	}
}

func TestRequiresSearchAndSources(t *testing.T) {
	result := `{"findings":[{"name":"Example","url":"https://example.org/pricing","details":"From $10 per month","new":true}]}`
	codex := `{"type":"item.completed","item":{"type":"web_search","query":"billing tools"}}` + "\n"
	claude := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a","name":"WebSearch"}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a","is_error":false}]}}
`
	for _, kind := range []agent.Kind{agent.Codex, agent.Claude} {
		trace := codex
		payload := func(answer string) string {
			if kind == agent.Claude {
				return fmt.Sprintf(`{"type":"result","subtype":"success","result":%q,"is_error":false}`, answer)
			}
			return fmt.Sprintf(`{"type":"item.completed","item":{"type":"agent_message","text":%q}}
{"type":"turn.completed"}`, answer)
		}
		if kind == agent.Claude {
			trace = claude
		}
		findings, err := decode(kind, []byte(trace+payload(result)))
		if err != nil || len(findings) != 1 || findings[0].New || findings[0].Name != "Example" {
			t.Fatal(kind, err, findings)
		}
		for _, raw := range []string{payload(result), trace + payload(strings.Replace(result, "https://", "file://", 1)), trace + payload(`{"findings":[]}`), trace, strings.Replace(claude, "false", "true", 1) + payload(result)} {
			if _, err := decode(kind, []byte(raw)); err == nil {
				t.Fatalf("accepted %s", raw)
			}
		}
	}
}
