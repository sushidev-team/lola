// Cascading create/edit form. Each Linear-backed level only becomes
// available after the prior selection (team gates everything team-scoped);
// selects open a hand-rolled picker overlay (no bubbles dependency).
package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/gitrepo"
	"github.com/sushidev-team/lola/internal/linear"
	"github.com/sushidev-team/lola/internal/protocol"
)

type formEvent int

const (
	formNone formEvent = iota
	formCancel
	formSaved
)

type fieldID int

const (
	// Repo tab: the [[project]]'s repository / worktree setup. fLabel is the
	// free-text display name and fName the slug identity derived from it; see
	// config.Project.Name for why the two are separate.
	fLabel fieldID = iota
	fName
	fPath
	fRepo
	fDefaultBranch
	fBranchPrefix
	fAgent
	fSandbox
	fSandboxImage
	fGoalMode
	fSymlinks
	fPostCreate
	fDevCommands
	fPortRange
	fPortsPerSession
	fPreRemove
	fEnv
	// Stack membership (internal/config/stack.go): which stack a repository
	// belongs to, which issues need it checked out, and — on a stack — its
	// members, read-only.
	fStack
	fAppLabels
	fMembers
	// Filter tab: which Linear issues this project picks up.
	fEnabled
	fTeam
	fProject
	fCycleMode
	fCycle
	fStates
	fAssignee
	fAssigneeUser
	fCap
	fRequirePlan // plan-approval gate ([defaults]-inheritable)
	// Labels tab: trigger labels and how a picked-up issue is marked.
	fLabels
	fMatchMode
	fDedup
	fSetLabel
	// Write-back tab (P4): optional lifecycle → Linear state/label/comment.
	fOnSpawnState
	fCommentOnSpawn
	fOnPRState
	fPRRequiresChecks
	fCommentOnPR
	fOnMergedState
	fCommentOnMerged
	fBlockedLabel
	fCommentOnBlocked
	// Review tab: this project's per-project review-provider override.
	fReview
	fAutoPRComments
	fSave
)

// formTab groups the fields above. A project is one config entry covering
// repository setup, its Linear filter and its write-back, which is more than
// fits one readable column — the tabs are that entry's sections, not separate
// forms.
type formTab int

const (
	tabRepo formTab = iota
	tabFilter
	tabLabels
	tabWriteback
	tabReview
)

var formTabs = []struct {
	tab   formTab
	title string
}{
	{tabRepo, "Repo"},
	{tabFilter, "Filter"},
	{tabLabels, "Labels"},
	{tabWriteback, "Write-back"},
	{tabReview, "Review"},
}

// listFields are edited as one entry per line (an open sub-editor), not inline.
var listFields = map[fieldID]bool{fSymlinks: true, fPostCreate: true, fDevCommands: true, fPreRemove: true, fEnv: true, fAppLabels: true}

// textFields are edited inline, character by character.
var textFields = map[fieldID]bool{
	fLabel: true, fName: true, fPath: true, fRepo: true, fDefaultBranch: true,
	fSandboxImage: true, fBranchPrefix: true, fCap: true, fPortRange: true, fPortsPerSession: true,
}

// inheritable maps a field to its config.ProjectInherits bit, for the fields
// that have a [defaults] counterpart. Only these render the inherited ghost and
// respond to ctrl+o.
var inheritable = map[fieldID]func(*config.ProjectInherits) *bool{
	fSymlinks:   func(i *config.ProjectInherits) *bool { return &i.Symlinks },
	fPostCreate: func(i *config.ProjectInherits) *bool { return &i.PostCreate },
	fEnv:        func(i *config.ProjectInherits) *bool { return &i.Env },
	fLabels:     func(i *config.ProjectInherits) *bool { return &i.MatchLabels },
	fMatchMode:  func(i *config.ProjectInherits) *bool { return &i.MatchMode },
	fDedup:      func(i *config.ProjectInherits) *bool { return &i.DedupMode },
	fSetLabel:   func(i *config.ProjectInherits) *bool { return &i.OnSentSetLabel },
	fBlockedLabel: func(i *config.ProjectInherits) *bool {
		return &i.BlockedLabelID
	},
	fAutoPRComments: func(i *config.ProjectInherits) *bool { return &i.AutoPRComments },
	fReview:         func(i *config.ProjectInherits) *bool { return &i.Review },
	fRequirePlan:    func(i *config.ProjectInherits) *bool { return &i.RequirePlan },
}

type pickOpt struct{ id, label string }

type picker struct {
	title  string
	field  fieldID
	opts   []pickOpt
	multi  bool
	cursor int
	sel    map[string]bool
}

type formModel struct {
	cfg      *config.Config
	isNew    bool
	origName string
	poll     config.Project // working copy of the project being edited
	capBuf   string         // text buffer for concurrency_cap
	portsBuf string         // text buffer for ports_per_session

	// Line buffers for the list fields; folded back into poll on save.
	symlinks    []string
	postCreate  []string
	devCommands []string // long-running dev processes; only the ACTIVE session runs them
	preRemove   []string // teardown hook, run before a worktree is removed
	env         []string // "KEY=value" per line
	appLabels   []string // a stack member's labels: which issues need it checked out

	teams   []linear.Team // available before a team is picked
	meta    *teamMeta
	loading string
	loadErr string

	tab     formTab
	cursor  int
	picker  *picker
	editing bool     // a list field is OPEN for line editing
	lineCur int      // which line, while editing
	errs    []string // validation errors shown at the bottom

	// Unsaved-changes guard. baseline is a snapshot of the editable state taken
	// when the form opened and re-taken whenever an ASYNC load fills something in
	// (repo detection, branch/team metadata) — those are not the human's edits and
	// must not make an untouched form look dirty. esc on a dirty form arms
	// confirmDiscard instead of throwing the work away silently; a clean form
	// still closes instantly.
	baseline       string
	confirmDiscard bool

	// Tabs carrying a validation error, so a problem on a HIDDEN tab is still
	// visible in the strip — save can fail for a field the user cannot currently
	// see. Only errors we can attribute to a field are marked; config.Validate's
	// generic messages have no tab and are shown in the error list alone.
	errTabs map[formTab]bool

	// idAuto marks the ID field as still tracking the Label: every label
	// keystroke re-derives it. Typing in the ID clears this for good, so a
	// hand-picked identity is never silently rewritten. An existing project
	// starts false — its ID is load-bearing and must not drift when someone
	// edits the label.
	idAuto bool

	// idEdited records that a human actually typed in the ID field. Only then is
	// the ID canonicalized on save: configs predating Label hold names that are
	// not slugs ("Okane"), and re-slugging one on an unrelated save would fire a
	// rename nobody asked for. An untouched ID is saved verbatim.
	idEdited bool

	// repoAuto marks the current Repo value as detected rather than typed, purely
	// so the view can say where it came from. branchAuto is the same idea for
	// Default branch, and additionally GATES the fill: an existing project's
	// configured branch is a decision that must never be overwritten by a probe,
	// so only a new project starts with it set.
	repoAuto   bool
	branchAuto bool

	// inspectedFor is the Path the last git inspection ran against, so moving the
	// cursor around re-runs it only when the path actually changed. inspected
	// holds that answer: the branch list feeding the Default branch picker, and
	// whether the path is a checkout at all.
	inspectedFor string
	inspected    gitrepo.Info
	branches     []string

	// dirs is the folder browser, open over the form while the user picks a
	// checkout. A new project opens straight into it — the path is the field
	// every other Repo-tab value is derived from.
	dirs *dirPicker
}

// pathInspectedMsg carries one background git inspection back to the form. snap
// marks an inspection the FOLDER BROWSER asked for, which is allowed to rewrite
// Path to the checkout's root; an inspection of a typed path never moves what
// the user is typing.
type pathInspectedMsg struct {
	path string
	snap bool
	info gitrepo.Info
}

// inspectPathCmd reads a checkout's repo/branches/root off the UI thread,
// bounded so a stale network mount cannot wedge the form.
func inspectPathCmd(path string, snap bool) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return pathInspectedMsg{path: path, snap: snap, info: gitrepo.Inspect(ctx, path)}
	}
}

// maybeInspectPath returns an inspection command when the path has changed since
// the last one. Everything it fills in is fill-only: a detected value never
// overwrites what the user typed, and a checkout with no GitHub remote leaves
// Repo empty (the safe, fail-closed value — see internal/gitrepo).
func (f *formModel) maybeInspectPath() tea.Cmd {
	path := strings.TrimSpace(f.poll.Path)
	if path == "" || path == f.inspectedFor {
		return nil
	}
	f.inspectedFor = path
	return inspectPathCmd(path, false)
}

// lineBuf returns the line buffer backing a list field, or nil.
func (f *formModel) lineBuf(fd fieldID) *[]string {
	switch fd {
	case fSymlinks:
		return &f.symlinks
	case fPostCreate:
		return &f.postCreate
	case fDevCommands:
		return &f.devCommands
	case fPreRemove:
		return &f.preRemove
	case fEnv:
		return &f.env
	case fAppLabels:
		return &f.appLabels
	}
	return nil
}

// inherits reports whether the focused field currently takes its value from
// [defaults]. Fields with no [defaults] counterpart always report false.
func (f *formModel) inherits(fd fieldID) bool {
	get, ok := inheritable[fd]
	if !ok {
		return false
	}
	return *get(&f.poll.Inherits)
}

// setInherit flips a field between inheriting and overriding. Reverting to
// inherit refills the field from [defaults] so the ghost shows what will apply.
func (f *formModel) setInherit(fd fieldID, v bool) {
	get, ok := inheritable[fd]
	if !ok {
		return
	}
	*get(&f.poll.Inherits) = v
	if !v {
		return
	}
	d := f.cfg.Defaults
	switch fd {
	case fSymlinks:
		f.symlinks = slices.Clone(d.Symlinks)
	case fPostCreate:
		f.postCreate = slices.Clone(d.PostCreate)
	case fEnv:
		f.env = envLines(d.Env)
	case fLabels:
		f.poll.MatchLabels = slices.Clone(d.MatchLabels)
	case fMatchMode:
		f.poll.MatchMode = orDefault(d.MatchMode, config.DefaultMatchMode)
	case fDedup:
		f.poll.DedupMode = orDefault(d.DedupMode, config.DefaultDedupMode)
	case fSetLabel:
		f.poll.OnSentSetLabel = d.OnSentSetLabel
	case fBlockedLabel:
		f.poll.BlockedLabelID = d.BlockedLabelID
	case fAutoPRComments:
		f.poll.AutoPRComments = d.AutoPRComments
	case fReview:
		f.poll.Review = slices.Clone(d.Review)
	case fRequirePlan:
		f.poll.RequirePlan = d.RequirePlan
	}
}

