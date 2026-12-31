// Package work owns manager conversations and local tickets. The daemon is the
// sole writer. A committed image includes both the human decision and its
// execution intent, so recovery never infers authorization from a chat log.
package work

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/sushidev-team/lola/internal/research"
)

// Capabilities grant access to sources. Each report still opts in separately.
// A nil pointer on older managers retains just their per-report opt-ins.
type Capabilities struct {
	Web        bool `json:"web"`
	Dependabot bool `json:"dependabot"`
}

type Manager struct {
	TicketLabels    []string      `json:"ticketLabels,omitempty"`
	TicketRules     []TicketRule  `json:"ticketRules,omitempty"`
	Capabilities    *Capabilities `json:"capabilities,omitempty"`
	RoutineName     string        `json:"routineName,omitempty"`
	RoutineDisabled bool          `json:"routineDisabled,omitempty"`
	ReportDays      []int         `json:"reportDays,omitempty"` // Sunday = 0, like time.Weekday and JS Date.
	MonthDay        int           `json:"monthDay,omitempty"`
	Web             bool          `json:"web,omitempty"`
	LegacyPages     string        `json:"pages,omitempty"` // Previous fixed watches require explicit reconfiguration.
	Output          string        `json:"output,omitempty"`
	Destination     Destination   `json:"destination,omitzero"`
	AvatarBrief     string        `json:"avatarBrief,omitempty"`
	AvatarVariant   string        `json:"avatarVariant,omitempty"`
	Automations     []Automation  `json:"automations,omitempty"`
	WorkerUSD       float64       `json:"workerUSD,omitempty"`
	Scene           *AvatarScene  `json:"scene,omitempty"`
	AvatarStatus    string        `json:"avatarStatus,omitempty"`
	Avatar          int           `json:"avatar,omitempty"`
	AutoPlan        bool          `json:"autoPlan,omitempty"`
	Dependabot      bool          `json:"dependabot,omitempty"`
	OnCI            bool          `json:"onCI,omitempty"`
	OnAttention     bool          `json:"onAttention,omitempty"`
	DailyRuns       int           `json:"dailyRuns,omitempty"`
	WorkerCap       int           `json:"workerCap,omitempty"`
	// Daemon-owned counters. Editing settings cannot refill the budget.
	RunDay           string   `json:"runDay,omitempty"`
	RunsUsed         int      `json:"runsUsed,omitempty"`
	AttentionPending bool     `json:"attentionPending,omitempty"`
	Watch            bool     `json:"watch"`
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Instructions     string   `json:"instructions"`
	All              bool     `json:"all"`
	Projects         []string `json:"projects"`
	Exclude          []string `json:"exclude"`
	Paused           bool     `json:"paused"`
	Memory           string   `json:"memory"`
	Agent            string   `json:"agent"`
	Interval         int      `json:"interval"`
	ReportTimes      []string `json:"reportTimes,omitempty"`
	WeekdaysOnly     bool     `json:"weekdaysOnly,omitempty"`
	Routine          string   `json:"routine"`
	LastRun          string   `json:"lastRun"`
	Busy             bool     `json:"busy"`
	Rev              int      `json:"rev"`
}

type Ticket struct {
	ManualOnly bool     `json:"manualOnly,omitempty"` // daemon-owned, prevents rearming after revocation
	Delivery   string   `json:"delivery,omitempty"`   // daemon-written display only, never a grant
	RetryOnce  bool     `json:"retryOnce,omitempty"`
	Comparison bool     `json:"comparison,omitempty"`
	Winner     string   `json:"winner,omitempty"`
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Brief      string   `json:"brief"`
	Criteria   string   `json:"criteria"`
	Manager    string   `json:"manager"`
	Projects   []string `json:"projects"`
	Parent     string   `json:"parent"`
	After      []string `json:"after"`
	State      string   `json:"state"`
	Priority   int      `json:"priority"`
	Labels     []string `json:"labels"`
	Link       string   `json:"link"`
	Rev        int      `json:"rev"`
	Sessions   []string `json:"sessions"`
	Reason     string   `json:"reason"`
	Evidence   string   `json:"evidence"`
	Agent      string   `json:"agent"`
	Attempts   int      `json:"attempts"`
	Created    string   `json:"created"`
	Updated    string   `json:"updated"`
	Limit      int      `json:"limit"`
}

