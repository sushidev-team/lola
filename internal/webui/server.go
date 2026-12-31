package webui

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/sushidev-team/lola/desktop"
	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/webaccess"
)

// Listener owns both the HTTPS server and the upgraded connections, which
// net/http no longer tracks after the WebSocket handshake.
type Listener struct {
	mu     sync.Mutex
	active *server
}

type server struct {
	id          webaccess.Identity
	ctx         context.Context
	cancel      context.CancelFunc
	http        *http.Server
	log         *log.Logger
	mu          sync.Mutex
	sessions    map[string]*session
	attempts    []attempt
	hashing     chan struct{}
	connections chan struct{}
	tabs        sync.Map // websocket connection → event callback
	git         *desktop.ProjectGitService
	linear      *desktop.LinearService
}

type session struct {
	ctx    context.Context
	cancel context.CancelFunc
}

const (
	cookieName = "__Host-lola"
	lifetime   = 12 * time.Hour
)

func (l *Listener) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closeLocked()
}

func (l *Listener) closeLocked() {
	if s := l.active; s != nil {
		s.cancel()
		_ = s.http.Close()
		l.active = nil
	}
}

// Sync reads the latest config under the listener lock, never while holding
// the daemon lock across I/O. Password changes revoke every active browser.
// A failed reconfiguration must not leave the previous address serving.
func (l *Listener) Sync(ctx context.Context, home string, logger *log.Logger, current func() config.WebConfig) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	cfg := current()
	if !cfg.Enabled || ctx.Err() != nil {
		l.closeLocked()
		return nil
	}
	id, err := webaccess.Load(home, cfg)
	if err != nil {
		l.closeLocked()
		return err
	}
	if old := l.active; old != nil && old.ctx.Err() == nil && old.id.Equal(&id) {
		return nil
	}
	l.closeLocked()
	assets, err := fs.Sub(desktop.Assets, "frontend/dist")
	if err != nil {
		return err
	}
	if _, err := fs.Stat(assets, "web.html"); err != nil {
		return errors.New("this binary has no web assets, rebuild with make build")
	}
	ln, err := net.ListenTCP("tcp", net.TCPAddrFromAddrPort(id.Addr))
	if err != nil {
		return err
	}
	s := newServer(ctx, id, assets, logger)
	l.active = s
	logger.Printf("web: listening on https://%s", id.Host())
	go func() {
		defer s.cancel()
		defer ln.Close()
		if err := s.http.ServeTLS(ln, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Printf("web: stopped: %v", err)
		}
	}()
	return nil
}

func newServer(ctx context.Context, id webaccess.Identity, assets fs.FS, logger *log.Logger) *server {
	ctx, cancel := context.WithCancel(ctx)
	s := &server{id: id, ctx: ctx, cancel: cancel, log: logger, sessions: make(map[string]*session),
		hashing: make(chan struct{}, 2), connections: make(chan struct{}, 16),
		linear: desktop.NewLinearService()}
	// Git operations are serialized per worktree across tabs. Queue changes
	// belong to the shared workspace, while PTY bytes go to one tab only.
	s.git = desktop.NewProjectGitService(func(name string, data any) {
		s.tabs.Range(func(_, value any) bool {
			value.(func(string, any))(name, data)
			return true
		})
	})
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/logout", s.logout)
	mux.HandleFunc("GET /api/session", func(w http.ResponseWriter, r *http.Request) {
		if s.authenticate(r) == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/socket", s.socket)
	// The public shell contains only compiled UI code. No host files, config,
	// session snapshots or runtime methods are served by the asset handler.
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, assets, "web.html") })
	// The Wails runtime checks for an optional native transport plug-in.
	mux.HandleFunc("HEAD /wails/custom.js", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.Handle("GET /assets/", http.FileServerFS(assets))
	mux.Handle("GET /favicon.svg", http.FileServerFS(assets))
	s.http = &http.Server{Handler: s.guard(mux), TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{id.Cert}},
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	return s
}

func (s *server) guard(next http.Handler) http.Handler {
	host := s.id.Host()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; worker-src 'self' blob:; style-src 'self' 'unsafe-inline'; font-src 'self' data:; img-src 'self' data: blob:; connect-src 'self' wss://"+host+"; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if r.TLS == nil || r.Host != host || s.ctx.Err() != nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		// Also reject opaque sandbox origins and same-site sibling ports. Browsers
		// send Origin on WebSocket upgrades and same-origin POSTs.
		if r.Method == http.MethodPost || r.URL.Path == "/api/socket" {
			if r.Header.Get("Origin") != "https://"+host || r.URL.RawQuery != "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
		}
		if r.Method == http.MethodPost && r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type attempt struct {
	at time.Time
	ip netip.Addr
}

// A bounded sliding window for the single account, plus a per-source limit.
// Ignore forwarded headers. This listener terminates TLS itself.
func (s *server) admit(ip netip.Addr, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.attempts = slices.DeleteFunc(s.attempts, func(a attempt) bool { return now.Sub(a.at) >= time.Minute })
	n := 0
	for _, a := range s.attempts {
		if ip == a.ip {
			n++
		}
	}
	if n >= 5 || len(s.attempts) >= 20 {
		return false
	}
	s.attempts = append(s.attempts, attempt{now, ip})
	return true
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		User     string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body); err != nil || len(body.Password) > 1024 || len(body.User) > 128 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	remote, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !s.admit(remote.Addr(), time.Now()) {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	select {
	case s.hashing <- struct{}{}:
		defer func() { <-s.hashing }()
	default:
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	if !s.id.Verify(body.User, body.Password) {
		s.log.Printf("web: failed sign-in from %s", remote.Addr())
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, sess := range s.sessions {
		if sess.ctx.Err() != nil {
			delete(s.sessions, key)
		}
	}
	s.revokeLocked(r)
	if len(s.sessions) >= 32 || s.ctx.Err() != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	token := rand.Text()
	ctx, cancel := context.WithTimeout(s.ctx, lifetime)
	s.sessions[token] = &session{ctx: ctx, cancel: cancel}
	http.SetCookie(w, sessionCookie(token, int(lifetime.Seconds())))
	s.log.Printf("web: signed in from %s", remote.Addr())
	w.WriteHeader(http.StatusNoContent)
}

func sessionCookie(token string, age int) *http.Cookie {
	return &http.Cookie{Name: cookieName, Value: token, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: age}
}

func (s *server) authenticate(r *http.Request) *session {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[cookie.Value]
	if sess == nil || sess.ctx.Err() != nil {
		return nil
	}
	return sess
}

func (s *server) revokeLocked(r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		if sess := s.sessions[c.Value]; sess != nil {
			sess.cancel()
			delete(s.sessions, c.Value)
		}
	}
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.revokeLocked(r)
	s.mu.Unlock()
	w.Header().Set("Clear-Site-Data", `"storage"`)
	http.SetCookie(w, sessionCookie("", -1))
	w.WriteHeader(http.StatusNoContent)
}
