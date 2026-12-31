package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/tui"
	"github.com/sushidev-team/lola/internal/work"
)

var workRequest = tui.Request

func workCmd() *cobra.Command {
	root := &cobra.Command{
		Use: "work", Short: "Manage local tickets and project managers",
		Long: "Work uses Lola's local daemon and configured project IDs. Chat and plan queue manager turns. Review drafts and their revisions before starting workers.",
		Example: `  lola work manager create Release --project web,api
  lola work plan manager-1 "Add a health endpoint and show it on the dashboard"
  lola work list
  lola work show LOL-1
  lola work start LOL-1 --rev 3`,
	}
	root.PersistentFlags().Bool("json", false, "print structured JSON")
	root.PersistentFlags().String("request", "", "stable request ID when retrying the same change (default generated)")
	root.AddCommand(&cobra.Command{Use: "list", Short: "List managers and local tickets with current revisions", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error { return showWork(c, "") }})
	root.AddCommand(&cobra.Command{Use: "show <id>", Short: "Inspect a manager or ticket with its conversation and subtasks", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error { return showWork(c, args[0]) }})

	manager := &cobra.Command{Use: "manager", Short: "Configure a project manager"}
	var m work.Manager
	var grants work.Capabilities
	var propose bool
	create := &cobra.Command{Use: "create <name>", Short: "Create a manager for selected projects or all projects", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			m.Name = args[0]
			m.Capabilities = &grants
			hasRoutine := strings.TrimSpace(m.Routine) != ""
			m.Web, m.Dependabot = hasRoutine && grants.Web, hasRoutine && grants.Dependabot
			if propose {
				m.Output = "review"
			}
			return changeWork(c, work.Change{Op: "saveManager", Manager: m})
		}}
	create.Flags().StringSliceVar(&m.Projects, "project", nil, "project IDs (repeat or comma-separate)")
	create.Flags().BoolVar(&m.All, "all", false, "include all current and future projects")
	create.Flags().StringSliceVar(&m.Exclude, "exclude", nil, "project IDs to exclude")
	create.Flags().StringVar(&m.Agent, "agent", "", "manager provider (claude or codex)")
	create.Flags().StringVar(&m.Instructions, "instructions", "", "standing instructions")
	create.Flags().StringVar(&m.Memory, "memory", "", "shared notes")
	create.Flags().BoolVar(&m.Watch, "watch", false, "show session alerts in manager chat without calling the agent")
	create.Flags().BoolVar(&grants.Dependabot, "dependabot", false, "read dependency alerts from GitHub Dependabot and include them when --routine is set")
	create.Flags().BoolVar(&propose, "propose", false, "offer report follow-ups for human review")
	create.Flags().BoolVar(&grants.Web, "web", false, "allow web search and use --routine for searches when set")
	create.Flags().BoolVar(&m.AutoPlan, "auto-plan", false, "propose draft steps on new routed Linear issues (requires --daily-runs)")
	create.Flags().BoolVar(&m.OnCI, "on-ci", false, "report CI failures on tracked PRs (requires --daily-runs)")
	create.Flags().BoolVar(&m.OnAttention, "on-attention", false, "run the routine on attention changes (requires --daily-runs)")
	create.Flags().IntVar(&m.DailyRuns, "daily-runs", 0, "maximum automated routine runs per UTC day (0 disables this limit)")
	create.Flags().Float64Var(&m.WorkerUSD, "worker-usd", 0, "hold new workers at a daily USD estimate (excludes Codex and manager calls, 0 turns it off)")
	create.Flags().IntVar(&m.WorkerCap, "worker-cap", 0, "concurrent Work launches and active workers (0 uses existing limits)")
	create.Flags().StringVar(&m.Routine, "routine", "", "recurring manager prompt")
	create.Flags().StringSliceVar(&m.ReportTimes, "report-at", nil, "local report times, e.g. 06:00,16:00 (instead of --interval)")
	create.Flags().BoolVar(&m.WeekdaysOnly, "weekdays-only", false, "limit --report-at to Monday through Friday")
	create.Flags().IntVar(&m.Interval, "interval", 0, "routine interval in minutes (15–10080, 0 disables)")
	create.MarkFlagsMutuallyExclusive("on-ci", "on-attention")
	create.MarkFlagsMutuallyExclusive("report-at", "interval")
	create.MarkFlagsMutuallyExclusive("project", "all")
	create.MarkFlagsOneRequired("project", "all")
	manager.AddCommand(create)
	root.AddCommand(manager)
	for _, op := range []string{"chat", "plan", "split", "propose"} {
		var ticket, repository, compare string
		var files, compareFiles []string
		short := "Queue a message and read the reply later with show"
		if op == "split" {
			short = "Split an existing draft into subtasks with --ticket"
		} else if op == "propose" {
			short = "Offer tasks for review in Needs you before creating any tickets"
		} else if op == "plan" {
			short = "Ask for draft tickets and dependencies without starting workers"
		}
		turn := &cobra.Command{Use: op + " <manager-id> <message>", Short: short, Args: cobra.ExactArgs(2),
			RunE: func(c *cobra.Command, args []string) error {
				return changeWork(c, work.Change{Op: op, ManagerID: args[0], Text: args[1], TicketID: ticket, ContextProject: repository, Files: strings.Join(files, "\n"), CompareProject: compare, CompareFiles: strings.Join(compareFiles, "\n")})
			}}
		turn.Flags().StringVar(&repository, "context-project", "", "attach approved lessons and selected committed files from this repository")
		turn.Flags().StringArrayVar(&files, "file", nil, "committed path to attach (repeat up to four times)")
		turn.Flags().StringVar(&compare, "compare-project", "", "second repository for comparison")
		turn.Flags().StringArrayVar(&compareFiles, "compare-file", nil, "committed path in the second repository")
		turn.Flags().StringVar(&ticket, "ticket", "", "focus on a ticket in this manager's scope")
		if op == "split" {
			_ = turn.MarkFlagRequired("ticket")
		}
		root.AddCommand(turn)
	}

	ticket := &cobra.Command{Use: "ticket", Short: "Create and edit local drafts",
		Example: `  lola work ticket create "Update docs" --manager manager-1 --project web --brief "Document setup" --criteria "Examples run"
  lola work ticket edit LOL-1 --rev 1 --label docs`}
	ticket.AddCommand(workTicketCmd(false), workTicketCmd(true))
	root.AddCommand(ticket)
	var rev int
	start := &cobra.Command{Use: "start <ticket-id>", Short: "Approve a reviewed draft root and queue its workers", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			if rev < 1 {
				return errors.New("provide a positive reviewed revision with --rev")
			}
			return changeWork(c, work.Change{Op: "start", TicketID: args[0], Rev: rev})
		}}
	start.Flags().IntVar(&rev, "rev", 0, "reviewed root revision from show")
	_ = start.MarkFlagRequired("rev")
	root.AddCommand(start)
	var exportRev int
	preview := &cobra.Command{Use: "export-plan <ticket-id> <linear-issue>", Short: "Print a local draft as reviewable JSON for lola plan --file", Args: cobra.ExactArgs(2), RunE: func(c *cobra.Command, args []string) error {
		x, err := readWork()
		if err != nil {
			return err
		}
		d, err := x.LinearPlan(args[0], exportRev, args[1])
		if err != nil {
			return err
		}
		enc := json.NewEncoder(c.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(d)
	}}
	preview.Flags().IntVar(&exportRev, "rev", 0, "reviewed root revision")
	_ = preview.MarkFlagRequired("rev")
	root.AddCommand(preview)
	var check work.Change
	integration := &cobra.Command{Use: "check <ticket-id>", Short: "Test accepted sibling commits in an isolated Docker container", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		check.Op, check.TicketID = "integration", args[0]
		return changeWork(cmd, check)
	}}
	integration.Flags().IntVar(&check.Rev, "rev", 0, "reviewed plan revision")
	integration.Flags().StringVar(&check.Image, "image", "", "local image pinned by sha256 digest")
	integration.Flags().StringVar(&check.Text, "command", "", "command inside the offline container")
	for _, flag := range []string{"rev", "image", "command"} {
		_ = integration.MarkFlagRequired(flag)
	}
	root.AddCommand(integration)
	var sync work.Change
	reconcile := &cobra.Command{Use: "sync <ticket-id>", Short: "Preview linked Linear text and optionally apply a reviewed pull or push", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		sync.Op, sync.TicketID, sync.Request = "sync", args[0], rand.Text()
		if sync.Direction != "" && sync.Direction != "push" && sync.Direction != "pull" {
			return errors.New("choose pull or push")
		}
		b, err := json.Marshal(sync)
		if err != nil {
			return err
		}
		raw, err := workRequest(protocol.Request{Cmd: "workChange", Args: b})
		if err != nil {
			return err
		}
		if sync.Direction != "" {
			fmt.Fprintln(cmd.OutOrStdout(), "Applied Linear "+sync.Direction)
			return nil
		}
		var out bytes.Buffer
		if err := json.Indent(&out, raw, "", "  "); err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), out.String())
		return nil
	}}
	reconcile.Flags().IntVar(&sync.Rev, "rev", 0, "draft revision")
	reconcile.Flags().StringVar(&sync.Issue, "issue", "", "exported child issue under the linked parent")
	reconcile.Flags().StringVar(&sync.Direction, "apply", "", "pull replaces local text, push replaces Linear text")
	reconcile.Flags().StringVar(&sync.Review, "review", "", "Review value from a fresh preview")
	_ = reconcile.MarkFlagRequired("rev")
	root.AddCommand(reconcile)
	root.AddCommand(&cobra.Command{Use: "change <json|->", Short: "Submit one Work change as JSON, or read it from stdin with -",
		Example: `  lola work change '{"op":"pause","managerId":"manager-1","rev":1}'
  lola work change - < action.json`, Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
			var in io.Reader = strings.NewReader(args[0])
			if args[0] == "-" {
				in = c.InOrStdin()
			}
			const maxBytes = 128 << 10
			raw, err := io.ReadAll(io.LimitReader(in, maxBytes+1))
			if err != nil {
				return err
			}
			if len(raw) > maxBytes || !json.Valid(raw) {
				return errors.New("provide one JSON object up to 128 KiB")
			}
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			var a work.Change
			if err := dec.Decode(&a); err != nil {
				return err
			}
			if a.Op == "" {
				return errors.New("change requires an op")
			}
			return changeWork(c, a)
		}})
	return root
}

