// Package sshstore is the record of what an agent-assisted ssh session did:
// connections, wheels, grants, blocks, elements, system events and the human's
// words, per session, under ~/.lola/state/ssh/<session>/. It is deliberately NOT
// in the session snapshot: an audit trail of thousands of commands does not
// belong in a file rewritten on every observer cycle.
//
// Files are 0600 in 0700 directories, written temp + rename. One mutex per store,
// never held across an exec. The store knows nothing about ssh or tmux. Callers
// mutate State inside Update, and the invariants that keep the timeline honest
// (Order fixed at creation, Seq moving on every change, the retention caps) live
// here so no caller can forget them.
package sshstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sushidev-team/lola/internal/gitguard"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/sshelement"
	"github.com/sushidev-team/lola/internal/sshterm"
)

// Retention caps. See docs/ssh-sessions.md section 5.
const (
	MaxBlocks      = 2000
	MaxEvents      = 1000
	MaxOutputBytes = 256 << 20
	// RetainAfterGone is how long a store outlives its session, as the audit trail
	// of what ran on a host.
	RetainAfterGone = 14 * 24 * time.Hour
	// MaxQueueBytes bounds the text waiting for the agent, so a human who keeps
	// talking to an agent that never reads cannot grow a state file without limit.
	MaxQueueBytes = 256 << 10
	// MaxHuman bounds a human's messages in one story. Prune takes the oldest delivered
	// or recalled first, and never one still waiting in the queue.
	MaxHuman = 2000
	// MaxSent bounds the record of what lola typed. An echo is matched within minutes of its
	// send, but a restart, an eviction or paging older history matches the whole log against
	// this again, so it has to reach back about as far as a long session's sends. A log record
	// older than this is hidden rather than guessed at.
	MaxSent = 256
)

// Conn is one connection as stored: the wire form, plus what only the daemon
// needs. Sock never reaches the agent, and on the wire only the id is used.
type Conn struct {
	protocol.SSHConnInfo

	// Sock is the control socket's path, set at the first go.
	Sock string `json:"sock,omitempty"`
	// Connection overrides are pinned to the master, including across reload/restart.
	Port         int    `json:"port,omitempty"`
	IdentityFile string `json:"identityFile,omitempty"`
	// DenyReason is the human's reason, returned to the agent.
	DenyReason string `json:"denyReason,omitempty"`
	// ConnectingSince times the connecting to authenticating label.
	ConnectingSince time.Time `json:"connectingSince,omitzero"`
	// LastUsed is the last moment anything was known to be using the master, which
	// is how a lost connection is told apart from an idle timeout.
	LastUsed time.Time `json:"lastUsed,omitzero"`
	// WheelMark is the tab's history size when the human took the wheel, the start
	// of a handback transcript. WheelMarkTab names which tab it was read from.
	WheelMark    int    `json:"wheelMark,omitempty"`
	WheelMarkTab string `json:"wheelMarkTab,omitempty"`
	// TermNonce is the secret in the shell's markers. Empty means no capture.
	TermNonce string `json:"termNonce,omitempty"`
	// AnswerEchoTab names a tab whose pane echoed an answer to a prompt, which only a fake
	// or a badly behaved prompt does. Its transcript is not offered at a handback.
	AnswerEchoTab string `json:"answerEchoTab,omitempty"`
	// TabN is the highest tab number this connection has used.
	TabN int `json:"tabN,omitempty"`
	// AuthNotified records that the authentication notification went out for this
	// connection attempt, so it fires once.
	AuthNotified bool `json:"authNotified,omitempty"`
}

// Terminal reports whether the connection can no longer change.
func (c *Conn) Terminal() bool {
	return c.State == protocol.SSHConnDenied || c.State == protocol.SSHConnClosed
}

