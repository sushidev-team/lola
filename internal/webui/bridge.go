package webui

import (
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/sushidev-team/lola/desktop"
)

// This is an owner login, including interactive shells. Still expose only the
// reviewed desktop methods, never a generic socket relay, lifecycle controls,
// pairing, native credential dialogs, updater, or preview login credentials.
// A new exported Go method is unreachable until explicitly added here.
type methods map[uint32]binding

type binding struct {
	name    string
	fn      reflect.Value
	ordered bool
}

func (m methods) add(service any, names string) {
	v := reflect.ValueOf(service)
	t := v.Type().Elem()
	for _, name := range strings.Fields(names) {
		fn := v.MethodByName(name)
		if !fn.IsValid() {
			panic("unknown web method: " + t.Name() + "." + name)
		}
		// Same ID as Wails 3's generated TypeScript bindings (pinned by tests).
		h := fnv.New32a()
		h.Write([]byte(t.PkgPath() + "." + t.Name() + "." + name))
		id := h.Sum32()
		if _, ok := m[id]; ok {
			panic("duplicate web method ID")
		}
		m[id] = binding{name: t.Name() + "." + name, fn: fn, ordered: t.Name() == "TermService" && name != "Capture" && name != "CaptureMany" && name != "Shells"}
	}
}

func (s *server) bindings(d *desktop.DaemonService, term *desktop.TermService) methods {
	m := methods{}
	m.add(d, `
  AddApps AddressPRFeedback Alive Answer AskMerge BestOf BestOfCompare BestOfPick Broadcast
  BulkProjects CLIInfo CheckpointDiff Checkpoints CloseExitedTemporary ClosePrimaryShell
  CodeRabbit DecidePlan Dev DevFreePort Diff Disable Enable ForkCheckpoint GoalAcceptBrief
  GoalAcceptPlan GoalControl GoalDeliveryEvidence GoalDismissProgress GoalEditPlan
  GoalOverview GoalProposal GoalProposals GoalPropose GoalPublish GoalRecovery GoalStart
  GoalStartOptions GoalSyncBrief Kill KnowledgeAccept KnowledgeCapture
  KnowledgeDecideImprovement KnowledgeDispute KnowledgeExport KnowledgeExportImprovement
  KnowledgeImprovement KnowledgeImprovementCatalog KnowledgeImprovementDecisions
  KnowledgeImprovementSources KnowledgeList KnowledgeVersion MergePR Open OpenManual OpenPR
  OpenTicket PRReadiness PRs Pane PollOnce Projects Reload RemoveCleanupWorktree
  RemoveEndedWorktree RenameProject RenameSession ResolveConflict RestoreCheckpoint Review
  ReviewPackageCapture ReviewPackageChecks ReviewPackageDiff ReviewPackageImage
  ReviewPackageMark ReviewPackageRecover ReviewPackageVerify ReviewPackages Revive
  SendFeedback SessionTask Sessions Status SwitchAgent TakeNotificationSession Tickets Work
  WorkChange WorktreeCleanup
 `)
	m.add(desktop.NewBrowserConfigService(), `
  AddGroup AddProjectsFromFolder AddStackMembersFromFolder ClearSandboxToken ConfigExists
  CreateStack CreateStackFromFolder DetectToolchains GetAppearance GetProject GetSettings
  GetTheme HubProjects HubReadiness InspectPath LinearAgentSecrets LinearKeyStatus
  MigrateReview PolicyKeyFingerprint PreviewTheme PrioritySortKeys RemoteBinds RemoveGroup
  RemoveProject RemoveSSHHost RemoveStack RenameGroup ResolveSSHHost ReviewKinds
  ReviewProviderKinds SSHConfigAliases SSHHostForms SSHHostPreview SSHProjectChoices
  SandboxImageDefault SandboxLoginNeeded SandboxStatus SandboxTabLoginNeeded SaveHubProject
  SaveHubRules SaveProject SaveSSHHost SaveSettings SaveTeamLimits ScanProjectFolder
  ScanStackFolder ScanStackMembers SetAppearance SetGroupCollapsed SetGroupsCollapsed
  SetLinearAgentSecret SetLinearKey SetProjectLayout SetProjectStack SetSandboxImage
  SetSandboxToken SetSandboxUseAPIKey SetStackMemberLabels SetTheme TeamLimits TeamPolicy
  Themes TransportTokens UseHomebrewPHP ValidateLinearKey
 `)
	m.add(term, `
  Attach Capture CaptureMany CloseSessionShells CloseShell Detach DetachAll Resize Scroll
  Shell Shells Write
 `)
	m.add(&desktop.TalkService{}, `
  Choose Ended Feed FeedOutput QueueRelease ReadAttachmentImage Say Setting State Stop
 `)
	m.add(s.git, `
  AICommitStatus AcceptAICommitExclusions Amend AmendNeedsConfirmation ApplyPortSetup
  BranchAction BranchPullRequests CachedIdentities CanFastForward CancelAICommit ChangeLines
  Commit ConflictDocument CreateBranch CreatePullRequest CreateWorktree Diff DiscardPaths
  DiscardUnstaged DraftCommitMessage DraftPullRequest Fetch Identities LastCommitMessage
  PrepareAICommit PrepareDiscard PrepareDiscardPaths PreviewPullRequest Pull
  PullRequestOptions Push SaveConflict Snapshot Stage StartAICommit StashApply StashDrop
  StashPush Stashes SuggestConflictChoices SuggestPortSetup Uncommit Unstage
 `)
	m.add(&desktop.SSHService{}, `
  Answer Approve Close Connect Deny Go Handback HandbackPreview Hosts Open Output PromptAnswer
  Proposal Recall Resolve RevokeGrant RunCommand Say ShareBlock Stop TakeWheel Terminal
  TerminalCd Timeline Trash WidgetStatus
 `)
	m.add(s.linear, `
  IssueBrief TeamMeta Teams WorkspaceLabels
 `)
	m.add(&desktop.DoctorService{}, `
  Run
 `)
	m.add(desktop.NewHubService(term), `
  Board Claim DefaultDeviceName Kinds Org Release ShareMembers ShareOffered Stats Status Sync
 `)
	return m
}