// override promotes the focused field to a project-level value. Called whenever
// an edit lands on an inheritable field, so editing IS overriding.
func (f *formModel) override(fd fieldID) { f.setInherit(fd, false) }

func orDefault(v, fallback string) string {
	if v != "" {
		return v
	}
	return fallback
}

// plural returns the "y"/"ies" tail for an "entr%s" count.
func plural(n int) string {
	if n == 1 {
		return "y"
	}
	return "ies"
}

func newFormModel(cfg *config.Config, existing *config.Project) (*formModel, tea.Cmd) {
	return newFormModelKind(cfg, existing, "")
}

// newStackForm opens the form on a NEW stack. A stack has no checkout, so
// unlike a new project it skips the folder browser and starts on the label.
func newStackForm(cfg *config.Config) (*formModel, tea.Cmd) {
	return newFormModelKind(cfg, nil, config.ProjectKindStack)
}

// newFormModelKind is newFormModel with the kind of a NEW entry ("" for a
// repository project, config.ProjectKindStack for a stack); an existing
// project carries its own kind.
func newFormModelKind(cfg *config.Config, existing *config.Project, kind string) (*formModel, tea.Cmd) {
	f := &formModel{cfg: cfg, isNew: existing == nil}
	if existing != nil {
		f.origName = existing.Name
		f.poll = *existing
		f.poll.StateIDs = slices.Clone(existing.StateIDs)
		f.poll.MatchLabels = slices.Clone(existing.MatchLabels)
		f.poll.PrioritySort = slices.Clone(existing.PrioritySort)
		f.poll.Review = slices.Clone(existing.Review)
		f.poll.Labels = slices.Clone(existing.Labels)
		if existing.ConcurrencyCap > 0 {
			f.capBuf = strconv.Itoa(existing.ConcurrencyCap)
		}
		if existing.PortsPerSession > 0 {
			f.portsBuf = strconv.Itoa(existing.PortsPerSession)
		}
		// A project that has never polled carries empty enums, which Validate
		// rejects. Seed the same defaults a fresh config gets so opening the
		// form on a non-polling project yields a saveable state. A stack MEMBER
		// is skipped: it never polls, and its stack-owned keys are kept verbatim
		// (ignored while it is a member) rather than filled with seeds.
		if !existing.Polls() && !existing.InStack() {
			seedPollDefaults(&f.poll)
			if f.capBuf == "" {
				f.capBuf = "1"
			}
		}
	} else {
		// A brand-new project inherits everything it can, so it picks up
		// whatever shared setup [defaults] already carries.
		f.poll = config.Project{
			DefaultBranch: config.DefaultBranchName,
			Inherits: config.ProjectInherits{
				Symlinks: true, PostCreate: true, Env: true,
				MatchLabels: true, MatchMode: true, OnSentSetLabel: true,
				BlockedLabelID: true, DedupMode: true, PrioritySort: true, AutoPRComments: true,
				Review: true, RequirePlan: true,
			},
		}
		seedPollDefaults(&f.poll)
		f.capBuf = "1"
		f.idAuto = true // a new project derives its ID from the label until told otherwise
		// The seeded "main" is a placeholder, not a choice: the checkout's own
		// default branch replaces it as soon as one is picked.
		f.branchAuto = true
		if kind == config.ProjectKindStack {
			// No checkout, so no base branch to seed and nothing for an
			// inspection to fill.
			f.poll.Kind, f.poll.DefaultBranch, f.branchAuto = kind, "", false
		}
	}
	// Inherited fields show the [defaults] value; overridden ones the project's.
	f.symlinks = slices.Clone(f.poll.Symlinks)
	f.postCreate = slices.Clone(f.poll.PostCreate)
	// dev_commands is per project by design (no [defaults] counterpart): a dev
	// server command belongs to one repository, so a new project starts empty
	// rather than inheriting someone else's stack.
	f.devCommands = slices.Clone(f.poll.DevCommands)
	f.preRemove = slices.Clone(f.poll.PreRemove)
	f.env = envLines(f.poll.Env)
	f.appLabels = slices.Clone(f.poll.Labels)
	if f.isNew {
		f.symlinks = slices.Clone(cfg.Defaults.Symlinks)
		f.postCreate = slices.Clone(cfg.Defaults.PostCreate)
		f.env = envLines(cfg.Defaults.Env)
		f.poll.MatchLabels = slices.Clone(cfg.Defaults.MatchLabels)
		f.poll.MatchMode = orDefault(cfg.Defaults.MatchMode, config.DefaultMatchMode)
		f.poll.DedupMode = orDefault(cfg.Defaults.DedupMode, config.DefaultDedupMode)
		f.poll.OnSentSetLabel = cfg.Defaults.OnSentSetLabel
		f.poll.BlockedLabelID = cfg.Defaults.BlockedLabelID
		f.poll.AutoPRComments = cfg.Defaults.AutoPRComments
		f.poll.Review = slices.Clone(cfg.Defaults.Review)
		f.poll.RequirePlan = cfg.Defaults.RequirePlan
	}
	var cmd tea.Cmd
	if cfg.Linear.Configured() && f.poll.TeamID != "" {
		f.loading = "loading team metadata…"
		cmd = loadMetaCmd(cfg, f.poll.TeamID, false)
	} else if cfg.Linear.Configured() {
		f.loading = "loading teams…"
		cmd = fetchTeamsCmd(cfg)
	}
	// An existing project with a path but no repo gets one filled in on open,
	// and its branch list is ready before the user reaches the field.
	cmd = tea.Batch(cmd, f.maybeInspectPath())
	// A NEW project opens straight into the folder browser: the checkout is the
	// one thing nothing else can be derived without, and everything on this tab
	// (label, id, repo, default branch) falls out of it. esc backs out to an
	// empty form, so nothing is forced.
	if f.isNew && !f.poll.IsStack() {
		var open tea.Cmd
		f.dirs, open = newDirPicker(dirPickerStart(cfg, ""))
		cmd = tea.Batch(cmd, open)
	}
	f.rebase()
	return f, cmd
}

// openDirPicker puts the folder browser over the form, seeded at the current
// path (or the directory most of the configured projects live in).
func (f *formModel) openDirPicker() tea.Cmd {
	var cmd tea.Cmd
	f.dirs, cmd = newDirPicker(dirPickerStart(f.cfg, f.poll.Path))
	return cmd
}

// choosePath adopts a folder picked in the browser and re-inspects it, with the
// root-snapping the browser is allowed to do: picking any directory INSIDE a
// checkout yields the checkout itself, so browsing into src/ and hitting enter
// still configures the repository.
func (f *formModel) choosePath(path string) tea.Cmd {
	f.poll.Path = path
	f.inspectedFor = path
	return inspectPathCmd(path, true)
}

// applyInspection folds a git inspection into the form. Every write here is
// FILL-ONLY — an empty field, or a value this form put there itself — so a probe
// can never overwrite a human's decision.
func (f *formModel) applyInspection(v pathInspectedMsg) {
	f.inspected, f.branches, f.inspectedFor = v.info, v.info.Branches, v.path
	if v.snap && v.info.Root != "" {
		f.poll.Path = v.info.Root
		f.inspectedFor = v.info.Root
	}
	if v.info.Repo != "" && strings.TrimSpace(f.poll.Repo) == "" {
		f.poll.Repo, f.repoAuto = v.info.Repo, true
	}
	if v.info.DefaultBranch != "" && (f.branchAuto || strings.TrimSpace(f.poll.DefaultBranch) == "") {
		f.poll.DefaultBranch = v.info.DefaultBranch
	}
	// Identity is suggested for a NEW project only: filling an existing project's
	// empty label would write a label key nobody asked for on the next save.
	if !f.isNew {
		return
	}
	if strings.TrimSpace(f.poll.Label) == "" {
		f.poll.Label = config.LabelFromPath(f.poll.Path)
	}
	if f.idAuto {
		f.poll.Name = config.Slug(f.poll.Label)
	}
}

// snapshot serializes everything a human can edit in this form. Maps print in
// sorted key order under %v, so the result is stable across identical states.
func (f *formModel) snapshot() string {
	return fmt.Sprintf("%+v|%s|%s|%v|%v|%v|%v|%v|%v", f.poll, f.capBuf, f.portsBuf, f.symlinks, f.postCreate, f.devCommands, f.preRemove, f.env, f.appLabels)
}

// rebase declares the CURRENT state to be the unmodified one. Called on open and
// after every async fill, so only human edits count as dirty.
func (f *formModel) rebase() { f.baseline = f.snapshot() }

// dirty reports whether the form holds edits that a cancel would throw away.
func (f *formModel) dirty() bool { return f.snapshot() != f.baseline }

// seedPollDefaults fills the polling enums that Validate requires a value for,
// leaving any already-set field alone. Applied to a project with no polling
// config yet so the form opens in a saveable state.
func seedPollDefaults(p *config.Project) {
	if p.CycleMode == "" {
		p.CycleMode = "none"
	}
	if p.MatchMode == "" {
		p.MatchMode = "any"
	}
	if p.AssigneeMode == "" {
		p.AssigneeMode = "anyone"
	}
	if p.DedupMode == "" {
		p.DedupMode = "seen"
	}
}