// QueueEntry is one piece of text waiting for the agent: a human's words (Item
// names the timeline item) or one of lola's nudges (Item empty). Text is framed.
// Claimed means a send through the prompt is in flight, so the reply path must not
// also hand it over.
type QueueEntry struct {
	ID      int    `json:"id"`
	Item    string `json:"item,omitempty"`
	Text    string `json:"text"`
	Claimed bool   `json:"claimed,omitempty"`
	// Human marks an agentSay: Text is the human's words with no frame, because at the
	// prompt they go in exactly as written. The inbox hand-out wraps them instead.
	Human bool `json:"human,omitempty"`
	// Command marks a slash command. It is always delivered alone and only at the
	// prompt: joined to other text it would become arguments, and in an agent's tool
	// output it would mean nothing.
	Command bool `json:"command,omitempty"`
	// TaskHint marks the message carrying the session's task-board reminder.
	TaskHint bool `json:"taskHint,omitempty"`
}

// SentBatch remembers one thing lola typed, so the conversation view can tell lola's own
// send from a line someone typed in the terminal. Hash is over the normalized typed text.
type SentBatch struct {
	Hash  string    `json:"hash"`
	Items []string  `json:"items,omitempty"`
	At    time.Time `json:"at"`
}

// EndedInfo is what is left of a session once its record has gone: enough for the roster to
// list it and for its conversation to find the transcript. Segments and Slug are the only
// way back to that file, and neither is a path anything else handed over.
type EndedInfo struct {
	MergedHead string `json:"merged_head,omitempty"` // merged PR head, including squash merges
	AgentCWD   string `json:"agentCwd,omitempty"`
	protocol.EndedSession
	Isolation *EndedWorktreeIsolation `json:"worktree_isolation,omitempty"`
	PRURLs    []string                `json:"pr_urls,omitempty"` // all app PRs, for a later issue attempt's context
	Segments  []string                `json:"segments,omitempty"`
	Slug      string                  `json:"slug,omitempty"` // the transcript directory's name
}

// EndedWorktreeIsolation preserves the trusted metadata needed for a later
// dirty check. nil means old history with unknown isolation, not a host checkout.
// This is private history metadata, never part of the EndedSession wire view.
type EndedWorktreeIsolation struct {
	Sandbox string        `json:"sandbox,omitempty"`
	GitPin  *gitguard.Pin `json:"git_pin,omitempty"`
}

// State is everything a session's store holds. Exported for the JSON file and for
// Update's callback. A caller must only touch it inside Update or View.
type State struct {
	Session string `json:"session"`
	Seq     int64  `json:"seq"`
	Order   int64  `json:"order"`

	NextBlock   int `json:"nextBlock"`
	NextElement int `json:"nextElement"`
	NextEvent   int `json:"nextEvent"`
	NextHuman   int `json:"nextHuman"`
	NextQueue   int `json:"nextQueue"`

	Conns             []*Conn                     `json:"conns"`
	Items             []*protocol.SSHTimelineItem `json:"items"`
	Queue             []QueueEntry                `json:"queue,omitempty"`
	TaskHintDelivered bool                        `json:"taskHintDelivered,omitempty"`

	// TalkConn is the tab the human last spoke to the agent from. With two tabs on one
	// host it decides which one the agent's next command goes to, and the agent never
	// has to name a tab.
	TalkConn string `json:"talkConn,omitempty"`

	// WidgetReports remembers what the agent was told about each widget, by element id,
	// so a reload or a restart of the app does not tell it again.
	WidgetReports map[string]WidgetReport `json:"widgetReports,omitempty"`

	// OutputBytes counts stored output, for the per-session cap.
	OutputBytes int64 `json:"outputBytes,omitempty"`

	// Sent is what lola typed lately, oldest first and capped at MaxSent.
	Sent []SentBatch `json:"sent,omitempty"`
	// Ended is set when the session's record goes, and cleared when the id starts again.
	Ended *EndedInfo `json:"ended,omitempty"`
}

