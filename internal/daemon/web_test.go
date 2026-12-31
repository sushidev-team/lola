package daemon

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/sushidev-team/lola/desktop"
	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/linear"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/webaccess"
)

// Exercise the browser → shared desktop service → daemon Unix socket path.
// No external APIs, actual projects, tmux server or agent are needed.
func TestWebDaemonProjects(t *testing.T) {
	if _, err := fs.Stat(desktop.Assets, "frontend/dist/web.html"); err != nil {
		t.Skip("make web to include production assets")
	}
	home := shortSockDir(t)
	t.Setenv("LOLA_HOME", home)
	ln, err := net.Listen("unix", filepath.Join(home, "lola.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := testConfig(config.Project{Name: "browser-project", Path: home})
	cfg.Web = config.WebConfig{Enabled: true, Port: tcp.Addr().(*net.TCPAddr).Port}
	const password = "daemon test credentials"
	if err := webaccess.Setup(home, cfg.Web, "owner", []byte(password)); err != nil {
		t.Fatal(err)
	}
	id, err := webaccess.Load(home, cfg.Web)
	if err != nil {
		t.Fatal(err)
	}
	d := newDaemon(cfg, &linear.Fake{}, log.New(io.Discard, "", 0), home)
	d.runtimeHealth = func(string) error { return nil }
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	d.shutdownCtx = ctx
	go d.serve(ctx, ln)
	tcp.Close()
	if err := d.syncWeb(); err != nil {
		t.Fatal(err)
	}
	defer d.web.Close()

	leaf, err := x509.ParseCertificate(id.Cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	defer client.CloseIdleConnections()
	origin := "https://" + id.Host()
	req, err := http.NewRequestWithContext(ctx, "POST", origin+"/api/login", strings.NewReader(`{"username":"owner","password":"`+password+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", origin)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 204 {
		t.Fatal(resp.Status)
	}
	c, _, err := websocket.Dial(ctx, "wss://"+id.Host()+"/api/socket", &websocket.DialOptions{HTTPClient: client, HTTPHeader: http.Header{"Origin": {origin}}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	// Wails-generated ID for DaemonService.Projects.
	if err := wsjson.Write(ctx, c, map[string]int{"id": 1, "method": 1216659400}); err != nil {
		t.Fatal(err)
	}
	for {
		var m struct {
			ID    int
			Data  json.RawMessage
			Error string
		}
		if err := wsjson.Read(ctx, c, &m); err != nil {
			t.Fatal(err)
		}
		if m.ID == 1 {
			var result protocol.ProjectsData
			if m.Error != "" || json.Unmarshal(m.Data, &result) != nil || len(result.Projects) != 1 || result.Projects[0].Name != "browser-project" {
				t.Fatalf("unexpected browser response %+v", m)
			}
			break
		}
	}
}
