package desktop

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sushidev-team/lola/internal/preview"
	"github.com/sushidev-team/lola/internal/protocol"
)

func TestPreviewOpenOnlyForTheSessionsOwnDevURLs(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer up.Close()
	startFakeDaemon(t, func(req protocol.Request) protocol.Response {
		data, _ := json.Marshal(protocol.SessionsData{Sessions: []protocol.SessionInfo{
			{ID: "s1", Apps: []protocol.SessionApp{{Name: "web", DevURLs: []string{up.URL}}}},
			{ID: "s2", DevURLs: []string{"http://localhost:3000"}},
		}})
		return protocol.Response{OK: true, Data: data}
	})
	s := &PreviewService{sessions: (&DaemonService{}).Sessions, srv: preview.New()}
	defer s.ServiceShutdown()
	if addr, err := s.Open("s1", up.URL); err != nil || !strings.Contains(addr, ".localhost:") {
		t.Fatalf("own dev url: %q, %v", addr, err)
	}
	if _, err := s.OpenNative("s2", up.URL); err == nil {
		t.Fatal("opened another session’s native preview")
	}
	if route, err := s.OpenNative("s1", up.URL+"/cp?site=de"); err != nil || route.URL != up.URL+"/cp?site=de" {
		t.Fatalf("native preview lost original URL: %q, %v", route.URL, err)
	}
	if _, err := s.Open("s2", up.URL); err == nil {
		t.Error("another session's address opened")
	}
	if addr, err := s.Open("s1", up.URL+"/settings?tab=a"); err != nil || !strings.HasSuffix(addr, "/settings?tab=a") {
		t.Errorf("a path on the session's own dev server: %q, %v", addr, err)
	}
	if _, err := s.Open("s1", "http://127.0.0.1:1/"); err == nil {
		t.Error("an address the daemon never derived opened")
	}
	if _, err := s.Open("s1", "http://example.com"); err == nil {
		t.Error("a non-loopback address opened")
	}
}

func TestSameOriginIgnoresHostCaseAndDefaultPorts(t *testing.T) {
	for _, c := range []struct {
		owned, asked string
		want         bool
	}{
		{"http://localhost:3000", "http://LOCALHOST:3000/settings", true},
		{"http://localhost", "http://localhost:80/x", true},
		{"https://localhost:443", "https://localhost/x", true},
		{"http://localhost:3000", "http://localhost:3001/", false},
		{"http://localhost", "https://localhost/", false},
		{"http://localhost:3000", "http://127.0.0.1:3000/", false},
	} {
		if got := sameOrigin(c.owned, c.asked); got != c.want {
			t.Errorf("sameOrigin(%q, %q) = %v", c.owned, c.asked, got)
		}
	}
}

func TestPreviewPollRetiresOnlyLostSessionOrigins(t *testing.T) {
	const first, second = "http://localhost:3000", "http://localhost:3001"
	data := protocol.SessionsData{Sessions: []protocol.SessionInfo{
		{ID: "stack", Apps: []protocol.SessionApp{{DevURLs: []string{first, second}}}},
		{ID: "other", DevURLs: []string{first}},
	}}
	var snapshotErr error
	s := &PreviewService{srv: preview.New(), sessions: func() (protocol.SessionsData, error) { return data, snapshotErr }}
	defer s.ServiceShutdown()
	open := func(id, target string) string {
		t.Helper()
		addr, err := s.Open(id, target)
		if err != nil {
			t.Fatal(err)
		}
		return addr
	}
	a, b, other := open("stack", first), open("stack", second), open("other", first)
	snapshotErr = errors.New("daemon unavailable")
	if _, err := s.refreshSessions(); err == nil {
		t.Fatal("expected snapshot error")
	}
	snapshotErr = nil
	if open("stack", first) != a {
		t.Fatal("failed read retired a live origin")
	}

	data.Sessions = data.Sessions[:1]
	data.Sessions[0].Apps[0].DevURLs = []string{second + "/app"}
	if _, err := s.refreshSessions(); err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{a, other} {
		u, err := url.Parse(addr)
		if err != nil {
			t.Fatal(err)
		}
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", u.Port()), time.Second)
		if err == nil {
			conn.Close()
			t.Fatalf("retired preview still listening: %s", addr)
		}
	}
	if open("stack", second) != b {
		t.Fatal("retained stack page lost its cookie host")
	}
	data.Sessions[0].Apps[0].DevURLs = append(data.Sessions[0].Apps[0].DevURLs, first)
	if open("stack", first) == a {
		t.Fatal("new dev server inherited retired preview")
	}
}

func TestLoginStoreNeedsOneProjectOwningTheLocalOrigin(t *testing.T) {
	t.Setenv("LOLA_HOME", t.TempDir())
	const target = "http://localhost:3000"
	sess := protocol.SessionInfo{ID: "session", Project: "web", DevURLs: []string{target}}
	s := &PreviewService{srv: preview.New(), sessions: func() (protocol.SessionsData, error) {
		return protocol.SessionsData{Sessions: []protocol.SessionInfo{sess}}, nil
	}}
	defer s.ServiceShutdown()
	standalone, err := s.loginStore("session", target+"/login", "web", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, url := range []string{"https://example.com", target + "0"} {
		if _, err := s.loginStore("session", url, "web", ""); err == nil {
			t.Fatal("accepted", url)
		}
	}
	if _, err := s.loginStore("other", target, "web", ""); err == nil {
		t.Fatal("wrong session")
	}
	sess.Stack = true
	sess.Project = "stack"
	if _, err := s.loginStore("session", target, "web", ""); err == nil {
		t.Fatal("unattributed stack address")
	}
	sess.Apps = []protocol.SessionApp{{Name: "api", DevURLs: []string{target + "1"}}, {Name: "web", DevURLs: []string{target}}}
	if member, err := s.loginStore("session", target, "web", ""); err != nil || member != standalone {
		t.Fatal("stack member lost its project logins", err)
	}
	if _, err := s.UseTestLogin("session", target, "web", "Admin", "http://retired.localhost:1234"); err == nil || !strings.Contains(err.Error(), "reload") {
		t.Fatal("stale frame accepted", err)
	}
	route, err := s.OpenNative("session", target)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.loginStore("session", target, "web", "native:"+route.Token); err != nil {
		t.Fatal("native page lost its project's test logins", err)
	}
	if _, err := s.loginStore("session", target, "web", "native:retired"); err == nil {
		t.Fatal("released credentials to a retired native page")
	}
	sess.Apps[0].DevURLs = []string{target}
	if _, err := s.loginStore("session", target, "web", ""); err == nil {
		t.Fatal("ambiguous stack address")
	}
}