type Event struct {
	LaunchMode string             `json:"launchMode,omitempty"` // request at launch, never a delivery grant
	Findings   []research.Finding `json:"findings,omitempty"`
	ReportID   int                `json:"reportId,omitempty"`
	ReportOnly bool               `json:"reportOnly,omitempty"`
	ReportName string             `json:"reportName,omitempty"`
	ProposalID int                `json:"proposalId,omitempty"`
	Run        string             `json:"run,omitempty"`
	Outcome    string             `json:"outcome,omitempty"`
	Peer       string             `json:"peer,omitempty"`
	ID         int                `json:"id"`
	Manager    string             `json:"manager"`
	Ticket     string             `json:"ticket"`
	Kind       string             `json:"kind"`
	Text       string             `json:"text"`
	At         string             `json:"at"`
	Session    string             `json:"session"`
}

type Snapshot struct {
	Proposals []*Proposal `json:"proposals,omitempty"`
	Managers  []*Manager  `json:"managers"`
	Tickets   []*Ticket   `json:"tickets"`
	Events    []Event     `json:"events"`
	Version   int         `json:"version"`
}

type Source struct {
	Project, Files, Commit, Fingerprint string
}

type Turn struct {
	Preview                           string `json:",omitempty"` // manual rehearsal of the configured worker mode
	Web                               bool
	ReplyID                           int
	Pages                             string
	Output                            string
	Destination                       Destination
	Report                            string
	WithAlerts                        bool
	Sources                           [2]Source
	Manager, Ticket, Op, Text         string
	Rev, EventID, DraftRev, TicketRev int
	Started                           bool
}

type Attempt struct {
	Ticket, Session, Branch, Project, Agent, Base, Started, Result string
}

type Project struct {
	ID, Stack, Fingerprint, Agent, Base, Commit string
	IsStack                                     bool
}

type Image struct {
	Snapshot
	Schema      int
	Requests    map[string]string
	Queue       []Turn
	Attempts    []Attempt
	Grants      map[string]Project
	Deliveries  map[string]Delivery `json:",omitempty"`
	Observed    map[string]string
	Accepted    map[string]string
	LastEvent   int
	NextManager int
}

type Store struct {
	mu   sync.Mutex
	path string
	data *Image
	err  error
}

