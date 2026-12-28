package daemon

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sushidev-team/lola/internal/gitrepo"
	"github.com/sushidev-team/lola/internal/goalcheck"
	"github.com/sushidev-team/lola/internal/work"
)

func (d *Daemon) checkWork(ctx context.Context, a work.Change, runner *goalcheck.Runner) error {
	spec := goalcheck.Spec{ID: "integration", Image: a.Image, Command: a.Text, TimeoutSeconds: 180}
	if err := spec.Validate(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	c := d.workContext(ctx, true)
	x := d.workStore.View()
	root := x.Ticket(a.TicketID)
	if root == nil || root.Rev != a.Rev || root.Parent != "" || root.Comparison || root.State != "running" {
		return errors.New("choose a current running multi-project plan")
	}
	m := x.Manager(root.Manager)
	children := x.Children(root.ID)
	if m == nil || m.Paused || len(children) < 2 || len(children) > 4 {
		return errors.New("choose an active manager and two to four accepted children")
	}
	tmp, err := os.MkdirTemp("", "lola-check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	var revisions []string
	for _, t := range children {
		if t.State != "done" || len(t.Projects) != 1 || len(t.Sessions) == 0 {
			return errors.New("accept every child worker first")
		}
		p := c.Projects[t.Projects[0]]
		s := c.Sessions[t.Sessions[len(t.Sessions)-1]]
		_, commit, ok := strings.Cut(s.Head, ":")
		if !ok || s.Project != p.ID || x.Accepted[t.ID] != s.Head || !m.Allows(p) || filepath.Base(p.ID) != p.ID || !filepath.IsLocal(p.ID) || p.ID == "." {
			return errors.New("check scope and accepted worker revisions")
		}
		dir := d.managerSource(p)
		if dir == "" {
			return errors.New("project unavailable")
		}
		if err := gitrepo.Materialize(ctx, dir, commit, filepath.Join(tmp, p.ID)); err != nil {
			return fmt.Errorf("%s: %w", p.ID, err)
		}
		revisions = append(revisions, p.ID+" "+commit)
	}
	if err := d.workStore.Update(func(v *work.Image) error {
		if v.Ticket(root.ID).Rev != a.Rev || v.Manager(m.ID) == nil || v.Manager(m.ID).Rev != m.Rev {
			return errors.New("review the updated plan")
		}
		return v.RecordCheck(a, c.Now, strings.Join(revisions, "\n"))
	}); err != nil {
		return err
	}
	output, runErr := runner.WorkCheck(ctx, tmp, strings.ToLower(rand.Text()), spec)
	status := "Passed"
	if runErr != nil {
		status = "Failed"
		if output == "" {
			output = runErr.Error()
		}
	}
	lines := []rune(output)
	receipt := fmt.Sprintf("%s · %s\n%s\n%s\n%s", status, a.Image, strings.Join(revisions, "\n"), a.Text, string(lines[max(0, len(lines)-4000):]))
	if err := d.workStore.Update(func(v *work.Image) error {
		v.Add(time.Now(), m.ID, root.ID, "integration", receipt, "")
		return nil
	}); err != nil {
		return err
	}
	if runErr != nil {
		return errors.New("integration failed, inspect the ticket receipt")
	}
	return nil
}
