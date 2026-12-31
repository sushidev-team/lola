package daemon

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/sushidev-team/lola/internal/gitrepo"
	"github.com/sushidev-team/lola/internal/knowledge"
	"github.com/sushidev-team/lola/internal/session"
	"github.com/sushidev-team/lola/internal/work"
)

func (d *Daemon) managerSource(p work.Project) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if cfg := d.cfg.ProjectByName(p.ID); cfg != nil && !p.IsStack && workProject(d.cfg, *cfg) == p {
		return cfg.Path
	}
	return ""
}

func (d *Daemon) pinManagerContext(ctx context.Context, a work.Change, c *work.Context) error {
	if a.ContextProject == "" || d.workStore.View().Requests[a.Request] != "" {
		return nil
	}
	m := d.workStore.View().Manager(a.ManagerID)
	read, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	c.ContextCommits = map[string]string{}
	for _, src := range a.Sources() {
		if src.Project == "" {
			continue
		}
		p := c.Projects[src.Project]
		if m == nil || !m.Allows(p) || p.IsStack || (a.Op != "chat" && a.Op != "plan" && a.Op != "split" && a.Op != "propose") {
			return errors.New("choose a repository in this manager’s scope")
		}
		dir := d.managerSource(p)
		if dir == "" {
			return errors.New("project configuration changed")
		}
		commit, err := (gitrepo.CodeReader{}).BranchCommit(read, dir, p.Base)
		if err != nil {
			return err
		}
		c.ContextCommits[p.ID] = commit
	}
	return nil
}

func (d *Daemon) managerEvidence(ctx context.Context, q work.Turn, src work.Source, c work.Context, m *work.Manager) (map[string]string, error) {
	p := c.Projects[src.Project]
	if m == nil || !m.Allows(p) || p.Fingerprint != src.Fingerprint || src.Commit == "" {
		return nil, errors.New("manager context changed, attach the files again")
	}
	dir := d.managerSource(p)
	if dir == "" {
		return nil, errors.New("project unavailable")
	}
	read, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	reader := gitrepo.CodeReader{}
	files := map[string]string{}
	var paths []string
	for _, file := range strings.Split(src.Files, "\n") {
		file = strings.TrimSpace(file)
		if file == "" {
			continue
		}
		get := reader.Excerpt
		if file == "." || strings.HasSuffix(file, "/") {
			get = reader.Listing
		}
		text, err := get(read, dir, src.Commit, file)
		if err != nil {
			return nil, err
		}
		files[file] = text
		paths = append(paths, file)
	}
	bundle := d.selectKnowledge(read, knowledge.Query{Project: p.ID, Paths: paths, Text: q.Text, MaxBytes: 4000})
	if len(bundle.Lessons) > 0 {
		files["/approved-lessons"] = bundle.Markdown()
	}
	return files, nil
}

// Brain output is display-only, like a notification. Never use a prompt
// history kind, public session status or a worker-facing ticket field.
func (d *Daemon) workBrainNote(s session.Session, kind, summary string) {
	if d.workStore == nil || d.workReadOnly || summary == "" {
		return
	}
	m := d.workStore.View().Manager("lola")
	if m == nil || m.Paused || !m.Watch {
		return
	}
	d.mu.Lock()
	p := d.cfg.ProjectByName(s.Project)
	allowed := p != nil && !p.IsStack() && m.Allows(workProject(d.cfg, *p))
	d.mu.Unlock()
	if !allowed {
		return
	}
	runes := []rune(summary)
	err := d.workStore.Update(func(x *work.Image) error {
		cur := x.Manager("lola")
		if cur == nil || cur.Rev != m.Rev {
			return work.Unchanged
		}
		x.Add(time.Now(), "lola", "", "brain", kind+" · "+s.Project+"\n"+string(runes[:min(4000, len(runes))]), session.BaseID(s.ID))
		return nil
	})
	if err != nil && !errors.Is(err, work.Unchanged) {
		d.logf(s.Project, "could not save workspace summary: %v", err)
	}
}
