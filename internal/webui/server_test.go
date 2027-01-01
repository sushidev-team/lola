package webui

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/sushidev-team/lola/desktop"
	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/webaccess"
)

const testPass = "local owner test password"

type browser struct {
	t      *testing.T
	client *http.Client
	base   string
}

func newBrowser(t *testing.T, id webaccess.Identity) browser {
	t.Helper()
	cert, err := x509.ParseCertificate(id.Cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}, Timeout: 10 * time.Second}
	t.Cleanup(client.CloseIdleConnections)
	return browser{t, client, "https://" + id.Host()}
}

func (b browser) request(path, origin, password string, want int) *http.Response {
	b.t.Helper()
	method := "GET"
	if path == "/api/login" || path == "/api/logout" {
		method = "POST"
	}
	body, _ := json.Marshal(map[string]string{"username": "owner", "password": password})
	r, err := http.NewRequest(method, b.base+path, bytes.NewReader(body))
	if err != nil {
		b.t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", origin)
	resp, err := b.client.Do(r)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != want {
		b.t.Fatalf("%s: expected %d, got %d", path, want, resp.StatusCode)
	}
	return resp
}

func (b browser) connect(origin string, want int) *websocket.Conn {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(b.t.Context(), 5*time.Second)
	defer cancel()
	c, resp, err := websocket.Dial(ctx, "wss"+strings.TrimPrefix(b.base, "https")+"/api/socket", &websocket.DialOptions{
		HTTPClient: b.client, HTTPHeader: http.Header{"Origin": {origin}},
	})
	if resp == nil || resp.StatusCode != want || (err == nil) != (want == http.StatusSwitchingProtocols) {
		b.t.Fatalf("upgrade expected %d, got %v, %v", want, resp, err)
	}
	if c != nil {
		b.t.Cleanup(func() { c.CloseNow() })
	}
	return c
}

func callBrowser(t *testing.T, c *websocket.Conn, req request) message {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := wsjson.Write(ctx, c, req); err != nil {
		t.Fatal(err)
	}
	for {
		var m message
		if err := wsjson.Read(ctx, c, &m); err != nil {
			t.Fatal(err)
		}
		if m.ID == req.ID {
			return m
		}
	}
}

func expectClosed(t *testing.T, c *websocket.Conn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	for {
		if _, _, err := c.Read(ctx); err != nil {
			if ctx.Err() != nil {
				t.Fatal("connection still open")
			}
			return
		}
	}
}

func loginConfig(t *testing.T, port int) (string, config.WebConfig, webaccess.Identity) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("LOLA_HOME", home)
	cfg := config.WebConfig{Enabled: true, Port: port}
	if err := webaccess.Setup(home, cfg, "owner", []byte(testPass)); err != nil {
		t.Fatal(err)
	}
	id, err := webaccess.Load(home, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return home, cfg, id
}

func TestBrowserLoginAndRevocation(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, _, id := loginConfig(t, ln.Addr().(*net.TCPAddr).Port)
	assets := fstest.MapFS{"web.html": {Data: []byte("login")}}
	s := newServer(t.Context(), id, assets, log.New(io.Discard, "", 0))
	defer s.cancel()
	defer s.http.Close()
	go s.http.ServeTLS(ln, "", "")
	b := newBrowser(t, id)
	shell := b.request("/", "", "", 200)
	if shell.TLS.Version != tls.VersionTLS13 || shell.Header.Get("Cache-Control") != "no-store" || shell.Header.Get("Content-Security-Policy") == "" {
		t.Fatal("missing TLS or security headers")
	}
	b.request("/web-login.json", "", "", 404)
	b.request("/api/session", "", "", 401)
	b.connect(b.base, 401)
	for _, origin := range []string{"", "null", "https://other.invalid", b.base + "1"} {
		b.request("/api/login", origin, testPass, 403)
	}
	b.request("/api/login", b.base, "incorrect", 401)
	res := b.request("/api/login", b.base, testPass, 204)
	cs := res.Cookies()
	if len(cs) != 1 || cs[0].Name != cookieName || cs[0].Value == "" || cs[0].Path != "/" || !cs[0].Secure || !cs[0].HttpOnly || cs[0].SameSite != http.SameSiteStrictMode || cs[0].MaxAge != int(lifetime.Seconds()) {
		t.Fatal("missing cookie protections")
	}
	b.request("/api/session", "", "", 204)
	b.connect("https://other.invalid", 403)
	first, second := b.connect(b.base, 101), b.connect(b.base, 101)
	// Actual generated ConfigExists ID. No config file exists in this isolated home.
	if m := callBrowser(t, first, request{ID: 1, Method: 1793737990}); m.Error != "" || m.Data != false {
		t.Fatalf("unexpected result %+v", m)
	}
	if m := callBrowser(t, second, request{ID: 2, Method: 1793737990, Args: []json.RawMessage{[]byte("1")}}); m.Error == "" {
		t.Fatal("unexpected argument accepted")
	}
	if m := callBrowser(t, second, request{ID: 3, Method: 0}); m.Error == "" {
		t.Fatal("unknown method accepted")
	}
	b.request("/api/logout", "null", "", 403)
	b.request("/api/logout", b.base, "", 204)
	expectClosed(t, first)
	expectClosed(t, second)
	// Replay the old cookie even if the browser did not honour its deletion.
	b.client.Jar.SetCookies(res.Request.URL, cs)
	b.request("/api/session", "", "", 401)
	b.connect(b.base, 401)
}

func TestListenerReload(t *testing.T) {
	if _, err := fs.Stat(desktop.Assets, "frontend/dist/web.html"); err != nil {
		t.Skip("make web to include production assets")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	home, cfg, id := loginConfig(t, port)
	ln.Close()
	var l Listener
	defer l.Close()
	syncWeb := func() error {
		return l.Sync(t.Context(), home, log.New(io.Discard, "", 0), func() config.WebConfig { return cfg })
	}
	if err := syncWeb(); err != nil {
		t.Fatal(err)
	}
	b := newBrowser(t, id)
	b.request("/", "", "", 200)
	b.request("/api/login", b.base, testPass, 204)
	c := b.connect(b.base, 101)
	if err := syncWeb(); err != nil {
		t.Fatal(err)
	}
	b.request("/api/session", "", "", 204)
	const replacement = "new test phrase for owner"
	if err := webaccess.Setup(home, cfg, "owner", []byte(replacement)); err != nil {
		t.Fatal(err)
	}
	if err := syncWeb(); err != nil {
		t.Fatal(err)
	}
	expectClosed(t, c)
	b.request("/api/session", "", "", 401)
	b.request("/api/login", b.base, testPass, 401)
	b.request("/api/login", b.base, replacement, 204)
	c = b.connect(b.base, 101)
	cfg.Enabled = false
	if err := syncWeb(); err != nil {
		t.Fatal(err)
	}
	expectClosed(t, c)
	if resp, err := b.client.Get(b.base); err == nil {
		resp.Body.Close()
		t.Fatal("disabled listener still serving")
	}
}

func TestLoginThrottle(t *testing.T) {
	s := &server{}
	now := time.Now()
	for i := 1; i <= 4; i++ {
		ip := netip.MustParseAddr(fmt.Sprintf("192.168.10.%d", i))
		for range 5 {
			if !s.admit(ip, now) {
				t.Fatal("early throttle")
			}
		}
		if s.admit(ip, now) {
			t.Fatal("missing per-source limit")
		}
	}
	ip := netip.MustParseAddr("10.0.0.2")
	if s.admit(ip, now) || !s.admit(ip, now.Add(time.Minute)) {
		t.Fatal("wrong overall throttle window")
	}
}

func TestBrowserMatchesDesktopBindings(t *testing.T) {
	s := &server{git: &desktop.ProjectGitService{}, linear: desktop.NewLinearService()}
	table := s.bindings(&desktop.DaemonService{}, desktop.NewTermService(nil))
	ids := map[string]uint32{}
	fns := regexp.MustCompile("export function ([a-zA-Z0-9_]+)\\([^\\n]*\\{\\s*return \\$Call\\.ByID\\(([0-9]+)")
	files, err := filepath.Glob("../../desktop/frontend/bindings/github.com/sushidev-team/lola/desktop/*service.ts")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range fns.FindAllStringSubmatch(string(raw), -1) {
			n, err := strconv.ParseUint(match[2], 10, 32)
			if err != nil {
				t.Fatal(err)
			}
			ids[strings.TrimSuffix(filepath.Base(file), ".ts")+"."+match[1]] = uint32(n)
		}
	}
	for id, b := range table {
		name, method, _ := strings.Cut(b.name, ".")
		if ids[strings.ToLower(name)+"."+method] != id {
			t.Errorf("wrong or missing desktop ID for %s", b.name)
		}
	}
	for _, name := range []string{"configservice.ConfigureWebAccess", "configservice.DisableWebAccess", "configservice.WebAccess", "daemonservice.StopDaemon", "configservice.PickFile", "previewservice.UseTestLogin"} {
		if id, ok := ids[name]; !ok || table[id].fn.IsValid() {
			t.Errorf("%s missing from desktop or exposed in browser", name)
		}
	}
}