func workTicketCmd(edit bool) *cobra.Command {
	var draft work.Ticket
	cmd := &cobra.Command{Use: "create <title>", Short: "Create a local draft or subtask", Args: cobra.ExactArgs(1)}
	f := cmd.Flags()
	f.StringVar(&draft.Manager, "manager", "", "owning manager ID")
	f.StringSliceVar(&draft.Projects, "project", nil, "project IDs (one per worker)")
	f.StringVar(&draft.Brief, "brief", "", "self-contained instructions")
	f.StringVar(&draft.Criteria, "criteria", "", "how to verify completion")
	f.StringSliceVar(&draft.After, "after", nil, "prerequisite ticket IDs")
	f.StringSliceVar(&draft.Labels, "label", nil, "labels (repeat or comma-separate)")
	f.IntVar(&draft.Priority, "priority", 0, "priority from 0 to 2")
	f.IntVar(&draft.Limit, "limit", 4, "maximum approved launches (1–16)")
	f.StringVar(&draft.Agent, "agent", "", "worker provider (claude, codex or opencode)")
	f.StringVar(&draft.Link, "link", "", "related issue link")
	if !edit {
		f.StringVar(&draft.Parent, "parent", "", "draft parent ticket ID")
		_ = cmd.MarkFlagRequired("manager")
		cmd.RunE = func(c *cobra.Command, args []string) error {
			draft.Title = args[0]
			return changeWork(c, work.Change{Op: "ticket", Ticket: draft})
		}
		return cmd
	}
	cmd.Use, cmd.Short = "edit <ticket-id>", "Change only the specified fields of a draft"
	f.StringVar(&draft.Title, "title", "", "ticket title")
	f.IntVar(&draft.Rev, "rev", 0, "reviewed draft revision from show")
	_ = cmd.MarkFlagRequired("rev")
	cmd.RunE = func(c *cobra.Command, args []string) error {
		if draft.Rev < 1 || f.NFlag() <= 1 {
			return errors.New("provide --rev and at least one field to update")
		}
		x, err := readWork()
		if err != nil {
			return err
		}
		current := x.Ticket(args[0])
		if current == nil || current.Rev != draft.Rev {
			return errors.New("draft missing or changed, review it with show")
		}
		t := *current
		if f.Changed("title") {
			t.Title = draft.Title
		}
		if f.Changed("manager") {
			t.Manager = draft.Manager
		}
		if f.Changed("project") {
			t.Projects = draft.Projects
		}
		if f.Changed("brief") {
			t.Brief = draft.Brief
		}
		if f.Changed("criteria") {
			t.Criteria = draft.Criteria
		}
		if f.Changed("after") {
			t.After = draft.After
		}
		if f.Changed("label") {
			t.Labels = draft.Labels
		}
		if f.Changed("priority") {
			t.Priority = draft.Priority
		}
		if f.Changed("limit") {
			t.Limit = draft.Limit
		}
		if f.Changed("agent") {
			t.Agent = draft.Agent
		}
		if f.Changed("link") {
			t.Link = draft.Link
		}
		return changeWork(c, work.Change{Op: "ticket", Ticket: t})
	}
	return cmd
}

