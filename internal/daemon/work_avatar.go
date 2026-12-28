package daemon

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/sushidev-team/lola/internal/work"
)

//go:embed avatar_design.md
var avatarPrompt string

func (d *Daemon) startAvatar(ctx context.Context, m *work.Manager) {
	turn, cancel := context.WithTimeout(ctx, 60*time.Second)
	d.workTurns.Store(m.ID, cancel)
	if err := d.workStore.Update(func(x *work.Image) error {
		cur := x.Manager(m.ID)
		if cur == nil || cur.Rev != m.Rev || cur.Paused || cur.Busy || cur.AvatarStatus != "queued" {
			return work.Unchanged
		}
		cur.AvatarStatus = "running"
		return nil
	}); err != nil {
		cancel()
		d.workTurns.Delete(m.ID)
		return
	}
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		defer d.wakeWork()
		defer d.workTurns.Delete(m.ID)
		defer cancel()
		scene, _ := d.drawAvatar(turn, m)
		if err := d.workStore.Update(func(x *work.Image) error {
			cur := x.Manager(m.ID)
			// Edits invalidate the running state. Never overwrite a newer queued design.
			if cur == nil || cur.AvatarStatus != "running" || cur.Paused {
				return work.Unchanged
			}
			cur.Scene = scene
			cur.AvatarStatus = ""
			if scene == nil {
				cur.AvatarStatus = "failed"
			}
			return nil
		}); err != nil && err != work.Unchanged {
			d.logf("", "Saving manager avatar: %v", err)
		}
	}()
}

// A save racing the editor joins its preview. Retain only artwork and a
// fingerprint of the inputs, never the draft text.
type avatarCache struct {
	mu      sync.Mutex
	entries map[[32]byte]*avatarJob
}
type avatarJob struct {
	done    chan struct{}
	scene   *work.AvatarScene
	err     error
	expires time.Time
}

func (d *Daemon) drawAvatar(ctx context.Context, m *work.Manager) (*work.AvatarScene, error) {
	input, _ := json.Marshal(map[string]string{"name": m.Name, "instructions": m.Instructions, "avatarBrief": m.AvatarBrief, "variant": m.AvatarVariant})
	key := sha256.Sum256(append(input, m.Agent...))
	c := &d.avatarCache
	c.mu.Lock()
	if c.entries == nil {
		c.entries = make(map[[32]byte]*avatarJob)
	}
	active := 0
	for k, v := range c.entries {
		if v.expires.IsZero() {
			active++
		} else if time.Now().After(v.expires) {
			delete(c.entries, k)
		}
	}
	if job := c.entries[key]; job != nil {
		c.mu.Unlock()
		select {
		case <-job.done:
			return job.scene, job.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if active >= 2 {
		c.mu.Unlock()
		return nil, errors.New("Avatar generator busy. Try again shortly.")
	}
	if len(c.entries) >= 32 {
		for k, v := range c.entries {
			if !v.expires.IsZero() {
				delete(c.entries, k)
				break
			}
		}
	}
	job := &avatarJob{done: make(chan struct{})}
	c.entries[key] = job
	c.mu.Unlock()
	if why := d.dispatchHold(ctx, "", time.Now()); why != "" {
		job.err = errors.New(why)
	} else {
		out, err := d.managerComplete(ctx, m.Agent, "draft", avatarPrompt, string(input))
		if err != nil {
			job.err = errors.New("Avatar generation failed. Check the manager provider.")
		} else if job.scene = work.ParseAvatar(out); job.scene == nil {
			job.err = errors.New("Invalid avatar drawing. Try regenerating.")
		}
	}
	c.mu.Lock()
	job.expires = time.Now().Add(30 * time.Minute)
	if job.err != nil {
		delete(c.entries, key)
	}
	close(job.done)
	c.mu.Unlock()
	return job.scene, job.err
}
