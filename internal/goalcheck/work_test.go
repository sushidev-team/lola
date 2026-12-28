package goalcheck

import (
	"context"
	"strings"
	"testing"
)

func TestWorkCheck(t *testing.T) {
	called := false
	r := Runner{Run: func(ctx context.Context, bin string, args []string) (string, error) {
		called = true
		for _, s := range []string{"--network none", "--pull never", "--read-only", "--cap-drop ALL", "target=/workspace", "--security-opt no-new-privileges"} {
			if !strings.Contains(strings.Join(args, " "), s) {
				t.Fatal(args)
			}
		}
		return "passed", nil
	}}
	spec := Spec{ID: "integration", Command: "test -d api", TimeoutSeconds: 30, Image: "local:latest"}
	if _, err := r.WorkCheck(t.Context(), t.TempDir(), "check", spec); err == nil || called {
		t.Fatal("unpinned image")
	}
	spec.Image = "local@sha256:" + strings.Repeat("a", 64)
	if msg, err := r.WorkCheck(t.Context(), t.TempDir(), "check", spec); err != nil || msg != "passed" {
		t.Fatal(err, msg)
	}
}