func Open(path string) (*Store, error) {
	x := &Image{Schema: 1, Snapshot: Snapshot{Managers: []*Manager{}, Tickets: []*Ticket{}, Events: []Event{}}, Requests: map[string]string{}, Grants: map[string]Project{}, Observed: map[string]string{}, Accepted: map[string]string{}}
	b, err := os.ReadFile(path)
	if err == nil {
		x = &Image{}
		if err = json.Unmarshal(b, x); err != nil {
			return nil, err
		}
		if x.Schema != 1 || x.Requests == nil || x.Grants == nil || x.Observed == nil || x.Accepted == nil || x.Managers == nil || x.Tickets == nil || x.Events == nil {
			return nil, errors.New("invalid or unsupported Work image")
		}
		for _, m := range x.Managers {
			if m == nil || m.ID == "" || m.Rev < 1 {
				return nil, errors.New("invalid manager")
			}
		}
		seen := map[int]bool{}
		for _, p := range x.Proposals {
			if p == nil || p.ID <= 0 || p.ID > x.LastEvent || seen[p.ID] || x.Manager(p.Manager) == nil || (p.IssueID == "") != (p.Review == "") {
				return nil, errors.New("invalid proposal")
			}
			seen[p.ID] = true
		}
		for j, t := range x.Tickets {
			if t == nil || t.ID != fmt.Sprintf("LOL-%d", j+1) || t.Rev < 1 || x.Manager(t.Manager) == nil {
				return nil, errors.New("invalid ticket")
			}
		}
		if err := x.validateGraph(); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return &Store{path: path, data: x}, nil
}

// View is immutable. Transactions work on a private copy and never mutate a
// previously returned snapshot. No external call may run in a transaction.
func (s *Store) View() *Image { s.mu.Lock(); defer s.mu.Unlock(); return s.data }

var Unchanged = errors.New("unchanged")

func (s *Store) Update(edit func(*Image) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	raw, err := json.Marshal(s.data)
	if err != nil {
		return err
	}
	var next Image
	if err = json.Unmarshal(raw, &next); err != nil {
		return err
	}
	if err = edit(&next); err != nil {
		return err
	}
	next.Version++
	dir := filepath.Dir(s.path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".work-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(&next)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Rename(file.Name(), s.path); err != nil {
		return err
	}
	// After rename even a failed directory sync is ambiguous. Stop this writer
	// until restart rather than allow an old in-memory image to overwrite it.
	d, err := os.Open(dir)
	if err == nil {
		err = d.Sync()
		d.Close()
	}
	if err != nil {
		s.err = fmt.Errorf("Work save uncertain, restart before continuing: %w", err)
		return s.err
	}
	s.data = &next
	return nil
}

func (x *Image) Manager(id string) *Manager {
	for _, m := range x.Managers {
		if m.ID == id {
			return m
		}
	}
	return nil
}
func (x *Image) Ticket(id string) *Ticket {
	for _, t := range x.Tickets {
		if t.ID == id {
			return t
		}
	}
	return nil
}
func (x *Image) Children(id string) []*Ticket {
	var out []*Ticket
	for _, t := range x.Tickets {
		if t.Parent == id {
			out = append(out, t)
		}
	}
	return out
}
func (x *Image) Root(t *Ticket) *Ticket {
	if t.Parent != "" {
		return x.Ticket(t.Parent)
	}
	return t
}
func (x *Image) Touch(t *Ticket, now time.Time) {
	t.Rev++
	t.Updated = stamp(now)
	if t.Parent == "" {
		return
	}
	if p := x.Ticket(t.Parent); p != nil {
		p.Rev++
		p.Updated = t.Updated
	}
}
func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
func (x *Image) Add(now time.Time, manager, ticket, kind, text, session string) {
	x.LastEvent++
	x.Events = append(x.Events, Event{ID: x.LastEvent, Manager: manager, Ticket: ticket, Kind: kind, Text: text, At: stamp(now), Session: session})
}

// Public constructs a separate phone value. Do not copy prompts, attachments,
// helper output, notes or arbitrary links onto the read tier.
func (x *Image) Public() Snapshot {
	out := Snapshot{Version: x.Version, Managers: []*Manager{}, Tickets: []*Ticket{}, Events: []Event{}}
	for _, m := range x.Managers {
		out.Managers = append(out.Managers, &Manager{ID: m.ID, Name: m.Name, Avatar: m.Avatar, All: m.All, Projects: m.Projects, Exclude: m.Exclude, Paused: m.Paused, Busy: m.Busy, Rev: m.Rev})
	}
	for _, t := range x.Tickets {
		out.Tickets = append(out.Tickets, &Ticket{ID: t.ID, Title: t.Title, Manager: t.Manager, Projects: t.Projects, Parent: t.Parent, After: t.After, State: t.State, Priority: t.Priority, Rev: t.Rev, Sessions: t.Sessions, Labels: []string{}, Created: t.Created, Updated: t.Updated, Attempts: t.Attempts, Limit: t.Limit})
	}
	for _, e := range x.Events[max(0, len(x.Events)-200):] {
		if e.Kind == "status" && e.Session != "" {
			e.LaunchMode = ""
			out.Events = append(out.Events, e)
		}
	}
	return out
}

func (m Manager) Allows(p Project) bool {
	if p.ID == "" || slices.Contains(m.Exclude, p.ID) || (p.Stack != "" && slices.Contains(m.Exclude, p.Stack)) {
		return false
	}
	return m.All || slices.Contains(m.Projects, p.ID) || (p.Stack != "" && slices.Contains(m.Projects, p.Stack))
}