// fields returns the visible fields of the ACTIVE tab; conditional levels
// appear only once their gating selection exists. fSave is appended to every
// tab so the form can be committed without navigating back to a particular one.
func (f *formModel) fields() []fieldID {
	var fs []fieldID
	switch f.tab {
	case tabRepo:
		switch {
		case f.poll.IsStack():
			// A stack has no checkout: every repository field belongs to its
			// members, listed read-only.
			fs = []fieldID{fLabel, fName, fBranchPrefix, fAgent, fSandbox, fSandboxImage, fGoalMode, fMembers}
		case f.poll.InStack():
			// A member owns its repository only; the agent and branch prefix
			// are the stack's (and kept, hidden, for leaving it).
			fs = []fieldID{fLabel, fName, fStack, fAppLabels, fPath, fRepo, fDefaultBranch, fSymlinks, fPostCreate, fPreRemove, fDevCommands, fPortRange, fPortsPerSession, fEnv}
		default:
			fs = []fieldID{fLabel, fName}
			if f.hasStacks() {
				fs = append(fs, fStack)
			}
			fs = append(fs, fPath, fRepo, fDefaultBranch, fBranchPrefix, fAgent, fSandbox, fSandboxImage, fGoalMode, fSymlinks, fPostCreate, fPreRemove, fDevCommands, fPortRange, fPortsPerSession, fEnv)
		}
	case tabFilter:
		fs = []fieldID{fEnabled, fTeam}
		if f.poll.TeamID != "" {
			fs = append(fs, fProject, fCycleMode)
			if f.poll.CycleMode == "pinned" {
				fs = append(fs, fCycle)
			}
			fs = append(fs, fStates, fAssignee)
			if f.poll.AssigneeMode == "user" {
				fs = append(fs, fAssigneeUser)
			}
		}
		fs = append(fs, fCap)
		// Not team-scoped: a teamless project can still set or override the gate.
		fs = append(fs, fRequirePlan)
	case tabLabels:
		// Team-scoped: label UUIDs only exist within the picked team.
		if f.poll.TeamID != "" {
			fs = append(fs, fLabels, fMatchMode, fDedup)
			if f.poll.DedupMode == "label" {
				fs = append(fs, fSetLabel)
			}
		}
	case tabWriteback:
		if f.poll.TeamID != "" {
			// Grouped spawn / PR / merged / blocked, each state paired with its
			// comment toggle.
			fs = append(fs, fOnSpawnState, fCommentOnSpawn, fOnPRState)
			if f.poll.OnPRStateID != "" || f.poll.CommentOnPR {
				// The "wait for green checks" gate only means anything once the
				// PR transition (state move or comment) is actually configured.
				fs = append(fs, fPRRequiresChecks)
			}
			fs = append(fs, fCommentOnPR, fOnMergedState, fCommentOnMerged, fBlockedLabel, fCommentOnBlocked)
		}
	case tabReview:
		fs = []fieldID{fAutoPRComments, fReview}
	}
	return append(fs, fSave)
}

// hasStacks reports whether the config holds any stack to join.
func (f *formModel) hasStacks() bool {
	return slices.ContainsFunc(f.cfg.Projects, func(p config.Project) bool { return p.IsStack() })
}

// visibleTabs lists the tabs this entry shows. A stack MEMBER shows only its
// repository: the Linear filter, labels, write-back and review are the stack's.
func (f *formModel) visibleTabs() []formTab {
	if f.poll.InStack() {
		return []formTab{tabRepo}
	}
	out := make([]formTab, len(formTabs))
	for i, t := range formTabs {
		out[i] = t.tab
	}
	return out
}

// needsTeam reports whether the active tab is empty for want of a team, so the
// view can say so instead of showing a bare Save.
func (f *formModel) needsTeam() bool {
	return f.poll.TeamID == "" && (f.tab == tabLabels || f.tab == tabWriteback)
}

func (f *formModel) update(msg tea.Msg) (tea.Cmd, formEvent) {
	switch v := msg.(type) {
	case teamsMsg:
		f.loading = ""
		if v.err != nil {
			f.loadErr = "linear teams: " + v.err.Error()
		} else {
			f.teams, f.loadErr = v.teams, ""
		}
	case pathInspectedMsg:
		// Only for the path we asked about: the user may have changed it while
		// the inspection was in flight, and answering about the old checkout
		// would fill the form with facts about a repository it no longer names.
		if v.path == strings.TrimSpace(f.poll.Path) {
			f.applyInspection(v)
		}
	case dirLoadedMsg:
		if f.dirs != nil {
			cmd, _ := f.dirs.update(v)
			f.rebase()
			return cmd, formNone
		}
	case metaMsg:
		f.loading = ""
		if v.err != nil {
			f.loadErr = "linear: " + v.err.Error()
		} else if v.teamID == f.poll.TeamID {
			f.meta, f.loadErr = v.meta, ""
		}
	case tea.KeyPressMsg:
		return f.key(v)
	}
	// Every case above is an async load, not a human edit — re-baseline so an
	// auto-detected repo (or arriving metadata) never arms the discard prompt.
	f.rebase()
	return nil, formNone
}

func (f *formModel) key(k tea.KeyPressMsg) (tea.Cmd, formEvent) {
	// The discard prompt owns every keystroke while it is up, so a stray key can
	// neither answer it by accident nor edit the form underneath it.
	if f.confirmDiscard {
		f.confirmDiscard = false
		if s := k.String(); s == "y" || s == "Y" {
			return nil, formCancel
		}
		return nil, formNone
	}
	// The folder browser sits OVER the form and owns every keystroke while it is
	// up — it types to filter, so an unconsumed key would edit the field behind it.
	if f.dirs != nil {
		cmd, ev := f.dirs.update(k)
		switch ev {
		case dirPickerCancel:
			f.dirs = nil
		case dirPickerChosen:
			chosen := f.dirs.chosen
			f.dirs = nil
			return f.choosePath(chosen), formNone
		}
		return cmd, formNone
	}
	if f.picker != nil {
		return f.pickerKey(k), formNone
	}
	if f.editing {
		return nil, f.editList(k)
	}
	fields := f.fields()
	if f.cursor >= len(fields) {
		f.cursor = len(fields) - 1
	}
	cur := fields[f.cursor]

	switch k.String() {
	case "esc":
		// A filled-in multi-tab form is a lot of work to lose to one keystroke.
		if f.dirty() {
			f.confirmDiscard = true
			return nil, formNone
		}
		return nil, formCancel
	// left/right are aliases for the tab switch, matching the settings form —
	// arrow-based section switching worked in one of the two forms only.
	case "tab", "right":
		f.switchTab(1)
		return f.leftField(cur), formNone
	case "shift+tab", "left":
		f.switchTab(-1)
		return f.leftField(cur), formNone
	case "up":
		if f.cursor > 0 {
			f.cursor--
		}
		return f.leftField(cur), formNone
	case "down":
		if f.cursor < len(fields)-1 {
			f.cursor++
		}
		return f.leftField(cur), formNone
	case "ctrl+r":
		return f.refresh(), formNone
	case "ctrl+o":
		// Toggle inherit ↔ override on the focused field.
		if _, ok := inheritable[cur]; ok {
			f.setInherit(cur, !f.inherits(cur))
		}
		return nil, formNone
	case "enter":
		return f.interact(cur)
	}

	if !textFields[cur] {
		if k.String() == "r" {
			return f.refresh(), formNone
		}
		return nil, formNone
	}

	// Inline text editing. fCap keeps its digits-only filter.
	buf := f.textBuf(cur)
	if buf == nil {
		return nil, formNone
	}
	// Typed over: no longer this form's own suggestion, so a later inspection
	// must leave both fields alone.
	switch cur {
	case fRepo:
		f.repoAuto = false
	case fDefaultBranch:
		f.branchAuto = false
	}
	switch {
	case k.Code == tea.KeyBackspace:
		if *buf != "" {
			rs := []rune(*buf)
			*buf = string(rs[:len(rs)-1])
		}
	case k.Text != "": // printable runes, incl. space and paste (bubbletea v2)
		if cur == fCap || cur == fPortsPerSession {
			for _, r := range k.Text {
				if r >= '0' && r <= '9' {
					*buf += string(r)
				}
			}
		} else {
			*buf += k.Text
		}
	}
	f.afterTextEdit(cur)
	return nil, formNone
}

// afterTextEdit keeps the Label → ID derivation live: while the ID still tracks
// the label (idAuto), every label keystroke re-slugs it, so a human types one
// name and gets a valid identity for free. Typing in the ID field itself breaks
// the link permanently — an ID the human chose is never overwritten.
//
// Only the ID is normalized as you type; the label is free text and stays
// verbatim.
func (f *formModel) afterTextEdit(fd fieldID) {
	switch fd {
	case fLabel:
		if f.idAuto {
			f.poll.Name = config.Slug(f.poll.Label)
		}
	case fName:
		f.idAuto, f.idEdited = false, true
		f.poll.Name = config.SlugTyping(f.poll.Name)
	}
}

// paste inserts clipboard text into the focused field. An open list sub-editor
// takes a MULTI-line paste as multiple entries (pasting several symlinks at once
// is the point); a single-line field takes the first non-blank line.
func (f *formModel) paste(s string) {
	// The folder browser has no editable buffer of its own — a paste landing in
	// the field behind it would be invisible.
	if f.picker != nil || f.dirs != nil || s == "" {
		return
	}
	fields := f.fields()
	if f.cursor < 0 || f.cursor >= len(fields) {
		return
	}
	cur := fields[f.cursor]

	if f.editing {
		buf := f.lineBuf(cur)
		if buf == nil {
			return
		}
		lines := pasteLines(s)
		if len(lines) == 0 {
			return
		}
		// The first pasted line continues the current entry; the rest become
		// new entries after it, and the cursor follows to the last one.
		(*buf)[f.lineCur] += lines[0]
		if rest := lines[1:]; len(rest) > 0 {
			tail := append(rest, (*buf)[f.lineCur+1:]...)
			*buf = append((*buf)[:f.lineCur+1], tail...)
			f.lineCur += len(rest)
		}
		return
	}

	buf := f.textBuf(cur)
	if buf == nil {
		return
	}
	if cur == fCap || cur == fPortsPerSession {
		*buf += pasteDigits(s)
		return
	}
	switch cur {
	case fRepo:
		f.repoAuto = false // pasted over: no longer the detected value
	case fDefaultBranch:
		f.branchAuto = false
	}
	*buf += pasteInline(s)
	f.afterTextEdit(cur)
}

// leftField runs whatever should happen when focus leaves a field. Today that
// is only the git inspection behind Path's autofill, triggered on LEAVING it:
// resolving a checkout mid-typing would fire once per keystroke.
func (f *formModel) leftField(fd fieldID) tea.Cmd {
	if fd != fPath {
		return nil
	}
	return f.maybeInspectPath()
}

// switchTab moves to the next/previous tab, resetting the cursor so it can
// never point past the new tab's shorter field list.
func (f *formModel) switchTab(delta int) {
	tabs := f.visibleTabs()
	n := len(tabs)
	i := max(slices.Index(tabs, f.tab), 0)
	f.tab = tabs[(i+delta%n+n)%n]
	f.cursor, f.editing = 0, false
}

