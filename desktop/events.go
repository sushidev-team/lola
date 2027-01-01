package desktop

import (
	"context"
	"time"

	"github.com/sushidev-team/lola/internal/protocol"
)

// Event names the frontend subscribes to. Kept in one place so the binding
// generator and the Svelte store agree on the strings.
const (
	EvtAlive    = "daemon:alive"    // bool
	EvtSessions = "daemon:sessions" // protocol.SessionsData
	EvtProjects = "daemon:projects" // protocol.ProjectsData
	EvtStatus   = "daemon:status"   // protocol.StatusData
	// EvtFilesDropped names the drop target's element id and the paths dropped on it.
	EvtFilesDropped = "files:dropped" // FilesDroppedDTO
	// EvtPushErr carries a push-loop command failure so the frontend can explain
	// a blanked read (an out-of-date daemon answering `unknown cmd`) instead of
	// swallowing it. A non-empty Msg means failure; "" means the command recovered.
	EvtPushErr = "daemon:pusherr" // PushErrDTO
)

// PushErrDTO is the payload of EvtPushErr: which push-loop command failed and
// the daemon's error text. Emitted only on a change (see pushLoop) so a
// persistent failure is announced once, not every 2s.
type PushErrDTO struct {
	Cmd string `json:"cmd"`
	Msg string `json:"msg"`
}

// FilesDroppedDTO is a drop on a data-file-drop-target element: its id, and the files' paths.
type FilesDroppedDTO struct {
	Target string   `json:"target"`
	Files  []string `json:"files"`
}

// PushLoop feeds both UIs the same snapshots. The native app also retires preview
// leases when it refreshes sessions. A browser connection owns no preview leases.
func PushLoop(ctx context.Context, emit func(string, any), d *DaemonService, sessions func() (protocol.SessionsData, error)) {
	const fast = 2 * time.Second // sessions cadence; projects/status every other tick
	tick := time.NewTicker(fast)
	defer tick.Stop()

	// Last push error surfaced per command, so a persistent failure (an
	// out-of-date daemon) is announced once rather than every 2s — the banner is
	// dismissible and re-emitting would resurrect it. emitPushErr diffs against
	// this and fires EvtPushErr only on a change (including recovery → "").
	lastErr := map[string]string{}
	emitPushErr := func(cmd string, err error) {
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		if lastErr[cmd] == msg {
			return
		}
		lastErr[cmd] = msg
		emit(EvtPushErr, PushErrDTO{Cmd: cmd, Msg: msg})
	}

	var lastAlive bool
	var first = true
	var i int
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		alive := daemonAlive()
		if alive != lastAlive || first {
			emit(EvtAlive, alive)
			lastAlive = alive
			first = false
		}
		if !alive {
			// A down daemon isn't "out of date" — the frontend's offline state
			// covers it. Reset the dedup so a still-out-of-date daemon re-announces
			// its errors when it comes back up.
			clear(lastErr)
			i++
			continue
		}
		if sd, err := sessions(); err != nil {
			emitPushErr("sessions", err)
		} else {
			emit(EvtSessions, sd)
			emitPushErr("sessions", nil)
		}
		if i%2 == 0 {
			if pd, err := d.Projects(); err != nil {
				emitPushErr("projects", err)
			} else {
				emit(EvtProjects, pd)
				emitPushErr("projects", nil)
			}
			if st, err := d.Status(); err != nil {
				emitPushErr("status", err)
			} else {
				emit(EvtStatus, st)
				emitPushErr("status", nil)
			}
		}
		i++
	}
}
