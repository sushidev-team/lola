package main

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
