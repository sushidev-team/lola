// Package desktop implements the shared services behind the macOS and browser UIs.
// Native window operations belong to the executable in app, never to the daemon.
package desktop

import (
	"github.com/sushidev-team/lola/internal/preview"
	"github.com/sushidev-team/lola/internal/protocol"
)

var version = "dev"

type Native struct {
	Dark        func() bool
	Repaint     func(string)
	Pick        func(directory string, folder bool) (string, error)
	OpenBrowser func(string) error
	Lease       func(string, string, string)
}

var native = Native{Dark: func() bool { return true }, Lease: func(string, string, string) {}}

// InitNative runs once before the Mac app constructs its services.
func InitNative(build string, hooks Native) {
	version, native = build, hooks
	ensurePATH()
}

func repaint(theme string) {
	if native.Repaint != nil {
		native.Repaint(theme)
	}
}

func NotifySession(s *DaemonService, id string) {
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	s.notificationSession = id
}

func NewPreviewService(sessions func() (protocol.SessionsData, error)) *PreviewService {
	return &PreviewService{sessions: sessions, srv: preview.New()}
}

func PreviewSessions(s *PreviewService) func() (protocol.SessionsData, error) {
	return s.refreshSessions
}

func NewProjectGitService(emit func(string, any)) *ProjectGitService {
	return &ProjectGitService{queueChanged: func(event ProjectGitQueueEvent) { emit(EvtProjectGitQueue, event) }}
}

func NewSandboxLoginService(emit func(string, any)) *SandboxLoginService {
	return &SandboxLoginService{emit: emit}
}