type request struct {
	ID     uint64            `json:"id"`
	Method uint32            `json:"method"`
	Args   []json.RawMessage `json:"args"`
}

type message struct {
	ID    uint64 `json:"id,omitempty"`
	Event string `json:"event,omitempty"`
	Data  any    `json:"data"`
	Error string `json:"error,omitempty"`
}

// The service signatures are the decoder schema, just as on the native side.
// No request-supplied Go type, service or method name is ever looked up.
func (b binding) call(args []json.RawMessage) (result any, err error) {
	defer func() {
		if recover() != nil {
			result = nil
			err = errors.New("desktop request failed")
		}
	}()
	if !b.fn.IsValid() {
		return nil, errors.New("this action is only available in the Lola desktop app")
	}
	typ := b.fn.Type()
	if len(args) != typ.NumIn() {
		return nil, errors.New("wrong number of arguments")
	}
	in := make([]reflect.Value, len(args))
	for i, raw := range args {
		v := reflect.New(typ.In(i))
		if json.Unmarshal(raw, v.Interface()) != nil {
			return nil, errors.New("invalid argument")
		}
		in[i] = v.Elem()
	}
	if b.name == "TermService.CaptureMany" && in[0].Len() > 256 {
		return nil, errors.New("too many terminal snapshots")
	}
	out := b.fn.Call(in)
	if n := len(out); n > 0 && typ.Out(n-1) == reflect.TypeFor[error]() {
		if !out[n-1].IsNil() {
			return nil, out[n-1].Interface().(error)
		}
		out = out[:n-1]
	}
	if len(out) == 1 {
		return out[0].Interface(), nil
	}
	return nil, nil
}

func (s *server) socket(w http.ResponseWriter, r *http.Request) {
	sess := s.authenticate(r)
	if sess == nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	select {
	case s.connections <- struct{}{}:
		defer func() { <-s.connections }()
	default:
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(16 << 20)
	ctx, cancel := context.WithCancel(sess.ctx)
	defer cancel()
	// One connection per tab. Closing it must also detach that tab's tmux client,
	// including on a broken network, logout, session expiry and daemon shutdown.
	stop := context.AfterFunc(ctx, func() { _ = c.CloseNow() })
	defer stop()
	send := func(msg message) {
		writeCtx, done := context.WithTimeout(ctx, 10*time.Second)
		defer done()
		if err := wsjson.Write(writeCtx, c, msg); err != nil {
			cancel()
		}
	}
	emit := func(name string, data any) { send(message{Event: name, Data: data}) }
	s.tabs.Store(c, emit)
	defer s.tabs.Delete(c)
	d := &desktop.DaemonService{}
	term := desktop.NewTermService(emit)
	defer term.DetachAll()
	table := s.bindings(d, term)
	go desktop.PushLoop(ctx, emit, d, d.Sessions)
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				pingCtx, done := context.WithTimeout(ctx, 10*time.Second)
				err := c.Ping(pingCtx)
				done()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()
	// Preserve the wire order of attach, input, resize and detach. A long Git
	// operation or review must never hold up interactive terminal input.
	slots := make(chan struct{}, 16)
	for {
		var req request
		if err := wsjson.Read(ctx, c, &req); err != nil || req.ID == 0 || ctx.Err() != nil {
			return
		}
		b := table[req.Method]
		invoke := func() {
			if ctx.Err() != nil {
				return
			}
			data, err := b.call(req.Args)
			reply := message{ID: req.ID, Data: data}
			if err != nil {
				reply.Error = err.Error()
			}
			send(reply)
		}
		if b.ordered {
			invoke()
			continue
		}
		select {
		case slots <- struct{}{}:
			go func() { defer func() { <-slots }(); invoke() }()
		default:
			send(message{ID: req.ID, Error: "too many concurrent requests"})
		}
	}
}