func readWork() (*work.Image, error) {
	raw, err := workRequest(protocol.Request{Cmd: "work"})
	if err != nil {
		return nil, err
	}
	var x work.Image
	if err := json.Unmarshal(raw, &x.Snapshot); err != nil {
		return nil, err
	}
	return &x, nil
}

func showWork(c *cobra.Command, id string) error {
	x, err := readWork()
	if err != nil {
		return err
	}
	if id != "" {
		m, t := x.Manager(id), x.Ticket(id)
		if m == nil && t == nil {
			return fmt.Errorf("unknown manager or ticket %q", id)
		}
		x.Proposals = slices.DeleteFunc(x.Proposals, func(p *work.Proposal) bool { return p.Manager != id })
		x.Managers = slices.DeleteFunc(x.Managers, func(v *work.Manager) bool { return v.ID != id })
		x.Tickets = slices.DeleteFunc(x.Tickets, func(v *work.Ticket) bool {
			return v.Manager != id && v.ID != id && v.Parent != id
		})
		x.Events = slices.DeleteFunc(x.Events, func(e work.Event) bool { return e.Manager != id && e.Ticket != id })
	}
	return printWork(c, x.Snapshot, id != "")
}

func changeWork(c *cobra.Command, a work.Change) error {
	key, _ := c.Flags().GetString("request")
	if a.Request != "" && key != "" && a.Request != key {
		return errors.New("conflicting request IDs")
	}
	if a.Request == "" {
		a.Request = key
	}
	if a.Request == "" {
		a.Request = rand.Text()
	}
	args, err := json.Marshal(a)
	if err != nil {
		return err
	}
	raw, err := workRequest(protocol.Request{Cmd: "workChange", Args: args})
	if err != nil {
		return fmt.Errorf("request %q: %w", a.Request, err)
	}
	var snap work.Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return fmt.Errorf("request %q: %w", a.Request, err)
	}
	return printWork(c, snap, false)
}