// textBuf returns the string backing an inline-editable field.
func (f *formModel) textBuf(fd fieldID) *string {
	switch fd {
	case fLabel:
		return &f.poll.Label
	case fName:
		return &f.poll.Name
	case fPath:
		return &f.poll.Path
	case fRepo:
		return &f.poll.Repo
	case fDefaultBranch:
		return &f.poll.DefaultBranch
	case fBranchPrefix:
		return &f.poll.BranchPrefix
	case fSandboxImage:
		return &f.poll.SandboxImage
	case fCap:
		return &f.capBuf
	case fPortRange:
		return &f.poll.PortRange
	case fPortsPerSession:
		return &f.portsBuf
	}
	return nil
}

// editList drives an OPEN list field: arrows move between lines, enter adds a
// line, backspace edits (or removes an empty line), esc closes back to field
// navigation. Mirrors the project editor's list sub-editor.
func (f *formModel) editList(k tea.KeyPressMsg) formEvent {
	cur := f.fields()[f.cursor]
	buf := f.lineBuf(cur)
	if buf == nil {
		f.editing = false
		return formNone
	}
	switch k.String() {
	case "esc":
		f.editing = false
	case "ctrl+s":
		f.editing = false
		_, ev := f.save()
		return ev
	case "up":
		if f.lineCur > 0 {
			f.lineCur--
		}
	case "down":
		if f.lineCur < len(*buf)-1 {
			f.lineCur++
		}
	case "enter":
		f.lineCur++
		*buf = append((*buf)[:f.lineCur], append([]string{""}, (*buf)[f.lineCur:]...)...)
	case "backspace":
		if (*buf)[f.lineCur] == "" && len(*buf) > 1 {
			*buf = append((*buf)[:f.lineCur], (*buf)[f.lineCur+1:]...)
			if f.lineCur > 0 {
				f.lineCur--
			}
		} else {
			(*buf)[f.lineCur] = dropLastRune((*buf)[f.lineCur])
		}
	default:
		if k.Text != "" {
			(*buf)[f.lineCur] += k.Text
		}
	}
	return formNone
}

func (f *formModel) refresh() tea.Cmd {
	f.loadErr = ""
	if f.poll.TeamID == "" {
		f.loading = "loading teams…"
		return fetchTeamsCmd(f.cfg)
	}
	f.loading = "refreshing team metadata…"
	return loadMetaCmd(f.cfg, f.poll.TeamID, true)
}

func (f *formModel) interact(cur fieldID) (tea.Cmd, formEvent) {
	switch {
	case cur == fPath:
		// Typable AND browsable, like the branch below: enter opens the folder
		// browser, but the field stays free text so a path you already know —
		// or one on a machine the browser cannot reach — is never a dead end.
		return f.openDirPicker(), formNone
	case cur == fDefaultBranch:
		// Typable AND pickable: enter lists the checkout's branches, but the
		// field stays free text so a path that is not a checkout — or a branch
		// that does not exist yet — is never a dead end.
		return f.openPicker(cur), formNone
	case textFields[cur]:
		// enter advances to the next field
		if f.cursor < len(f.fields())-1 {
			f.cursor++
		}
		return f.leftField(cur), formNone
	case cur == fSave:
		return f.save()
	case listFields[cur]:
		// Opening a list field for editing IS overriding it.
		f.override(cur)
		if buf := f.lineBuf(cur); buf != nil && len(*buf) == 0 {
			*buf = []string{""}
		}
		f.editing, f.lineCur = true, 0
		return nil, formNone
	case cur == fSandbox:
		if f.poll.Sandbox == "docker" {
			f.poll.Sandbox = "none"
		} else {
			f.poll.Sandbox = "docker"
		}
		return nil, formNone
	case cur == fAgent:
		f.cycleAgent()
		return nil, formNone
	case cur == fMembers:
		// Read-only: a member joins a stack from its OWN form.
		return nil, formNone
	case boolFields[cur]:
		f.toggleBool(cur)
		return nil, formNone
	default:
		return f.openPicker(cur), formNone
	}
}

// cycleAgent advances the per-project coding-agent override, wrapping through
// "" (inherit [defaults].agent) and each known kind.
func (f *formModel) cycleAgent() {
	opts := projAgentOptions()
	for i, o := range opts {
		if o == f.poll.Agent {
			f.poll.Agent = opts[(i+1)%len(opts)]
			return
		}
	}
	f.poll.Agent = opts[0]
}

// toggleBool flips a boolean field in place.
func (f *formModel) toggleBool(cur fieldID) {
	switch cur {
	case fGoalMode:
		if !f.poll.GoalMode && (f.poll.Sandbox != "docker" || (f.poll.TeamID == "") != (f.poll.ProjectID == "")) {
			f.loadErr = "Goal mode needs Docker. Select both Linear IDs or leave both empty."
			return
		}
		f.loadErr = ""
		f.poll.GoalMode = !f.poll.GoalMode
	case fAutoPRComments:
		f.override(cur)
		f.poll.AutoPRComments = !f.poll.AutoPRComments
	case fEnabled:
		f.poll.Enabled = !f.poll.Enabled
	case fPRRequiresChecks:
		f.poll.PRRequiresChecks = !f.poll.PRRequiresChecks
	case fRequirePlan:
		f.override(fRequirePlan) // toggling an inherited value IS overriding it
		f.poll.RequirePlan = !f.poll.RequirePlan
	case fCommentOnSpawn:
		f.poll.CommentOnSpawn = !f.poll.CommentOnSpawn
	case fCommentOnPR:
		f.poll.CommentOnPR = !f.poll.CommentOnPR
	case fCommentOnMerged:
		f.poll.CommentOnMerged = !f.poll.CommentOnMerged
	case fCommentOnBlocked:
		f.poll.CommentOnBlocked = !f.poll.CommentOnBlocked
	}
}

var metaFields = map[fieldID]bool{
	fProject: true, fCycle: true, fStates: true, fLabels: true,
	fAssigneeUser: true, fSetLabel: true,
	fOnSpawnState: true, fOnPRState: true, fOnMergedState: true, fBlockedLabel: true,
}

// boolFields are the toggles: enter flips them in place rather than opening a
// picker.
var boolFields = map[fieldID]bool{
	fGoalMode: true, fEnabled: true, fAutoPRComments: true,
	fRequirePlan:      true,
	fPRRequiresChecks: true, fCommentOnSpawn: true, fCommentOnPR: true,
	fCommentOnMerged: true, fCommentOnBlocked: true,
}

func (f *formModel) openPicker(cur fieldID) tea.Cmd {
	if metaFields[cur] && f.meta == nil {
		if f.poll.TeamID == "" {
			f.loadErr = "select a team first"
			return nil
		}
		f.loading = "loading team metadata…"
		return loadMetaCmd(f.cfg, f.poll.TeamID, false)
	}

	var (
		opts     []pickOpt
		multi    bool
		title    string
		selected []string
	)
	switch cur {
	case fTeam:
		teams := f.teams
		if f.meta != nil && len(f.meta.Teams) > 0 {
			teams = f.meta.Teams
		}
		if len(teams) == 0 {
			f.loading = "loading teams…"
			return fetchTeamsCmd(f.cfg)
		}
		title = "Team"
		for _, t := range teams {
			opts = append(opts, pickOpt{t.ID, t.Key + " — " + t.Name})
		}
		selected = []string{f.poll.TeamID}
	case fProject:
		title = "Project (optional)"
		opts = append(opts, pickOpt{"", "(none)"})
		for _, p := range f.meta.Projects {
			opts = append(opts, pickOpt{p.ID, p.Name + " (" + p.State + ")"})
		}
		selected = []string{f.poll.ProjectID}
	case fCycleMode:
		title = "Cycle mode"
		opts = []pickOpt{{"none", "none"}, {"active", "active"}, {"pinned", "pinned"}}
		selected = []string{f.poll.CycleMode}
	case fCycle:
		title = "Pinned cycle"
		for _, c := range f.meta.Cycles {
			lbl := fmt.Sprintf("#%d %s", c.Number, c.Name)
			if f.meta.ActiveCycle != nil && c.ID == f.meta.ActiveCycle.ID {
				lbl += " (active)"
			}
			opts = append(opts, pickOpt{c.ID, lbl})
		}
		if len(opts) == 0 {
			f.loadErr = "team has no cycles"
			return nil
		}
		selected = []string{f.poll.CycleID}
	case fStates:
		multi, title = true, "Workflow states"
		for _, s := range f.meta.States {
			opts = append(opts, pickOpt{s.ID, s.Name + " [" + s.Type + "]"})
		}
		selected = f.poll.StateIDs
		opts = f.withSelectedExtras(opts, selected, f.stateName)
	case fLabels:
		multi, title = true, "Trigger labels"
		for _, l := range f.meta.Labels {
			opts = append(opts, pickOpt{l.ID, labelDisplay(l)})
		}
		selected = f.poll.MatchLabels
		opts = f.withSelectedExtras(opts, selected, f.labelName)
	case fMatchMode:
		title = "Label match mode"
		opts = []pickOpt{{"any", "any"}, {"all", "all"}}
		selected = []string{f.poll.MatchMode}
	case fAssignee:
		title = "Assignee"
		opts = []pickOpt{{"anyone", "anyone"}, {"me", "me"}, {"user", "specific user"}}
		selected = []string{f.poll.AssigneeMode}
	case fAssigneeUser:
		title = "Assigned user"
		for _, u := range f.meta.Members {
			lbl := u.Name + " <" + u.Email + ">"
			if !u.Active {
				lbl += " (inactive)"
			}
			opts = append(opts, pickOpt{u.ID, lbl})
		}
		if len(opts) == 0 {
			f.loadErr = "team has no members"
			return nil
		}
		selected = []string{f.poll.AssigneeUserID}
	case fDefaultBranch:
		if len(f.branches) == 0 {
			// Not a checkout, or the path is not set yet. Say so instead of
			// opening an empty list — the field is still typable.
			f.loadErr = "no branches found — set Path to a git checkout, or type the branch"
			return f.maybeInspectPath()
		}
		title = "Default branch"
		for _, b := range f.branches {
			opts = append(opts, pickOpt{b, b})
		}
		selected = []string{f.poll.DefaultBranch}
	case fDedup:
		title = "Dedup mode"
		opts = []pickOpt{{"label", "label (flip trigger label on spawn)"}, {"seen", "seen (local seen-file)"}}
		selected = []string{f.poll.DedupMode}
	case fSetLabel:
		title = "on_sent: set label"
		selected = []string{f.poll.OnSentSetLabel}
		for _, l := range f.meta.Labels {
			opts = append(opts, pickOpt{l.ID, labelDisplay(l)})
		}
	case fOnSpawnState:
		title = "On agent start → state (e.g. In Progress)"
		opts, selected = f.stateOpts(), []string{f.poll.OnSpawnStateID}
	case fOnPRState:
		title = "On PR → state (e.g. In Review)"
		opts, selected = f.stateOpts(), []string{f.poll.OnPRStateID}
	case fOnMergedState:
		title = "On merged → state (e.g. Done)"
		opts, selected = f.stateOpts(), []string{f.poll.OnMergedStateID}
	case fBlockedLabel:
		title = "On blocked → label (optional)"
		opts = append(opts, pickOpt{"", "(none)"})
		for _, l := range f.meta.Labels {
			opts = append(opts, pickOpt{l.ID, labelDisplay(l)})
		}
		selected = []string{f.poll.BlockedLabelID}
	case fStack:
		title = "Stack (optional)"
		opts = append(opts, pickOpt{"", "(none — a project of its own)"})
		for _, p := range f.cfg.Projects {
			if p.IsStack() {
				opts = append(opts, pickOpt{p.Name, p.DisplayName()})
			}
		}
		selected = []string{f.poll.Stack}
	case fReview:
		multi, title = true, "Review providers"
		for _, k := range f.cfg.ReviewCatalogKinds() {
			opts = append(opts, pickOpt{k, k})
		}
		if len(opts) == 0 {
			f.loadErr = "no review providers configured — add a [[review.provider]] to the review catalog first"
			return nil
		}
		selected = f.poll.ReviewKindStrings()
	}

	p := &picker{title: title, field: cur, opts: opts, multi: multi, sel: map[string]bool{}}
	for _, id := range selected {
		if id != "" {
			p.sel[id] = true
		}
	}
	if !multi {
		for i, o := range opts {
			if p.sel[o.id] {
				p.cursor = i
				break
			}
		}
	}
	f.picker = p
	return nil
}