// WidgetReport holds a fingerprint and never the page's words, which go to the agent and
// nowhere else.
type WidgetReport struct {
	Revision int    `json:"revision"`
	Mark     string `json:"mark"`
	// Page fingerprints the HTML the budget below counts for, and Since and Sent are that
	// budget: how many lines this page has cost since when.
	Page  string    `json:"page,omitempty"`
	Since time.Time `json:"since,omitzero"`
	Sent  int       `json:"sent,omitempty"`
}

// Store is one session's record.
type Store struct {
	mu   sync.RWMutex
	dir  string
	st   State
	dirt bool

	// notify is read under mu and called after mu is released (SetNotify).
	notify func()
}

// SetNotify sets fn, called AFTER the lock is released whenever Update
// committed (persisted or not) or Volatile's fn returned true. nil clears it.
// fn may call View; it must not block.
func (s *Store) SetNotify(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notify = fn
}

func statePath(dir string) string { return filepath.Join(dir, "state.json") }

// ValidSession refuses a session id that could not be a single path segment. The
// id comes from a request, so it never reaches a path unchecked.
func ValidSession(id string) bool {
	return id != "" && id != "." && id != ".." && filepath.Base(id) == id && !strings.ContainsAny(id, `/\`) && !strings.HasPrefix(id, ".")
}

// Root is the directory holding every session's store.
func Root(home string) string { return filepath.Join(home, "state", "ssh") }

// Open loads a session's store, creating its directory when create is set. It
// returns nil, nil when the store does not exist and create is false.
func Open(home, session string, create bool, logf func(string, ...any)) (*Store, error) {
	if !ValidSession(session) {
		return nil, fmt.Errorf("session id %q is not valid", session)
	}
	if logf == nil {
		logf = func(string, ...any) {}
	}
	dir := filepath.Join(Root(home), session)
	s := &Store{dir: dir, st: State{Session: session}}
	raw, err := os.ReadFile(statePath(dir))
	switch {
	case err == nil:
		var st State
		if jerr := json.Unmarshal(raw, &st); jerr != nil {
			// Never overwrite a record that cannot be read: it is the audit trail.
			// Set it aside and start clean so the feature still works.
			aside := statePath(dir) + ".corrupt-" + strconv.FormatInt(time.Now().Unix(), 10)
			_ = os.Rename(statePath(dir), aside)
			logf("ssh store %s: unreadable state set aside as %s: %v", session, aside, jerr)
			return s, nil
		}
		st.Session = session
		s.st = st
		return s, nil
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	}
	if !create {
		if _, serr := os.Stat(dir); serr != nil {
			return nil, nil
		}
		return s, nil
	}
	if err := os.MkdirAll(filepath.Join(dir, "out"), 0o700); err != nil {
		return nil, err
	}
	return s, nil
}

// Update runs fn under the lock, then persists. fn must not mutate before
// returning an error. A persist failure is returned, the change stays in memory,
// and the caller decides what an unrecorded fact means.
func (s *Store) Update(fn func(*State) error) error {
	notify, err := s.updateLocked(fn)
	if notify != nil {
		notify()
	}
	return err
}

// updateLocked is Update's locked half. The deferred unlock keeps a panicking
// fn from leaving the store locked; notify is returned, never called here.
func (s *Store) updateLocked(fn func(*State) error) (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := fn(&s.st); err != nil {
		return nil, err
	}
	return s.notify, s.persistLocked()
}

// Volatile runs fn under the lock without persisting: the once-a-second progress
// of a running block. The next Update carries it to disk. fn reports whether it
// changed anything.
func (s *Store) Volatile(fn func(*State) bool) {
	if notify := s.volatileLocked(fn); notify != nil {
		notify()
	}
}

// volatileLocked is Volatile's locked half, shaped like updateLocked.
func (s *Store) volatileLocked(fn func(*State) bool) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !fn(&s.st) {
		return nil
	}
	s.dirt = true
	return s.notify
}

// View runs fn under the read lock.
func (s *Store) View(fn func(*State)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(&s.st)
}

// Flush persists volatile changes.
func (s *Store) Flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dirt {
		return nil
	}
	return s.persistLocked()
}

func (s *Store) persistLocked() error {
	raw, err := json.Marshal(&s.st)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(s.dir, "out"), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), statePath(s.dir)); err != nil {
		return err
	}
	s.dirt = false
	return nil
}

// Dir is the store's directory.
func (s *Store) Dir() string { return s.dir }

// --- State helpers. All of these assume the caller holds the lock via Update,
// Volatile or View.

// Conn finds a connection, nil when there is none.
func (st *State) Conn(id string) *Conn {
	for _, c := range st.Conns {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// ConnForHost is the connection a command on host would use: the tab the human last
// spoke from when it is on this host, else the newest one that is not closed. A closed
// connection is not a standing answer, so a host whose connections have all closed has
// none. nil when there is none.
func (st *State) ConnForHost(host string) *Conn {
	if c := st.Conn(st.TalkConn); c != nil && c.Host == host && !c.Terminal() {
		return c
	}
	for _, c := range slices.Backward(st.Conns) {
		if c.Host == host && c.State != protocol.SSHConnClosed {
			return c
		}
	}
	return nil
}

// SharesMaster reports whether another live connection runs on c's master. Such a master
// is not c's to close, whoever opened it.
func (st *State) SharesMaster(c *Conn) bool {
	if c.Sock == "" {
		return false
	}
	for _, o := range st.Conns {
		if o.ID != c.ID && o.Sock == c.Sock && sshMasterInUse(o) {
			return true
		}
	}
	return false
}

func sshMasterInUse(c *Conn) bool {
	switch c.State {
	case protocol.SSHConnConnecting, protocol.SSHConnAuthenticating, protocol.SSHConnConnected:
		return true
	}
	return false
}

// MasterFor finds a running connection with the same destination, whose login a new tab
// can reuse. The caller still asks ssh whether that master answers.
func (st *State) MasterFor(self, alias, user string, port int, identity string) *Conn {
	for _, o := range slices.Backward(st.Conns) {
		if o.ID != self && o.Sock != "" && o.State == protocol.SSHConnConnected &&
			o.Alias == alias && o.User == user && o.Port == port && o.IdentityFile == identity {
			return o
		}
	}
	return nil
}

// Trash removes a connection and what was recorded under it: its blocks with their stored
// output, its elements and events, and its handbacks. The caller closes the connection
// first. A human's words stay, with the connection's label dropped, and so does everything
// session-wide, because closing a host must not erase a conversation. That holds for the
// last connection too.
func (s *Store) Trash(st *State, conn string) {
	st.Conns = slices.DeleteFunc(st.Conns, func(c *Conn) bool { return c.ID == conn })
	gone := map[string]bool{}
	st.Items = slices.DeleteFunc(st.Items, func(it *protocol.SSHTimelineItem) bool {
		if itemConn(it) != conn {
			return false
		}
		if it.Kind == protocol.SSHItemHuman && it.Human != nil && it.Human.Origin != protocol.SSHHumanHandback {
			it.Human.Conn = ""
			st.Touch(it)
			return false
		}
		gone[it.ID] = true
		if it.Kind == protocol.SSHItemBlock && it.Block != nil {
			if !it.Block.OutputPruned {
				st.OutputBytes -= it.Block.StdoutBytes + it.Block.StderrBytes
			}
			s.removeOutput(it.Block.ID)
		}
		return true
	})
	st.Queue = slices.DeleteFunc(st.Queue, func(q QueueEntry) bool { return q.Item != "" && gone[q.Item] })
	for id := range st.WidgetReports {
		if gone[id] {
			delete(st.WidgetReports, id)
		}
	}
	if st.OutputBytes < 0 {
		st.OutputBytes = 0
	}
	if st.TalkConn == conn {
		st.TalkConn = ""
	}
	st.Seq++
}

// Item finds a timeline item, nil when there is none.
func (st *State) Item(id string) *protocol.SSHTimelineItem {
	for _, it := range slices.Backward(st.Items) {
		if it.ID == id {
			return it
		}
	}
	return nil
}

// Block finds a block's item, nil when there is none.
func (st *State) Block(id string) *protocol.SSHBlock {
	if it := st.Item(id); it != nil {
		return it.Block
	}
	return nil
}

// Touch records that an item changed: its Seq moves, its Order does not.
func (st *State) Touch(it *protocol.SSHTimelineItem) {
	st.Seq++
	it.Seq = st.Seq
}

// TouchConn records that a connection changed, so a client polling on LastSeq
// sees it. Connections are not timeline items, but SSHTimelineData always carries
// them current, and a moved Seq is the signal to refetch.
func (st *State) TouchConn() { st.Seq++ }

func (st *State) add(it *protocol.SSHTimelineItem) *protocol.SSHTimelineItem {
	st.Order++
	st.Seq++
	it.Order, it.Seq = st.Order, st.Seq
	st.Items = append(st.Items, it)
	return it
}

// NewBlockID allocates the next block id.
func (st *State) NewBlockID() string {
	st.NextBlock++
	return "b" + strconv.Itoa(st.NextBlock)
}

// AddBlock appends a block to the timeline.
func (st *State) AddBlock(b protocol.SSHBlock, at time.Time) *protocol.SSHBlock {
	bc := b
	bc.Elevated = sshterm.Elevated(b.Command)
	it := st.add(&protocol.SSHTimelineItem{ID: b.ID, Kind: protocol.SSHItemBlock, At: at, Block: &bc})
	return it.Block
}

// NewElementID allocates the next element id.
func (st *State) NewElementID() string {
	st.NextElement++
	return "e" + strconv.Itoa(st.NextElement)
}

// PutElement adds or replaces an element, keeping its position in the timeline.
func (st *State) PutElement(e protocol.SSHElement, at time.Time) {
	if it := st.Item(e.ID); it != nil && it.Kind == protocol.SSHItemElement {
		ec := e
		it.Element = &ec
		st.Touch(it)
		return
	}
	ec := e
	st.add(&protocol.SSHTimelineItem{ID: e.ID, Kind: protocol.SSHItemElement, At: at, Element: &ec})
}

// ElementByRef finds the element a post with this kind and ref updates.
func (st *State) ElementByRef(kind, ref string) *protocol.SSHElement {
	if ref == "" {
		return nil
	}
	for _, it := range slices.Backward(st.Items) {
		if it.Kind == protocol.SSHItemElement && it.Element.Ref == ref && it.Element.Kind == kind {
			return it.Element
		}
	}
	return nil
}

// AddEvent records a system fact.
func (st *State) AddEvent(ev protocol.SSHSystemEvent, at time.Time) {
	st.NextEvent++
	evc := ev
	st.add(&protocol.SSHTimelineItem{ID: "s" + strconv.Itoa(st.NextEvent), Kind: protocol.SSHItemSystem, At: at, System: &evc})
}

// AddHuman records something the human said and returns its item.
func (st *State) AddHuman(m protocol.SSHHumanMessage, at time.Time) *protocol.SSHTimelineItem {
	st.NextHuman++
	mc := m
	return st.add(&protocol.SSHTimelineItem{ID: "h" + strconv.Itoa(st.NextHuman), Kind: protocol.SSHItemHuman, At: at, Human: &mc})
}

// QueueBytes is the size of the undelivered text.
func (st *State) QueueBytes() int {
	n := 0
	for _, q := range st.Queue {
		n += len(q.Text)
	}
	return n
}

// Enqueue adds text for the agent. item is "" for a nudge.
func (st *State) Enqueue(item, text string) {
	st.EnqueueEntry(QueueEntry{Item: item, Text: text})
}

// EnqueueEntry adds an entry for the agent and gives it its id.
func (st *State) EnqueueEntry(q QueueEntry) {
	st.NextQueue++
	q.ID = st.NextQueue
	st.Queue = append(st.Queue, q)
}

// batchSep is what joins the entries of one batch.
const batchSep = "\n\n"

// PromptBatch is the text for one submission and whose entries it contains.
// Human timeline items have an Item ID, including those saved before agentSay.
type PromptBatch struct {
	Text     string
	HasHuman bool
	HasNudge bool
}

// NextBatch joins consecutive messages or returns a single slash command.
func (st *State) NextBatch() PromptBatch {
	var batch PromptBatch
	var parts []string
	for _, q := range st.Queue {
		if q.Claimed {
			continue
		}
		if q.Command && len(parts) > 0 {
			break
		}
		parts = append(parts, q.Text)
		batch.HasHuman = batch.HasHuman || q.Item != ""
		batch.HasNudge = batch.HasNudge || q.Item == ""
		if q.Command {
			break
		}
	}
	batch.Text = strings.Join(parts, batchSep)
	return batch
}

// PendingText is the next delivery at the prompt, and what is already being sent is not
// part of it. The session record's PendingSSH is exactly this.
func (st *State) PendingText() string {
	return st.NextBatch().Text
}

// ClaimBatch marks the entries that were typed as text, and answers their items. It claims
// by POSITION: it walks the unclaimed head until the join equals text. A substring match
// would be wrong, because with no frames around them "yes" is inside "yes please", and an
// entry never typed would be marked delivered and lost. Text that is not the head claims
// nothing, so the entries stay queued.
func (st *State) ClaimBatch(text string) []string {
	var picked []int
	joined := ""
	for i := range st.Queue {
		q := &st.Queue[i]
		if q.Claimed {
			continue
		}
		next := q.Text
		if len(picked) > 0 {
			next = joined + batchSep + q.Text
		}
		if next != text && !strings.HasPrefix(text, next+batchSep) {
			return nil
		}
		joined = next
		picked = append(picked, i)
		if joined == text {
			var items []string
			for _, at := range picked {
				st.Queue[at].Claimed = true
				if it := st.Queue[at].Item; it != "" {
					items = append(items, it)
				}
			}
			return items
		}
	}
	return nil
}

// Deliver removes the queue entries deliver selects and marks their items delivered.
// Returns the entries in order, so a caller can frame each by what it is.
func (st *State) Deliver(via string, at time.Time, deliver func(QueueEntry) bool) []QueueEntry {
	var out []QueueEntry
	kept := st.Queue[:0:0]
	for _, q := range st.Queue {
		if !deliver(q) {
			kept = append(kept, q)
			continue
		}
		out = append(out, q)
		if q.TaskHint {
			st.TaskHintDelivered = true
		}
		if it := st.Item(q.Item); it != nil && it.Human != nil {
			it.Human.Delivered = true
			it.Human.DeliveredAt = at
			it.Human.Via = via
			st.Touch(it)
		}
	}
	st.Queue = kept
	return out
}

// NoteSent records one thing lola typed, keeping the newest MaxSent.
func (st *State) NoteSent(b SentBatch) {
	st.Sent = append(st.Sent, b)
	if over := len(st.Sent) - MaxSent; over > 0 {
		st.Sent = slices.Delete(st.Sent, 0, over)
	}
}

// ReadEnded reads a store's Ended record without opening the store, so listing ended
// sessions does not bring every old store into memory. A store that cannot be read has
// nothing to list.
func ReadEnded(home, session string) *EndedInfo {
	var st struct {
		Ended *EndedInfo `json:"ended"`
	}
	if !readHistory(home, session, &st) {
		return nil
	}
	return st.Ended
}

// RecoveryHistory reads just the lifecycle evidence needed for a pane-less
// checkout. A later start or turn invalidates an earlier agent exit.
func RecoveryHistory(home, session string) (ended bool, exit time.Time) {
	var st struct {
		Ended *EndedInfo `json:"ended"`
		Items []struct {
			At     time.Time
			Kind   string
			System struct{ Kind string }
		}
	}
	if !readHistory(home, session, &st) {
		return false, time.Time{}
	}
	for i := len(st.Items) - 1; i >= 0; i-- {
		item := st.Items[i]
		if item.Kind != protocol.SSHItemSystem {
			continue
		}
		switch item.System.Kind {
		case protocol.SSHEventAgentExited:
			return st.Ended != nil, item.At
		case protocol.SSHEventSessionStarted, protocol.SSHEventCheckpoint, protocol.SSHEventHandoff, protocol.SSHEventStopped:
			return st.Ended != nil, time.Time{}
		}
	}
	return st.Ended != nil, time.Time{}
}

func readHistory(home, session string, v any) bool {
	if !ValidSession(session) {
		return false
	}
	raw, err := os.ReadFile(statePath(filepath.Join(Root(home), session)))
	return err == nil && json.Unmarshal(raw, v) == nil
}

// Prune applies the retention caps. Call it inside Update, after adding items.
func (s *Store) Prune(st *State) {
	var blocks, elements, events, humans int
	for _, it := range st.Items {
		switch it.Kind {
		case protocol.SSHItemBlock:
			blocks++
		case protocol.SSHItemElement:
			elements++
		case protocol.SSHItemSystem:
			events++
		case protocol.SSHItemHuman:
			humans++
		}
	}
	// A message still waiting is the one copy of those words, so it never goes. One that
	// has been delivered or recalled is only the record of them.
	if humans > MaxHuman {
		queued := map[string]bool{}
		for _, q := range st.Queue {
			queued[q.Item] = true
		}
		st.Items = slices.DeleteFunc(st.Items, func(it *protocol.SSHTimelineItem) bool {
			if humans <= MaxHuman || it.Kind != protocol.SSHItemHuman || it.Human == nil || queued[it.ID] {
				return false
			}
			if !it.Human.Delivered && !it.Human.Recalled {
				return false
			}
			humans--
			return true
		})
	}
	if blocks > MaxBlocks {
		st.Items = slices.DeleteFunc(st.Items, func(it *protocol.SSHTimelineItem) bool {
			if blocks <= MaxBlocks || it.Kind != protocol.SSHItemBlock || !protocol.SSHBlockTerminal(it.Block.Status) {
				return false
			}
			blocks--
			st.OutputBytes -= it.Block.StdoutBytes + it.Block.StderrBytes
			s.removeOutput(it.Block.ID)
			return true
		})
	}
	if events > MaxEvents {
		st.Items = slices.DeleteFunc(st.Items, func(it *protocol.SSHTimelineItem) bool {
			if events <= MaxEvents || it.Kind != protocol.SSHItemSystem {
				return false
			}
			events--
			return true
		})
	}
	// Oldest closed element first. One a human could still act on goes last.
	for _, closedOnly := range []bool{true, false} {
		if elements <= sshelement.MaxElements {
			break
		}
		st.Items = slices.DeleteFunc(st.Items, func(it *protocol.SSHTimelineItem) bool {
			if elements <= sshelement.MaxElements || it.Kind != protocol.SSHItemElement {
				return false
			}
			if closedOnly && awaitsHuman(it.Element) {
				return false
			}
			elements--
			return true
		})
	}
	// Output past the session cap: the oldest finished block's files go, its row
	// stays and says so.
	for _, it := range st.Items {
		if st.OutputBytes <= MaxOutputBytes {
			break
		}
		if it.Kind != protocol.SSHItemBlock || it.Block.OutputPruned || !protocol.SSHBlockTerminal(it.Block.Status) {
			continue
		}
		s.removeOutput(it.Block.ID)
		st.OutputBytes -= it.Block.StdoutBytes + it.Block.StderrBytes
		it.Block.OutputPruned = true
		st.Touch(it)
	}
}

func awaitsHuman(e *protocol.SSHElement) bool {
	return e.Outcome == nil && (e.Kind == string(sshelement.KindQuestion) || e.Kind == string(sshelement.KindProposal))
}

// LiveConns counts connections that are not terminal.
func (st *State) LiveConns() []*Conn {
	var out []*Conn
	for _, c := range st.Conns {
		if !c.Terminal() {
			out = append(out, c)
		}
	}
	return out
}

// ConnInfo is a connection as the wire shows it: the stored fields, with the
// counts derived from the blocks.
func (st *State) ConnInfo(c *Conn) protocol.SSHConnInfo {
	info := c.SSHConnInfo
	if c.Grant != nil {
		g := *c.Grant
		info.Grant = &g
	}
	info.PendingApprovals, info.RunningBlocks, info.CommandsRun = 0, 0, 0
	info.AgentRan = false
	for _, it := range st.Items {
		if it.Kind != protocol.SSHItemBlock || it.Block.Conn != c.ID {
			continue
		}
		if it.Block.Actor == protocol.SSHActorAgent {
			switch it.Block.Status {
			case protocol.SSHBlockPendingApproval, protocol.SSHBlockQueued, protocol.SSHBlockDenied, protocol.SSHBlockExpired, protocol.SSHBlockRefused:
			default:
				info.AgentRan = true
			}
		}
		switch it.Block.Status {
		case protocol.SSHBlockPendingApproval:
			info.PendingApprovals++
		case protocol.SSHBlockRunning:
			info.RunningBlocks++
		}
		if !it.Block.StartedAt.IsZero() {
			info.CommandsRun++
		}
	}
	return info
}

// CloneItem copies an item so it can be used outside the lock.
func CloneItem(it *protocol.SSHTimelineItem) protocol.SSHTimelineItem {
	out := *it
	if it.Block != nil {
		b := *it.Block
		out.Block = &b
	}
	if it.Element != nil {
		e := *it.Element
		out.Element = &e
	}
	if it.System != nil {
		v := *it.System
		out.System = &v
	}
	if it.Human != nil {
		h := *it.Human
		out.Human = &h
	}
	return out
}

// Timeline answers cmd=sshTimeline: items changed after after, ordered by Seq so
// paging by LastSeq loses nothing. conn narrows, and session-wide items (Conn
// empty) stay in a narrowed view because they are about the whole investigation.
func (s *Store) Timeline(conn string, after int64, limit int) protocol.SSHTimelineData {
	if limit <= 0 {
		limit = 500
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := &s.st
	out := protocol.SSHTimelineData{Session: st.Session, Connections: []protocol.SSHConnInfo{}, Items: []protocol.SSHTimelineItem{}, LastSeq: st.Seq}
	for _, c := range st.Conns {
		out.Connections = append(out.Connections, st.ConnInfo(c))
	}
	var picked []*protocol.SSHTimelineItem
	for _, it := range st.Items {
		if it.Seq <= after {
			continue
		}
		if conn != "" {
			if ic := itemConn(it); ic != "" && ic != conn {
				continue
			}
		}
		picked = append(picked, it)
	}
	slices.SortFunc(picked, func(a, b *protocol.SSHTimelineItem) int {
		switch {
		case a.Seq < b.Seq:
			return -1
		case a.Seq > b.Seq:
			return 1
		}
		return 0
	})
	if len(picked) > limit {
		picked = picked[:limit]
		out.More = true
		out.LastSeq = picked[limit-1].Seq
	}
	for _, it := range picked {
		out.Items = append(out.Items, CloneItem(it))
	}
	return out
}

func itemConn(it *protocol.SSHTimelineItem) string {
	switch {
	case it.Block != nil:
		return it.Block.Conn
	case it.Element != nil:
		return it.Element.Conn
	case it.System != nil:
		return it.System.Conn
	case it.Human != nil:
		return it.Human.Conn
	}
	return ""
}