func printWork(c *cobra.Command, snap work.Snapshot, detail bool) error {
	out := c.OutOrStdout()
	structured, _ := c.Flags().GetBool("json")
	if structured || detail {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(snap)
	}
	for _, m := range snap.Managers {
		scope := strings.Join(m.Projects, ",")
		if m.All {
			scope = "all"
		}
		if len(m.Exclude) > 0 {
			scope += " except " + strings.Join(m.Exclude, ",")
		}
		state := "active"
		if m.Paused {
			state = "paused"
		} else if m.Busy {
			state = "busy"
		}
		fmt.Fprintf(out, "%s  rev %d  %s  %q  %s\n", m.ID, m.Rev, state, m.Name, scope)
	}
	for _, p := range snap.Proposals {
		fmt.Fprintf(out, "Proposal %d  %q  %s  %s  (review in Needs you)\n", p.ID, p.Title, p.Manager, p.Project)
	}
	for _, t := range snap.Tickets {
		parent := ""
		if t.Parent != "" {
			parent = " under " + t.Parent
		}
		fmt.Fprintf(out, "%s  rev %d  %s  %q  %s  %s%s\n", t.ID, t.Rev, t.State, t.Title, t.Manager, strings.Join(t.Projects, ","), parent)
	}
	if len(snap.Managers) == 0 {
		fmt.Fprintln(out, "No managers. Create one with lola work manager create <name> --project <id>.")
	}
	return nil
}