func (f *formModel) pickerKey(k tea.KeyPressMsg) tea.Cmd {
	p := f.picker
	switch k.String() {
	case "esc":
		f.picker = nil
	case "up", "k":
		if p.cursor > 0 {
			p.cursor--
		}
	case "down", "j":
		if p.cursor < len(p.opts)-1 {
			p.cursor++
		}
	case "space":
		if p.multi && len(p.opts) > 0 {
			id := p.opts[p.cursor].id
			if p.sel[id] {
				delete(p.sel, id)
			} else {
				p.sel[id] = true
			}
		}
	case "enter":
		f.picker = nil
		return f.applyPick(p)
	}
	return nil
}

func (f *formModel) applyPick(p *picker) tea.Cmd {
	if len(p.opts) == 0 {
		return nil
	}
	// Picking a value for an inheritable field promotes it to an override.
	f.override(p.field)
	if p.multi {
		var ids []string
		for _, o := range p.opts { // keep option order, not toggle order
			if p.sel[o.id] {
				ids = append(ids, o.id)
			}
		}
		switch p.field {
		case fStates:
			f.poll.StateIDs = ids
		case fLabels:
			f.poll.MatchLabels = ids
		case fReview:
			// override(p.field) above already cleared Inherits.Review; without it
			// projectToFile would omit the key and Save would silently discard this.
			f.poll.SetReviewKinds(ids)
		}
		return nil
	}

	id := p.opts[p.cursor].id
	switch p.field {
	case fTeam:
		if id != f.poll.TeamID {
			f.poll.TeamID = id
			// Everything team-scoped is invalid across teams.
			f.poll.ProjectID, f.poll.CycleID = "", ""
			f.poll.StateIDs, f.poll.MatchLabels = nil, nil
			f.poll.AssigneeUserID = ""
			f.poll.OnSentSetLabel = ""
			f.meta = nil
			f.loading = "loading team metadata…"
			return loadMetaCmd(f.cfg, id, false)
		}
	case fProject:
		f.poll.ProjectID = id
	case fCycleMode:
		f.poll.CycleMode = id
		if id != "pinned" {
			f.poll.CycleID = ""
		}
	case fCycle:
		f.poll.CycleID = id
	case fDefaultBranch:
		f.poll.DefaultBranch, f.branchAuto = id, false
	case fMatchMode:
		f.poll.MatchMode = id
	case fAssignee:
		f.poll.AssigneeMode = id
		if id != "user" {
			f.poll.AssigneeUserID = ""
		}
	case fAssigneeUser:
		f.poll.AssigneeUserID = id
	case fDedup:
		f.poll.DedupMode = id
	case fSetLabel:
		f.poll.OnSentSetLabel = id
	case fOnSpawnState:
		f.poll.OnSpawnStateID = id
	case fOnPRState:
		f.poll.OnPRStateID = id
	case fOnMergedState:
		f.poll.OnMergedStateID = id
	case fBlockedLabel:
		f.poll.BlockedLabelID = id
	case fStack:
		f.poll.Stack = id
		// Joining or leaving a stack changes which tabs exist; stay on one
		// that still does. The cursor stays on the Stack field.
		if !slices.Contains(f.visibleTabs(), f.tab) {
			f.tab = tabRepo
		}
	}
	return nil
}

// stateOpts builds a single-select workflow-state option list led by "(none)"
// (clears the transition), shared by the three write-back state pickers.
func (f *formModel) stateOpts() []pickOpt {
	opts := []pickOpt{{"", "(none)"}}
	for _, s := range f.meta.States {
		opts = append(opts, pickOpt{s.ID, s.Name + " [" + s.Type + "]"})
	}
	return opts
}

// applyProject copies every edited field from src onto dst — the form now owns
// repository setup, Linear filter and write-back. Unexposed settings and the
// identity remain on dst; stack members cannot edit owner execution settings.
func applyProject(dst *config.Project, src config.Project) {
	// Label, unlike Name, is pure display — it carries no runtime identity, so
	// it saves like any other field. A Name change is a rename, handled before
	// this by the daemon, so dst.Name is already correct and stays untouched.
	dst.Label = src.Label
	dst.Kind = src.Kind
	dst.Stack = src.Stack
	dst.Labels = src.Labels
	dst.Path = src.Path
	dst.DefaultBranch = src.DefaultBranch
	dst.BranchPrefix = src.BranchPrefix
	dst.Agent = src.Agent
	if !dst.InStack() {
		dst.Sandbox = strings.TrimSpace(src.Sandbox)
		dst.SandboxImage = strings.TrimSpace(src.SandboxImage)
		dst.GoalMode = src.GoalMode
	}
	dst.Symlinks = src.Symlinks
	dst.PostCreate = src.PostCreate
	dst.DevCommands = src.DevCommands
	dst.PortRange = src.PortRange
	dst.PortsPerSession = src.PortsPerSession
	dst.PreRemove = src.PreRemove
	dst.Env = src.Env
	dst.Inherits = src.Inherits

	dst.Enabled = src.Enabled
	dst.TeamID = src.TeamID
	dst.ProjectID = src.ProjectID
	dst.CycleMode = src.CycleMode
	dst.CycleID = src.CycleID
	dst.StateIDs = src.StateIDs
	dst.MatchLabels = src.MatchLabels
	dst.MatchMode = src.MatchMode
	dst.AssigneeMode = src.AssigneeMode
	dst.AssigneeUserID = src.AssigneeUserID
	dst.ConcurrencyCap = src.ConcurrencyCap
	dst.PrioritySort = src.PrioritySort
	dst.DedupMode = src.DedupMode
	dst.OnSentSetLabel = src.OnSentSetLabel
	dst.OnSpawnStateID = src.OnSpawnStateID
	dst.OnPRStateID = src.OnPRStateID
	dst.OnMergedStateID = src.OnMergedStateID
	dst.BlockedLabelID = src.BlockedLabelID
	dst.CommentOnSpawn = src.CommentOnSpawn
	dst.CommentOnPR = src.CommentOnPR
	dst.CommentOnMerged = src.CommentOnMerged
	dst.CommentOnBlocked = src.CommentOnBlocked
	dst.PRRequiresChecks = src.PRRequiresChecks
	dst.RequirePlan = src.RequirePlan
	dst.AutoPRComments = src.AutoPRComments
	dst.Review = src.Review
	// Assign unconditionally: an empty src.Repo must be able to CLEAR an existing
	// value, not silently leave the old one in place.
	dst.Repo = src.Repo
}

// renameProject asks the daemon to change a project's ID, migrating the runtime
// state keyed by it. It is synchronous — the field save that follows must build
// on the renamed config, and a rename is a rare, deliberate action, not
// something worth a message round-trip through the update loop for.
//
// It REQUIRES a running daemon. The rest of the TUI works with the daemon down
// (it renders from its own config), but a rename cannot: only the daemon knows
// whether a session still holds the old name, and writing sessions.json behind
// its back would have it overwrite us on the next observer pass.
func (f *formModel) renameProject(from, to string) error {
	args, err := json.Marshal(protocol.RenameProjectArgs{From: from, To: to})
	if err != nil {
		return err
	}
	resp, err := requestFn(protocol.Request{Cmd: "renameProject", Args: args})
	if err != nil {
		if errors.Is(err, errDaemonDown) {
			return fmt.Errorf("cannot rename %q while the daemon is down — start it (^r) and retry", from)
		}
		return err
	}
	if !resp.OK {
		msg := resp.Error
		if msg == "" {
			msg = "daemon refused the rename"
		}
		// The blocker list is the actionable half of a refusal: name the sessions
		// the human has to finish, not just the count in the error string.
		var data protocol.RenameProjectData
		if len(resp.Data) > 0 && json.Unmarshal(resp.Data, &data) == nil && len(data.Blockers) > 0 {
			msg += "\n  live: " + strings.Join(data.Blockers, ", ")
		}
		return errors.New(msg)
	}
	return nil
}

// addErr records a validation failure against the tab whose field produced it,
// so tabStrip can flag a tab the user is not currently looking at.
func (f *formModel) addErr(tab formTab, msg string) {
	f.errs = append(f.errs, msg)
	if f.errTabs == nil {
		f.errTabs = map[formTab]bool{}
	}
	f.errTabs[tab] = true
}

func (f *formModel) save() (tea.Cmd, formEvent) {
	f.errs, f.errTabs = nil, nil
	p := f.poll
	// Canonicalize the ID here rather than while typing (SlugTyping deliberately
	// leaves the edges alone so a hyphen can be entered at all) — but only when
	// this form actually produced it. Slugging an untouched legacy name would
	// turn an ordinary save into a rename.
	if f.isNew || f.idEdited {
		p.Name = config.Slug(p.Name)
	} else {
		p.Name = strings.TrimSpace(p.Name)
	}
	p.Label = strings.TrimSpace(p.Label)
	// A label identical to the ID carries no information — drop it so the file
	// stays free of redundant keys and DisplayName's fallback does the work.
	if p.Label == p.Name {
		p.Label = ""
	}
	p.Path = strings.TrimSpace(p.Path)
	p.Repo = strings.TrimSpace(p.Repo) // format checked by nc.Validate below
	p.DefaultBranch = strings.TrimSpace(p.DefaultBranch)
	p.BranchPrefix = strings.TrimSpace(p.BranchPrefix)
	p.Symlinks = trimDropEmpty(f.symlinks)
	p.PostCreate = trimDropEmpty(f.postCreate)
	p.DevCommands = trimDropEmpty(f.devCommands)
	p.PreRemove = trimDropEmpty(f.preRemove)
	// Labels only mean anything on a member (Validate rejects them elsewhere),
	// so leaving a stack drops them with it.
	p.Labels = nil
	if p.InStack() {
		p.Labels = trimDropEmpty(f.appLabels)
	} else {
		// A member opened without seeded poll enums that now leaves its stack
		// polls on its own again; fill what Validate requires (fill-only).
		seedPollDefaults(&p)
	}
	p.PortRange = strings.TrimSpace(p.PortRange) // shape checked by nc.Validate below
	p.PortsPerSession = 0
	if f.portsBuf != "" {
		n, err := strconv.Atoi(f.portsBuf)
		if err != nil || n <= 0 {
			f.addErr(tabRepo, "ports_per_session must be a positive integer")
		} else {
			p.PortsPerSession = n
		}
	}
	p.Env = parseEnvLines(f.env)
	p.ConcurrencyCap = 0
	if f.capBuf != "" {
		n, err := strconv.Atoi(f.capBuf)
		if err != nil || n <= 0 {
			f.addErr(tabRepo, "concurrency_cap must be a positive integer")
		} else {
			p.ConcurrencyCap = n
		}
	}

	// The form edits one [[project]]: the one it opened on (origName), or a new
	// entry keyed by the typed ID.
	target := f.origName
	if f.isNew {
		target = p.Name
	}
	if target == "" {
		f.addErr(tabRepo, "id is required — a label like \"Nori App\" becomes the id \"nori-app\"")
	}
	if p.Path == "" && !p.IsStack() {
		f.addErr(tabRepo, "path is required — the local repository this project's worktrees fork from")
	}

	if len(f.errs) > 0 {
		return nil, formNone
	}

	// An ID change is a RENAME, and renaming is the daemon's job: the name keys
	// worktree dirs, tmux session names and the seen file, so migrating it needs
	// the authoritative session store. Do it before the field save below, which
	// then targets the new name like any ordinary edit.
	if !f.isNew && p.Name != f.origName {
		if err := f.renameProject(f.origName, p.Name); err != nil {
			f.errs = append(f.errs, strings.Split(err.Error(), "\n")...)
			return nil, formNone
		}
		f.origName = p.Name
		target = p.Name
	}

	// Rebase on the on-disk config: the daemon (enable/disable) or another
	// TUI action may have persisted changes since this form opened; building
	// on the stale snapshot would silently revert them.
	base := f.cfg
	path, pathErr := config.DefaultPath()
	if pathErr == nil {
		if fresh, err := config.Load(path); err == nil {
			base = fresh
		}
	}
	nc := *base
	nc.Projects = slices.Clone(base.Projects)
	idx := -1
	for i := range nc.Projects {
		if nc.Projects[i].Name == target {
			idx = i
			break
		}
	}
	switch {
	case idx >= 0:
		applyProject(&nc.Projects[idx], p)
	case f.isNew && target != "":
		// The form CREATES the project when it opened on nothing — it carries
		// every field a [[project]] needs, so there is no prior entry to attach
		// to. Editing an existing one can still miss (renamed on disk behind us).
		np := config.Project{Name: target}
		applyProject(&np, p)
		nc.Projects = append(nc.Projects, np)
	case target != "":
		f.errs = append(f.errs, fmt.Sprintf("project %q not found", target))
	}
	// A fresh config has no global cap; default it so the first save works.
	if nc.Defaults.GlobalCap <= 0 {
		nc.Defaults.GlobalCap = 4
	}
	if err := nc.Validate(); err != nil {
		f.errs = append(f.errs, strings.Split(err.Error(), "\n")...)
	}
	if len(f.errs) > 0 {
		return nil, formNone
	}

	err := pathErr
	if err == nil {
		err = nc.Save(path)
	}
	if err != nil {
		f.errs = append(f.errs, "save failed: "+err.Error())
		return nil, formNone
	}
	return nil, formSaved
}

// openProjectForm opens the project form for the current selection: the focused
// rail project, or the selected session's project.
func (m *rootModel) openProjectForm() (tea.Model, tea.Cmd) {
	name := ""
	if m.focus == focusPolls {
		if p := m.selectedRailProject(); p != nil {
			name = p.Name
		}
	} else if sel := m.sessions.selected(); sel != nil {
		name = sel.Project
	}
	if name == "" {
		m.sessions.flash, m.sessions.flashGood = "no project to edit here", false
		return m, nil
	}
	pr := m.cfg.ProjectByName(name)
	if pr == nil {
		m.sessions.flash, m.sessions.flashGood = "project "+name+" not found in config", false
		return m, nil
	}
	f, cmd := newFormModel(m.cfg, pr)
	m.form = f
	return m, cmd
}

// ---- view ----

// tabStrip renders the tab bar, marking the active tab and flagging any tab
// carrying a validation error so a problem on a hidden tab is still visible.
func (f *formModel) tabStrip() string {
	var parts []string
	for _, t := range formTabs {
		if !slices.Contains(f.visibleTabs(), t.tab) {
			continue
		}
		label := " " + t.title + " "
		// A "!" suffix, not colour alone: save can fail on a field that lives on a
		// tab the user is not looking at, and without this the error list named a
		// field with no clue where to find it.
		if f.errTabs[t.tab] {
			label = " " + t.title + badText.Render("!") + " "
		}
		if t.tab == f.tab {
			parts = append(parts, selStyle.Render(label))
		} else {
			parts = append(parts, faintText.Render(label))
		}
	}
	return "  " + strings.Join(parts, faintText.Render("·"))
}

func (f *formModel) view(height int) string {
	if f.dirs != nil {
		return f.dirs.view(height)
	}
	if f.picker != nil {
		return f.picker.view(height)
	}
	title := "New project"
	if f.poll.IsStack() {
		title = "New stack"
	}
	if !f.isNew {
		// Title the form by what the human calls the project, keeping origName —
		// the identity the save targets — visible when it differs.
		title = "Project: " + f.poll.DisplayName()
		if f.poll.IsStack() {
			title = "Stack: " + f.poll.DisplayName()
		}
		if f.poll.DisplayName() != f.origName {
			title += " (" + f.origName + ")"
		}
	}
	var b strings.Builder
	b.WriteString(titleStyle.Render(title) + "\n\n")
	b.WriteString(f.tabStrip() + "\n\n")

	fields := f.fields()
	if f.cursor >= len(fields) {
		f.cursor = len(fields) - 1
	}
	if f.poll.InStack() {
		b.WriteString("  " + faintText.Render("Linear, agent and write-back settings come from stack "+f.stackLabel()) + "\n\n")
	}
	if f.needsTeam() {
		b.WriteString("  " + faintText.Render("pick a Linear team on the Filter tab first — labels and states are team-scoped") + "\n\n")
	}

	// Scroll window: the field list (with write-back) can exceed the modal's
	// inner height, and box() silently truncates any body past it — so keep the
	// focused field within a window that fits, mirroring the picker's scroller.
	win := height - 8
	if win < 6 {
		win = 6
	}
	start, end := 0, len(fields)
	if len(fields) > win {
		start = f.cursor - win/2
		if start < 0 {
			start = 0
		}
		if start > len(fields)-win {
			start = len(fields) - win
		}
		end = start + win
	}
	if start > 0 {
		b.WriteString(faintText.Render("  ↑ more") + "\n")
	}
	for i := start; i < end; i++ {
		fd := fields[i]
		marker := "  "
		if i == f.cursor {
			marker = "› "
		}
		val := f.display(fd)
		if f.inherits(fd) {
			// Ghost: the [defaults] value dimmed and tagged, so it reads as
			// "this is what applies" rather than "this is unset".
			val = faintText.Render(stripANSI(val)) + faintText.Render("  inherited")
		}
		line := marker + fmt.Sprintf("%-22s", f.label(fd)) + val
		if i == f.cursor {
			line = selStyle.Render(line)
		}
		b.WriteString(line + "\n")

		// The focused list field expands inline while open for line editing.
		if f.editing && i == f.cursor {
			if buf := f.lineBuf(fd); buf != nil {
				for j, e := range *buf {
					bullet := faintText.Render("· ")
					caret := ""
					if j == f.lineCur {
						bullet, caret = warnText.Render("▸ "), "_"
					}
					b.WriteString("      " + bullet + e + caret + "\n")
				}
			}
		}
	}
	if end < len(fields) {
		b.WriteString(faintText.Render("  ↓ more") + "\n")
	}

	if f.loading != "" {
		b.WriteString("\n" + faintText.Render(f.loading) + "\n")
	}
	if f.loadErr != "" {
		b.WriteString("\n" + badText.Render(f.loadErr) + "\n")
	}
	if h := fieldHelp(fields[f.cursor]); h != "" {
		b.WriteString("\n" + faintText.Render(h) + "\n")
	}
	if len(f.errs) > 0 {
		b.WriteString("\n")
		for _, e := range f.errs {
			b.WriteString(badText.Render("✗ "+e) + "\n")
		}
	}
	hint := "↑/↓ move · tab/shift-tab section · enter select/edit · ctrl-o inherit/override · r refresh linear · ctrl-s save · esc back"
	if f.editing {
		hint = "editing " + f.label(fields[f.cursor]) + " — ↑/↓ line · enter new line · esc done"
	}
	if f.confirmDiscard {
		// Replaces the key hint rather than sitting beside it, so the only thing
		// the footer offers while the prompt is up is the answer to the prompt.
		b.WriteString("\n" + warnText.Render("unsaved changes") + faintText.Render(" — ") +
			warnText.Render("y") + faintText.Render(" discard · ") +
			warnText.Render("n") + faintText.Render(" keep editing") + "\n")
		return b.String()
	}
	b.WriteString("\n" + faintText.Render(hint) + "\n")
	return b.String()
}

// fieldHelp returns a one-line description of the focused field, rendered
// faintly at the bottom of the form. Empty means no help line.
func fieldHelp(fd fieldID) string {
	switch fd {
	case fName:
		return "Unique name for this project — its config key, and the prefix of every session it spawns."
	case fPath:
		return "Local repository path — enter browses for it. Picking one fills the label, id, GitHub repo and default branch; worktrees fork from it."
	case fDefaultBranch:
		return "Base branch worktrees fork from, and the base the agent opens its PR against. enter lists the checkout's branches; you can also type one."
	case fBranchPrefix:
		return "Prefix for a session's branch (e.g. \"lola/\" yields lola/eng-42). Empty inherits [defaults].branch_prefix, then \"lola/\"."
	case fSandbox:
		return "Workspace for new sessions. Enter switches host / Docker. Goal mode requires Docker; existing sessions keep their workspace."
	case fSandboxImage:
		return "Container image with the project toolchain and coding agent. Empty uses [sandbox].image, else lola's sandbox image (" + config.DefaultSandboxImage() + ")."
	case fGoalMode:
		return "Make goals available for this project or stack. Requires Docker. Linear tracking is optional. Each goal still needs a reviewed plan, limits and execution authorization; draft PRs require human merge."
	case fAgent:
		return "Coding agent this project's sessions spawn; empty inherits [defaults].agent. enter cycles."
	case fSymlinks:
		return "One relative path per line, linked from main into each worktree (e.g. .env). Do NOT symlink vendor/ — it breaks PHP autoload; use post-create instead."
	case fPostCreate:
		return "One command per line, run in a fresh worktree before the agent (e.g. composer install)."
	case fDevCommands:
		return "One long-running dev command per line (e.g. composer dev), each in its own tab. Without a port range only ONE session per project runs them; with one, every session can, on its own $LOLA_PORT."
	case fPortRange:
		return "Ports to lease from, e.g. 4100-4999. Each session gets its own block as LOLA_PORT / LOLA_PORT_1..N, and dev commands may then run in several sessions at once. Empty = single-active."
	case fPortsPerSession:
		return "Ports in each session's block (LOLA_PORT_1..N). Empty = 1."
	case fPreRemove:
		return "One command per line, run in the worktree before lola removes it (merge cleanup, kill) — e.g. drop the $LOLA_DB_NAME database. Bounded; failures are logged, never fatal."
	case fEnv:
		return "One KEY=value per line, exported into the session and post-create commands."
	case fStack:
		return "The stack this repository belongs to. A member is checked out beside the stack's other apps in one session; the stack owns the Linear filter, agent and write-back."
	case fAppLabels:
		return "Members are checked out only for issues carrying one of these labels; empty = every issue. One per line: a label name, \"group/name\" or UUID."
	case fMembers:
		return "The repositories this stack checks out (with the labels that select each). A project joins a stack from its own form."
	case fEnabled:
		return "enter toggles · off pauses pickup for this project without discarding its filter."
	case fTeam:
		return "Choose a Linear team to browse its issues. Enable polling separately for automatic pickup."
	case fProject:
		return "Optional Linear project scope; (none) matches any project."
	case fCycleMode:
		return "none = ignore cycles; active = the team's current cycle; pinned = a fixed cycle."
	case fCycle:
		return "The specific cycle to match when cycle mode is pinned."
	case fStates:
		return "Workflow states an issue must be in to be picked up."
	case fLabels:
		return "Trigger labels — issues carrying these (per match mode) are picked up."
	case fMatchMode:
		return "any = issue has at least one trigger label; all = has every one."
	case fAssignee:
		return "Whose issues to pick up: anyone, you (viewer), or a specific user."
	case fAssigneeUser:
		return "The specific Linear user whose issues to pick up."
	case fRepo:
		return "GitHub owner/name for PR checks. Auto-detected from the checkout (upstream, else origin) once Path is set — verify it if this is a fork. Empty disables PR checks."
	case fCap:
		return "Max concurrent agent sessions this project may occupy."
	case fDedup:
		return "label = flip a Linear label after spawn (visible, reconcile-driven); seen = local seen-file only."
	case fSetLabel:
		return "Label ADDED after a successful spawn to mark the issue as picked up. Lola removes the trigger label(s) automatically. Must not be a trigger label."
	case fOnSpawnState:
		return "Workflow state the issue moves to when the agent starts (e.g. In Progress). (none) = no move."
	case fCommentOnSpawn:
		return "enter toggles · also post a short comment on the issue when the agent starts."
	case fOnPRState:
		return "Workflow state when the agent's PR is ready (e.g. In Review). (none) = no move."
	case fRequirePlan:
		return "enter toggles · on = the agent submits a plan (lola plan-gate submit) and may edit files only after a human approves it. ctrl-o inherits [defaults].require_plan."
	case fPRRequiresChecks:
		return "enter toggles · on = wait for a valid PR (open, not draft, all CI/CodeRabbit checks green); off = flip the moment the PR opens."
	case fCommentOnPR:
		return "enter toggles · also comment the PR link on the issue."
	case fOnMergedState:
		return "Workflow state when the PR merges (e.g. Done). (none) = no move."
	case fCommentOnMerged:
		return "enter toggles · also comment when the PR merges."
	case fBlockedLabel:
		return "Label added when the agent is blocked and needs a human (CI retries exhausted). (none) = no label."
	case fCommentOnBlocked:
		return "enter toggles · also comment the block reason when the agent is blocked."
	case fAutoPRComments:
		return "Automatically verify PR comments, push fixes and resolve addressed threads when the agent is idle. ctrl+o restores the global default."
	case fReview:
		return "Which review providers run for this project's sessions. Empty inherits [defaults].review; override to none to disable review here. Pick from the enabled catalog."
	case fSave:
		return ""
	}
	return ""
}

func (f *formModel) label(fd fieldID) string {
	switch fd {
	case fLabel:
		return "Label"
	case fName:
		return "ID"
	case fPath:
		return "Path"
	case fDefaultBranch:
		return "Default branch"
	case fBranchPrefix:
		return "Branch prefix"
	case fSandbox:
		return "Workspace isolation"
	case fSandboxImage:
		return "Container image"
	case fGoalMode:
		return "Autonomous goals"
	case fAgent:
		return "Agent"
	case fSymlinks:
		return "Symlinks"
	case fPostCreate:
		return "Post-create"
	case fDevCommands:
		return "Dev commands"
	case fPortRange:
		return "Port range"
	case fPortsPerSession:
		return "Ports per session"
	case fPreRemove:
		return "Pre-remove"
	case fEnv:
		return "Env (KEY=value)"
	case fStack:
		return "Stack"
	case fAppLabels:
		return "Included for"
	case fMembers:
		return "Members"
	case fEnabled:
		return "Polling enabled"
	case fTeam:
		return "Team"
	case fProject:
		return "Project"
	case fCycleMode:
		return "Cycle mode"
	case fCycle:
		return "Pinned cycle"
	case fStates:
		return "Workflow states"
	case fLabels:
		return "Trigger labels"
	case fMatchMode:
		return "Label match mode"
	case fAssignee:
		return "Assignee"
	case fAssigneeUser:
		return "Assigned user"
	case fRepo:
		return "GitHub repo"
	case fCap:
		return "Concurrency cap"
	case fDedup:
		return "Dedup mode"
	case fSetLabel:
		return "on_sent set label"
	case fOnSpawnState:
		return "On start → state"
	case fCommentOnSpawn:
		return "  comment on start"
	case fOnPRState:
		return "On PR → state"
	case fRequirePlan:
		return "Require plan"
	case fPRRequiresChecks:
		return "  require checks"
	case fCommentOnPR:
		return "  comment on PR"
	case fOnMergedState:
		return "On merged → state"
	case fCommentOnMerged:
		return "  comment on merged"
	case fBlockedLabel:
		return "On blocked → label"
	case fCommentOnBlocked:
		return "  comment on blocked"
	case fAutoPRComments:
		return "Auto PR comments"
	case fReview:
		return "Review providers"
	case fSave:
		return ""
	}
	return ""
}

// boolDisplay renders a write-back toggle: "on" bright, "off" faint.
func boolDisplay(b bool) string {
	if b {
		return "on"
	}
	return faintText.Render("off")
}

// stateNameOrNone renders a write-back state cell: the state name, or a faint
// "(none)" when the transition is unset.
func (f *formModel) stateNameOrNone(id string) string {
	if id == "" {
		return faintText.Render("(none)")
	}
	return f.stateName(id)
}

func (f *formModel) display(fd fieldID) string {
	sel := "(select)"
	switch fd {
	case fLabel:
		if strings.TrimSpace(f.poll.Label) == "" {
			// An unset label falls back to the ID everywhere, so show that rather
			// than an empty cell — it is what the UIs will actually display.
			if f.poll.Name != "" {
				return faintText.Render("(" + f.poll.Name + ")")
			}
			return faintText.Render("(type a name — e.g. Nori App)")
		}
		return f.poll.Label
	case fName:
		if f.poll.Name == "" {
			return faintText.Render("(derived from the label)")
		}
		// The ID is a path segment and a tmux name prefix, so say what it costs
		// to change once sessions exist rather than letting the save fail cold.
		if !f.isNew && f.poll.Name != f.origName {
			return f.poll.Name + faintText.Render("  (rename — needs no live sessions)")
		}
		return f.poll.Name
	case fPath:
		if f.poll.Path == "" {
			return faintText.Render("(enter to browse — or type /path/to/repo)")
		}
		// A path that is NOT a checkout is worth saying out loud here: every
		// worktree this project spawns forks from it, so the spawn would fail
		// later for a reason the form knew about now.
		if f.inspectedFor == strings.TrimSpace(f.poll.Path) && !f.inspected.IsRepo {
			return f.poll.Path + warnText.Render("  not a git checkout")
		}
		return f.poll.Path
	case fDefaultBranch:
		if f.poll.DefaultBranch == "" {
			return faintText.Render("(" + config.DefaultBranchName + ")")
		}
		return f.poll.DefaultBranch
	case fBranchPrefix:
		if f.poll.BranchPrefix == "" {
			return faintText.Render("(inherits " + f.cfg.BranchPrefixForProject(f.origName) + ")")
		}
		return f.poll.BranchPrefix
	case fSandbox:
		if f.poll.Sandbox == "docker" {
			return "Docker workspace"
		}
		return "Host workspace"
	case fSandboxImage:
		if f.poll.SandboxImage == "" {
			return faintText.Render("(configured default image)")
		}
		return f.poll.SandboxImage
	case fGoalMode:
		return boolDisplay(f.poll.GoalMode)
	case fAgent:
		if f.poll.Agent == "" {
			return faintText.Render("(inherits " + f.cfg.AgentForProject(f.origName) + ")")
		}
		return f.poll.Agent
	case fPortRange:
		if f.poll.PortRange == "" {
			return faintText.Render("(none — one active dev session per project)")
		}
		return f.poll.PortRange
	case fPortsPerSession:
		if f.portsBuf == "" {
			return faintText.Render("(default: 1)")
		}
		return f.portsBuf
	case fStack:
		if f.poll.Stack == "" {
			return faintText.Render("(none — enter to join a stack)")
		}
		return f.stackLabel()
	case fAppLabels:
		if ls := trimDropEmpty(f.appLabels); len(ls) > 0 {
			return strings.Join(ls, ", ")
		}
		return faintText.Render("(every issue — enter to restrict)")
	case fMembers:
		return f.membersDisplay()
	case fSymlinks, fPostCreate, fDevCommands, fPreRemove, fEnv:
		if buf := f.lineBuf(fd); buf != nil {
			n := len(trimDropEmpty(*buf))
			if n == 0 {
				return faintText.Render("(none — enter to add)")
			}
			return fmt.Sprintf("%d entr%s — enter to edit", n, plural(n))
		}
		return ""
	case fEnabled:
		return boolDisplay(f.poll.Enabled)
	case fTeam:
		if f.poll.TeamID == "" {
			return sel
		}
		teams := f.teams
		if f.meta != nil {
			teams = f.meta.Teams
		}
		for _, t := range teams {
			if t.ID == f.poll.TeamID {
				return t.Key + " — " + t.Name
			}
		}
		return shortID(f.poll.TeamID)
	case fProject:
		if f.poll.ProjectID == "" {
			return "(none)"
		}
		if f.meta != nil {
			for _, p := range f.meta.Projects {
				if p.ID == f.poll.ProjectID {
					return p.Name
				}
			}
		}
		return shortID(f.poll.ProjectID)
	case fCycleMode:
		return f.poll.CycleMode
	case fCycle:
		if f.poll.CycleID == "" {
			return sel
		}
		if f.meta != nil {
			for _, c := range f.meta.Cycles {
				if c.ID == f.poll.CycleID {
					return fmt.Sprintf("#%d %s", c.Number, c.Name)
				}
			}
		}
		return shortID(f.poll.CycleID)
	case fStates:
		return f.joinNames(f.poll.StateIDs, f.stateName)
	case fLabels:
		return f.joinNames(f.poll.MatchLabels, f.labelName)
	case fMatchMode:
		return f.poll.MatchMode
	case fAssignee:
		return f.poll.AssigneeMode
	case fAssigneeUser:
		if f.poll.AssigneeUserID == "" {
			return sel
		}
		if f.meta != nil {
			for _, u := range f.meta.Members {
				if u.ID == f.poll.AssigneeUserID {
					return u.Name
				}
			}
		}
		return shortID(f.poll.AssigneeUserID)
	case fRepo:
		if f.poll.Repo == "" {
			// The daemon owns the fallback: PR checks use the [[project]]
			// repo when this is empty (dispatch/observer/reconcile).
			return faintText.Render("(owner/name — empty falls back to the [[project]] repo)")
		}
		if f.repoAuto {
			// Say where it came from: in a FORK the detected remote may not be
			// the repo the PRs land in, and that is worth noticing.
			return f.poll.Repo + faintText.Render("  detected")
		}
		return f.poll.Repo
	case fCap:
		if f.capBuf == "" {
			return faintText.Render(fmt.Sprintf("(default: %d)", f.cfg.Defaults.ConcurrencyCap))
		}
		return f.capBuf
	case fDedup:
		return f.poll.DedupMode
	case fSetLabel:
		if f.poll.OnSentSetLabel == "" {
			return sel
		}
		return f.labelName(f.poll.OnSentSetLabel)
	case fOnSpawnState:
		return f.stateNameOrNone(f.poll.OnSpawnStateID)
	case fOnPRState:
		return f.stateNameOrNone(f.poll.OnPRStateID)
	case fOnMergedState:
		return f.stateNameOrNone(f.poll.OnMergedStateID)
	case fBlockedLabel:
		if f.poll.BlockedLabelID == "" {
			return faintText.Render("(none)")
		}
		return f.labelName(f.poll.BlockedLabelID)
	case fPRRequiresChecks:
		return boolDisplay(f.poll.PRRequiresChecks)
	case fRequirePlan:
		return boolDisplay(f.poll.RequirePlan)
	case fCommentOnSpawn:
		return boolDisplay(f.poll.CommentOnSpawn)
	case fCommentOnPR:
		return boolDisplay(f.poll.CommentOnPR)
	case fCommentOnMerged:
		return boolDisplay(f.poll.CommentOnMerged)
	case fCommentOnBlocked:
		return boolDisplay(f.poll.CommentOnBlocked)
	case fAutoPRComments:
		return boolDisplay(f.poll.AutoPRComments)
	case fReview:
		kinds := f.poll.ReviewKindStrings()
		if len(kinds) == 0 {
			return faintText.Render("(none)")
		}
		return strings.Join(kinds, ", ")
	case fSave:
		return "[ Save ]"
	}
	return ""
}

// withSelectedExtras appends every selected id the option list does not carry,
// so the picker can neither hide it nor — since applyPick rebuilds the
// selection from the options — silently drop it on confirm. A workspace label
// resolves to its name via name (the workspace-label cache); anything name can
// only render as a short id is one Linear no longer knows (deleted, or an org
// label moved to team level, which mints a new id), and says so.
func (f *formModel) withSelectedExtras(opts []pickOpt, selected []string, name func(string) string) []pickOpt {
	for _, id := range selected {
		if id == "" || slices.ContainsFunc(opts, func(o pickOpt) bool { return o.id == id }) {
			continue
		}
		label := name(id)
		if label == shortID(id) {
			label = "unknown " + label + " — no longer in Linear, untick to remove"
		}
		opts = append(opts, pickOpt{id, label})
	}
	return opts
}

func (f *formModel) joinNames(ids []string, name func(string) string) string {
	if len(ids) == 0 {
		return "(none)"
	}
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = name(id)
	}
	return strings.Join(parts, ", ")
}

func (f *formModel) stateName(id string) string {
	if f.meta != nil {
		for _, s := range f.meta.States {
			if s.ID == id {
				return s.Name
			}
		}
	}
	return shortID(id)
}

func (f *formModel) labelName(id string) string {
	if f.meta != nil {
		for _, l := range f.meta.Labels {
			if l.ID == id {
				return labelDisplay(l)
			}
		}
	}
	// A label INHERITED from [defaults] is a workspace label, which is not in
	// this team's metadata — fall back to the workspace-label cache so it reads
	// as a name here too rather than as a bare id.
	if ls, err := loadWorkspaceLabelCache(); err == nil {
		for _, l := range ls {
			if l.ID == id {
				return labelDisplay(l)
			}
		}
	}
	return shortID(id)
}

func (p *picker) view(height int) string {
	var b strings.Builder
	b.WriteString(titleStyle.Render(p.title) + "\n\n")

	// Simple scroll window so long option lists fit the screen.
	win := height - 6
	if win < 5 {
		win = 5
	}
	start := 0
	if len(p.opts) > win {
		start = p.cursor - win/2
		if start < 0 {
			start = 0
		}
		if start > len(p.opts)-win {
			start = len(p.opts) - win
		}
	}
	end := start + win
	if end > len(p.opts) {
		end = len(p.opts)
	}
	if start > 0 {
		b.WriteString(faintText.Render("  ↑ more") + "\n")
	}
	for i := start; i < end; i++ {
		o := p.opts[i]
		marker := "  "
		if i == p.cursor {
			marker = "› "
		}
		check := ""
		if p.multi {
			check = "[ ] "
			if p.sel[o.id] {
				check = "[x] "
			}
		} else if p.sel[o.id] {
			check = "• "
		}
		line := marker + check + o.label
		if i == p.cursor {
			line = selStyle.Render(line)
		}
		b.WriteString(line + "\n")
	}
	if end < len(p.opts) {
		b.WriteString(faintText.Render("  ↓ more") + "\n")
	}

	help := "↑/↓ move · enter select · esc cancel"
	if p.multi {
		help = "↑/↓ move · space toggle · enter confirm · esc cancel"
	}
	b.WriteString("\n" + faintText.Render(help) + "\n")
	return b.String()
}

// stackLabel is the display name of the stack this member belongs to, or its
// raw name when the config holds no such stack (Validate names that error).
func (f *formModel) stackLabel() string {
	if st := f.cfg.StackFor(&f.poll); st != nil {
		return st.DisplayName()
	}
	return f.poll.Stack
}

// membersDisplay lists a stack's members as "web (apps/web) · api (every
// issue)", in member order. A new stack has none yet.
func (f *formModel) membersDisplay() string {
	name := f.origName
	if name == "" {
		name = f.poll.Name
	}
	ms := f.cfg.StackMembers(name)
	if len(ms) == 0 {
		return faintText.Render("(none yet — set Stack on a project's form to add it)")
	}
	parts := make([]string, len(ms))
	for i, m := range ms {
		sel := "every issue"
		if len(m.Labels) > 0 {
			sel = strings.Join(m.Labels, ", ")
		}
		parts[i] = m.DisplayName() + faintText.Render(" ("+sel+")")
	}
	return strings.Join(parts, faintText.Render(" · "))
}
