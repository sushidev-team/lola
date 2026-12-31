package daemon

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"time"

	"github.com/sushidev-team/lola/internal/agent"
	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/notify"
	"github.com/sushidev-team/lola/internal/portlease"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/runtime"
	"github.com/sushidev-team/lola/internal/session"
	"github.com/sushidev-team/lola/internal/state"
	"github.com/sushidev-team/lola/internal/timefmt"
)

// serve runs the accept loop until the listener is closed at shutdown.
func (d *Daemon) serve(ctx context.Context, ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
				return
			}
			d.logf("", "accept: %v", err)
			continue
		}
		go d.handleConn(ctx, conn)
	}
}

// handleConn reads newline-delimited protocol.Requests and answers one JSON
// line per request.
func (d *Daemon) handleConn(ctx context.Context, conn net.Conn) {
	defer conn.Close()
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	enc := json.NewEncoder(conn)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var req protocol.Request
		if err := json.Unmarshal(line, &req); err != nil {
			if enc.Encode(protocol.Response{OK: false, Error: "bad request: " + err.Error()}) != nil {
				return
			}
			continue
		}
		resp := d.handle(ctx, req)
		if enc.Encode(resp) != nil {
			d.abandonReply(req, resp)
			return
		}
		if req.Cmd == "stop" && resp.OK {
			d.cancel() // reply is on the wire; now begin graceful shutdown
			return
		}
	}
}

func (d *Daemon) handle(ctx context.Context, req protocol.Request) protocol.Response {
	// Watch, attachments and the other push-side commands (server_push.go).
	if r, ok := d.handlePush(ctx, req); ok {
		return r
	}
	switch req.Cmd {
	case "work", "workChange":
		return d.handleWork(ctx, req)
	case "comparisonTemplate", "comparisonPrepare", "comparisonReport":
		return d.handleComparison(req)
	case "goalPropose", "goalProposal", "goalProposals", "goalAcceptPlan", "goalEditPlan":
		return d.handleGoalPlan(ctx, req)
	case "reviewProfiles", "profileResults", "profileReview", "profileFindings", "profileDecideFinding", "profileCalibration":
		return d.handleProfile(ctx, req)
	case "knowledgeVersion", "knowledgeList", "knowledgeLookup", "knowledgeExport", "knowledgeCapture", "knowledgeCorrect", "knowledgeAccept", "knowledgeDispute", "knowledgeMaintain", "knowledgeImprovementCatalog", "knowledgeImprovementSources", "knowledgeImprovementDecisions", "knowledgeImprovementHistory", "knowledgeImprovements", "knowledgeImprovement", "knowledgeDecideImprovement", "knowledgeExportImprovement":
		return d.handleKnowledge(ctx, req)
	case "goalRecovery", "goalDismissProgress", "goalSyncBrief", "goalAcceptBrief", "goalOverview", "goals", "goalCreate", "goalShow", "goalUsage", "goalPublish", "goalPublishReviewed", "goalStartOptions", "goalStart", protocol.GoalStartV2, "goalControl", "goalDeliveryEvidence":
		return d.handleGoals(ctx, req)
	case "stop":
		d.logf("", "stop requested via socket")
		return protocol.Response{OK: true}
	case "status":
		status := d.statusData(ctx)
		// Keep Work hints out of the shared status builder used by phone watches.
		if !isRemoteCall(ctx) && d.workStore != nil {
			status.WorkVersion = max(0, d.workStore.View().Version)
			d.mu.Lock()
			status.WorkDefaultAgent = d.cfg.AgentForProject("")
			d.mu.Unlock()
		}
		return dataResponse(status)
	case protocol.CmdHubStatus:
		return dataResponse(d.hubStatusData())
	case protocol.CmdShareSession, protocol.CmdShareMembers, protocol.CmdShareTrust, protocol.CmdShareUntrust, protocol.CmdShareOffered:
		return d.handleShare(ctx, req)
	case protocol.CmdHubJoin, protocol.CmdHubLeave, protocol.CmdHubBoard, protocol.CmdHubOrg,
		protocol.CmdHubClaim, protocol.CmdHubRelease, protocol.CmdHubSync, protocol.CmdHubStats,
		protocol.CmdHubCreateTeam, protocol.CmdHubInvite, protocol.CmdHubTeamSettings, protocol.CmdHubRevoke,
		protocol.CmdHubProbe:
		return d.handleHub(ctx, req)
	case "sessions":
		return dataResponse(d.sessionsData())
	case "projects":
		return dataResponse(d.projectsData(ctx))
	case "prReadiness", "addressPRFeedback", "mergePR":
		return d.handlePRReadiness(ctx, req)
	case protocol.CmdProjectGit, protocol.CmdProjectGitAct, protocol.CmdProjectGitDiscard:
		return d.handleProjectGit(ctx, req)
	case protocol.CmdReviewDiff:
		return d.handleReviewDiff(ctx, req)
	case protocol.CmdReviewCapture:
		return d.handleReviewCapture(ctx, req)
	case protocol.CmdReviewFeedback:
		return d.handleReviewPackageFeedback(ctx, req)
	case protocol.CmdReviewVerify, protocol.CmdReviewChecks, protocol.CmdReviewRecover:
		return d.handleReviewVerification(ctx, req)
	case protocol.CmdReviewPublish, protocol.CmdReviewComplete, protocol.CmdReviewPackages, protocol.CmdReviewImage, protocol.CmdReviewMark:
		return d.handleReviewPackage(req)
	case "prs":
		data, err := d.handlePrs(ctx, req.Args)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "reload":
		if err := d.handleReload(ctx); err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return protocol.Response{OK: true}
	case "renameProject":
		data, err := d.handleRenameProject(ctx, req.Args)
		if err != nil {
			// Blockers ride along with the error so a client can list the live
			// sessions instead of just repeating the message.
			resp := protocol.Response{OK: false, Error: err.Error()}
			if raw, mErr := json.Marshal(data); mErr == nil {
				resp.Data = raw
			}
			return resp
		}
		return dataResponse(data)
	case "bulkProjects":
		data, err := d.handleBulkProjects(ctx, req.Args)
		if err != nil {
			resp := protocol.Response{OK: false, Error: err.Error()}
			if raw, mErr := json.Marshal(data); mErr == nil {
				resp.Data = raw
			}
			return resp
		}
		return dataResponse(data)
	case "enable", "disable":
		if err := d.handleEnable(ctx, req.Poll, req.Cmd == "enable"); err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return protocol.Response{OK: true}
	case "pollOnce":
		data, err := d.handlePollOnce(ctx, req.Poll, req.DryRun)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case protocol.CmdPairBegin:
		// The reply carries the pairing secret inside the QR payload, so nothing
		// on this path logs the request or the response — handleConn does not,
		// and neither does this. Local-only: internal/remote tiers it never, so
		// a phone cannot open a pairing window.
		var a protocol.PairBeginArgs
		if err := decodeArgs(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: req.Cmd + ": bad args: " + err.Error()}
		}
		data, err := d.handlePairBegin(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case protocol.CmdPairStatus:
		var a protocol.PairStatusArgs
		if err := decodeArgs(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: req.Cmd + ": bad args: " + err.Error()}
		}
		data, err := d.handlePairStatus(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case protocol.CmdPairConfirm:
		// The typed confirmation code is in the args: never logged.
		var a protocol.PairConfirmArgs
		if err := decodeArgs(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: req.Cmd + ": bad args: " + err.Error()}
		}
		data, err := d.handlePairConfirm(a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case protocol.CmdPairReject:
		var a protocol.PairRejectArgs
		if err := decodeArgs(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: req.Cmd + ": bad args: " + err.Error()}
		}
		data, err := d.handlePairReject(a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case protocol.CmdDevices:
		return dataResponse(d.handleDevices())
	case protocol.CmdRevokeDevice:
		var a protocol.RevokeDeviceArgs
		if err := decodeArgs(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: req.Cmd + ": bad args: " + err.Error()}
		}
		data, err := d.handleRevokeDevice(a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case protocol.CmdSetDeviceTiers:
		var a protocol.SetDeviceTiersArgs
		if err := decodeArgs(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: req.Cmd + ": bad args: " + err.Error()}
		}
		data, err := d.handleSetDeviceTiers(a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case protocol.CmdSessionTimeline:
		// Reachable remotely: the phone-safe read of a Conversation timeline.
		var a protocol.SessionTimelineArgs
		if err := decodeArgs(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: req.Cmd + ": bad args: " + err.Error()}
		}
		data, err := d.handleSessionTimeline(a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case protocol.CmdRelayCred:
		// A phone's own relay credential. The answer is about the asking
		// device, so it exists only on a phone's connection: the handler reads
		// the peer from ctx and refuses the unix socket.
		var a protocol.RelayCredArgs
		if err := decodeArgs(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: req.Cmd + ": bad args: " + err.Error()}
		}
		data, err := d.handleRelayCred(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "panes":
		// Reachable remotely BY DESIGN: a phone that cannot enumerate panes
		// cannot draw a tab strip. Read-only.
		data, err := d.handlePanes(ctx, req.Session)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "shellCreate":
		// Also reachable remotely by design, and the most privileged thing on
		// that surface: a shell in a worktree runs as the developer, with their
		// gh token and SSH agent in reach. It sits behind the `shell` tier
		// (internal/remote), which a device holds only when it was granted it.
		data, err := d.handleShellCreate(ctx, req.Session, req.Cols, req.Rows)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "paneClose":
		// Closes ONE auxiliary pane. The agent pane is refused by the handler:
		// it IS the session, and a close on it would be a kill in disguise.
		var a protocol.PaneCloseArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: "paneClose: bad args: " + err.Error()}
		}
		data, err := d.handlePaneClose(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "paneResize":
		// Pins a pane's window to a phone's size while a phone is looking at it,
		// and releases it after. The deliberate opposite of panebus's
		// ignore-size attach — see protocol.PaneResizeArgs for why both are right.
		var a protocol.PaneResizeArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: "paneResize: bad args: " + err.Error()}
		}
		data, err := d.handlePaneResize(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "hookEvent":
		return d.handleHookEvent(req)
	case "sessionTask":
		return d.handleSessionTask(ctx, req, "user")
	case "agentReport":
		return d.handleAgentReport(req)
	case "planSubmit":
		return d.handlePlanSubmit(req)
	case "planDecide":
		return d.handlePlanDecide(ctx, req)
	case "planGate":
		return d.handlePlanGate(req)
	case protocol.CmdSSHAgentHosts, protocol.CmdSSHAgentRequest, protocol.CmdSSHAgentRun, protocol.CmdSSHAgentPoll, protocol.CmdSSHAgentCancel, protocol.CmdSSHAgentPost,
		protocol.CmdSSHHosts, protocol.CmdSSHOpen, protocol.CmdSSHConnect, protocol.CmdSSHHumanRun, protocol.CmdSSHShareBlock, protocol.CmdSSHTerminalCd, protocol.CmdSSHGo, protocol.CmdSSHDeny, protocol.CmdSSHApprove, protocol.CmdSSHRevokeGrant,
		protocol.CmdSSHTakeWheel, protocol.CmdSSHHandbackPreview, protocol.CmdSSHHandback, protocol.CmdSSHStop, protocol.CmdSSHClose, protocol.CmdSSHTrash,
		protocol.CmdSSHTerminal, protocol.CmdSSHTimeline, protocol.CmdSSHOutput, protocol.CmdSSHSay, protocol.CmdSSHAnswer, protocol.CmdSSHProposal,
		protocol.CmdSSHRecall, protocol.CmdSSHResolve, protocol.CmdSSHWidgetStatus, protocol.CmdSSHPromptAnswer:
		return d.handleSSH(ctx, req)
	case protocol.CmdAgentFeed, protocol.CmdAgentFeedOutput, protocol.CmdTalkState, protocol.CmdAgentSay, protocol.CmdAgentStop,
		protocol.CmdAgentChoose, protocol.CmdAgentSetting, protocol.CmdAgentQueueRelease, protocol.CmdEndedSessions:
		return d.handleTalk(ctx, req)
	case "worktreeCleanup":
		if req.Text == "scan" {
			d.requestWorktreeScan()
		}
		return dataResponse(d.worktreeCleanupData())
	case "removeCleanupWorktree":
		if err := d.removeCleanupWorktree(ctx, req.Text, req.Force); err != nil {
			return protocol.Response{Error: err.Error()}
		}
		return dataResponse(nil)
	case "removeEndedWorktree":
		data, err := d.handleRemoveEndedWorktree(ctx, req.Session, req.Text, req.Force)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "kill":
		data, err := d.handleKill(ctx, req.Session, req.Force, req.KeepWorktree)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "revive":
		data, err := d.handleRevive(ctx, req.Session)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "open":
		data, err := d.handleOpen(ctx, req.Project, req.Ref)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "closePrimaryShell":
		data, err := d.handleClosePrimaryShell(ctx, req.Session)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "closeExitedTemporary":
		data, err := d.handleCloseExitedTemporary(ctx, req.Session)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "renameSession":
		err := d.handleRenameSession(req.Session, req.Text)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return protocol.Response{OK: true}
	case "openManual", "openExisting":
		var a protocol.OpenManualArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: "openManual: bad args: " + err.Error()}
		}
		if req.Cmd == "openExisting" {
			a.Existing = true
		}
		data, err := d.handleOpenManual(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "openPr":
		var a protocol.OpenPrArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: "openPr: bad args: " + err.Error()}
		}
		data, err := d.handleOpenPr(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "tickets":
		var a protocol.TicketsArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: "tickets: bad args: " + err.Error()}
		}
		data, err := d.handleTickets(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "openTicket":
		var a protocol.OpenTicketArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: "openTicket: bad args: " + err.Error()}
		}
		data, err := d.handleOpenTicket(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "plan":
		var a protocol.PlanArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: "plan: bad args: " + err.Error()}
		}
		data, err := d.handlePlan(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "bestOf":
		var a protocol.BestOfArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: "bestOf: bad args: " + err.Error()}
		}
		data, err := d.handleBestOf(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "bestOfCompare":
		var a protocol.BestOfCompareArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: "bestOfCompare: bad args: " + err.Error()}
		}
		data, err := d.handleBestOfCompare(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "bestOfPick":
		var a protocol.BestOfPickArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: "bestOfPick: bad args: " + err.Error()}
		}
		data, err := d.handleBestOfPick(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "planApply":
		var a protocol.PlanApplyArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: "planApply: bad args: " + err.Error()}
		}
		data, err := d.handlePlanApply(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "openURL":
		var a protocol.OpenURLArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: "openURL: bad args: " + err.Error()}
		}
		if err := d.handleOpenURL(ctx, a); err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return protocol.Response{OK: true}
	case "pane":
		data, err := d.handlePane(ctx, req.Session, req.Lines)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "answer":
		if err := d.handleAnswer(ctx, req.Session, req.Text); err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return protocol.Response{OK: true}
	case "review":
		run := d.handleReviewProvider
		if isRemoteCall(ctx) {
			run = d.startDetachedReview // a phone cannot wait minutes on one request
		}
		data, err := run(ctx, req.Session, req.Provider)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "coderabbit":
		data, err := d.handleCodeRabbit(ctx, req.Session)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "resolveConflict":
		data, err := d.handleResolveConflict(ctx, req.Session)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "askMerge":
		data, err := d.handleAskMerge(ctx, req.Session, req.Ref)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "diff":
		data, err := d.handleDiff(ctx, req.Session)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "feedback":
		var a protocol.FeedbackArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: "feedback: bad args: " + err.Error()}
		}
		data, err := d.handleFeedback(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "broadcast":
		var a protocol.BroadcastArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: "broadcast: bad args: " + err.Error()}
		}
		data, err := d.handleBroadcast(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "checkpoints":
		data, err := d.handleCheckpoints(ctx, req.Session)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "checkpointDiff", "restoreCheckpoint", "forkCheckpoint":
		var a protocol.CheckpointArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: req.Cmd + ": bad args: " + err.Error()}
		}
		var (
			data any
			err  error
		)
		switch req.Cmd {
		case "checkpointDiff":
			data, err = d.handleCheckpointDiff(ctx, a)
		case "restoreCheckpoint":
			data, err = d.handleRestoreCheckpoint(ctx, a)
		default:
			data, err = d.handleForkCheckpoint(ctx, a)
		}
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "switchAgent":
		var a protocol.SwitchAgentArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: "switchAgent: bad args: " + err.Error()}
		}
		data, err := d.handleSwitchAgent(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "addApps":
		var a protocol.AddAppsArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: "addApps: bad args: " + err.Error()}
		}
		data, err := d.handleAddApps(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "dev":
		var a protocol.DevArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: "dev: bad args: " + err.Error()}
		}
		data, err := d.handleDev(ctx, a.Session, a.On)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	case "devFreePort":
		var a protocol.DevFreePortArgs
		if err := json.Unmarshal(req.Args, &a); err != nil {
			return protocol.Response{OK: false, Error: "devFreePort: bad args: " + err.Error()}
		}
		data, err := d.handleDevFreePort(ctx, a)
		if err != nil {
			return protocol.Response{OK: false, Error: err.Error()}
		}
		return dataResponse(data)
	default:
		return protocol.Response{OK: false, Error: fmt.Sprintf("unknown cmd %q", req.Cmd)}
	}
}

// handleHookEvent maps a Claude Code lifecycle hook (`lola hook <event>`,
// relayed over the socket by internal/hook.Post) onto the session store:
//
//	stop         → status "idle"           turn done; the observer's PR check
//	                                       may promote it later (ci_*, …)
//	notification → SPLIT on the reason     a permission prompt parks the agent
//	                                       on waiting_input; the idle "waiting
//	                                       for your input" nudge means the turn
//	                                       ENDED unread, so it parks on idle +
//	                                       the Nudged breadcrumb (see below)
//	session_end  → status "session_ended"  the claude process terminated
//	tool_use     → LastSeen touch only     liveness heartbeat; no status change
//	                                       unless currently "idle", which a new
//	                                       tool call promotes back to "working"
//	user_prompt  → status "working"        turn START (a prompt was submitted —
//	                                       including a human attach nudge), when
//	                                       currently idle / needs_input
//
// AtPrompt (PLAN P3 send-keys safety gate) is maintained alongside status. Two
// events SET it, and both assert the same fact — the agent is resting at its own
// composer: "stop" (the turn just ended) and a notification classified as the
// idle nudge (the turn ended ~60s ago and nobody looked). Every other event — a
// new tool_use, a notification the human must actually answer, session end, or a
// user_prompt that STARTS a turn — CLEARS it, so the
// reaction engine never types into a busy or human-blocked pane. user_prompt is
// the turn-START clear: without it a human-initiated attach turn whose reply is
// text-only (no PostToolUse) would leave AtPrompt stale-true for the whole turn
// and the observer could send-keys into the mid-reply pane.
//
// The reply is ALWAYS OK — a hook runs on the agent's critical path and must
// never fail or block its turn. An unknown session ID is logged once per ID
// and acknowledged.
func (d *Daemon) handleHookEvent(req protocol.Request) protocol.Response {
	ok := protocol.Response{OK: true}
	// The transition is applied via Store.Update — ONE atomic
	// read-modify-write under the store lock. Hook events race both each
	// other (each hook arrives on its own connection goroutine) and the
	// observer's native pass; a Get→mutate→Upsert here could base the write
	// on a stale status and resurrect state another writer just replaced.
	var (
		unknownEvent  bool
		statusChanged bool
		newStatus     string
		released      bool // a human prompt ended a Stop's hold on the queue
		exited        bool // this hook is what told us the agent exited
		// parkedOnPermission is a notification hook that just parked this session.
		parkedOnPermission bool
		// ownPrompt says this user_prompt is for something lola typed.
		ownPrompt bool
	)
	now := time.Now()
	if req.Event == "user_prompt" {
		ownPrompt = d.talk.takeOwnPrompt(req.Session, now)
	}
	// The structured payload is optional: a pre-payload `lola hook` binary in a
	// long-lived pane sends none, and every consumer below treats the zero
	// value as "unknown". Message/Prompt are rendered agent/user text —
	// DISPLAY-ONLY, never executed, never fed back to any agent.
	var payload protocol.HookPayload
	if req.Hook != nil {
		payload = *req.Hook
	}
	_, known := d.sessions.Update(req.Session, func(sess *session.Session) bool {
		prev := sess.Status
		// Every recognized hook is a LIVE signal from inside the agent's own
		// pane, so it also re-verifies a gate carried across a daemon restart
		// (see Session.AtPromptVerified). Every hook may also carry the
		// transcript path — record it for the status interpreter.
		if payload.TranscriptPath != "" {
			sess.TranscriptPath = payload.TranscriptPath
		}
		appendSegment(sess, payload.AgentSessionID)
		switch req.Event {
		case "stop":
			sess.SetAgentState(state.AgentIdle, "", now)
			sess.AtPrompt = true // idle at the prompt: safe to send-keys into
			sess.AtPromptVerified = true
		case "notification":
			// The message finally says WHY, and the two reasons are OPPOSITE
			// facts about the agent — so they must not land on the same axis
			// value. A permission prompt is a real block: the turn cannot
			// continue until a human approves it. The idle nudge is claude-code
			// nagging that a FINISHED turn has gone unread for ~60s; the agent
			// is sitting at its own composer with nothing to ask.
			//
			// Treating both as waiting_input is what made needs_input useless.
			// In a measured 20MB daemon.log, 412 of 458 needs_input transitions
			// (90%) were minted by this one nudge and only 45 were permission
			// prompts — and because nothing demotes waiting_input except a NEW
			// turn (user_prompt / an ActivityWorking pane), a session that
			// merely finished its work and was not looked at stayed "Needs You"
			// forever. Worse, the nudge fires on a 60s period against a 30s
			// observer, so needs_input and the delivery word took turns owning
			// the rollup: 264 needs_input↔review_pending flips, ~52% of all
			// state churn, median dwell exactly 60s.
			//
			// So the nudge parks the axis on IDLE and leaves a display-only
			// breadcrumb (Session.Nudged) for a UI that wants to say "idle, and
			// it has been asking for you". AtPrompt is OPENED, not closed: the
			// nudge is positive evidence the agent is parked at its own prompt,
			// which is exactly what "stop" asserts a minute earlier — and the
			// gate had been closed here purely because the axis said
			// waiting_input. Every send-keys path still re-proves it against a
			// live pane before typing a byte.
			reason := state.ClassifyNotification(payload.Message, payload.Reason)
			if reason == state.InputIdleNotify {
				sess.SetAgentState(state.AgentIdle, "", now)
				sess.Nudged = true
				sess.AtPrompt = true // parked at its own composer: safe to send-keys
				sess.AtPromptVerified = true
			} else {
				sess.SetAgentState(state.AgentWaitingInput, "", now)
				sess.InputReason = reason
				sess.AtPrompt = false // blocked on a human's approval: never send-keys
				sess.AtPromptVerified = true
				parkedOnPermission = reason == state.InputPermission
			}
			// Recorded for DISPLAY in both branches, and only AFTER the axis
			// move: SetAgentState clears LastNotification whenever it leaves
			// waiting_input, which the idle branch above always does.
			if payload.Message != "" {
				sess.LastNotification = payload.Message
			}
		case "permission_request":
			// No axis write: this hook is async and can land after the answer. The
			// bounded pane read below decides, from the pane itself.
		case "session_end":
			exited = sess.AgentState != state.AgentExited && sess.AgentState != state.AgentDead
			sess.SetAgentState(state.AgentExited, "", now)
			sess.AtPrompt = false
			sess.AtPromptVerified = true
		case "tool_use":
			sess.AtPrompt = false // mid-turn (busy): never send-keys
			sess.AtPromptVerified = true
			sess.TouchActivity(state.SourceHook, now) // POSITIVE evidence of work (heartbeat)
			// A running tool promotes only a RESTING-idle (or just-spawned) axis
			// back to working. Deliberately NOT waiting_input: PostToolUse is the
			// one async hook, so a late-delivered tool_use can land AFTER the
			// Notification that parked the agent — clearing needs_input on it
			// would hide a genuine block. user_prompt (synchronous, definitive
			// turn start) is what clears waiting_input.
			switch sess.AgentState {
			case state.AgentIdle, state.AgentStarting:
				sess.SetAgentState(state.AgentWorking, state.SourceHook, now)
			}
			if payload.ToolName != "" && (sess.AgentState == state.AgentWorking || sess.AgentState == state.AgentStarting) {
				sess.CurrentTool = payload.ToolName // what the in-flight turn is doing right now
			}
		case "user_prompt":
			// Turn START: a prompt was submitted (an autonomous turn, or a human
			// attach nudge). Clear the send-keys gate so the reaction engine never
			// types into the now-busy pane, and promote a resting axis back to
			// working — the agent is actively processing again.
			sess.AtPrompt = false
			sess.AtPromptVerified = true
			sess.TouchActivity(state.SourceHook, now) // POSITIVE evidence of work (turn start)
			switch sess.AgentState {
			case state.AgentIdle, state.AgentWaitingInput, state.AgentStarting:
				sess.SetAgentState(state.AgentWorking, state.SourceHook, now)
			}
			// Only a person's prompt is them speaking again. This hook fires for what lola
			// typed too, and a CI reaction must not release words they held back.
			if sess.QueueHeld && !ownPrompt {
				sess.QueueHeld = false
				released = true
			}
		default:
			unknownEvent = true
			return false
		}
		statusChanged = sess.Status != prev
		newStatus = sess.Status
		return true // always stamps LastSeen — this IS the heartbeat
	})
	if req.Session == "" || !known {
		d.warnUnknownHookSession(req.Session, req.Event)
		return ok
	}
	if unknownEvent {
		d.logf("", "hookEvent: unknown event %q for session %s (acknowledged)", req.Event, req.Session)
		return ok
	}
	if statusChanged {
		d.logf("", "hookEvent: %s → %s (event %s%s)", req.Session, newStatus, req.Event,
			map[bool]string{true: ", detail " + req.Detail, false: ""}[req.Detail != ""])
		if err := d.sessions.Save(); err != nil {
			d.logf("", "hookEvent: persist sessions: %v", err)
		}
	}
	d.bumpHook(req.Session, req.Event)
	switch req.Event {
	case "user_prompt":
		d.talk.noteTurnStart(req.Session, now)
		if released {
			// The human typed in the terminal, which is speaking again.
			if store, err := d.sshStore(req.Session, false); err == nil && store != nil {
				d.sshSyncPending(req.Session, store)
			}
		}
	case "permission_request":
		d.talkReadAsync(req.Session)
	case "notification":
		// This hook can land seconds after the dialog, answered or not, and it just parked the
		// session. The pane decides whether that still stands.
		if parkedOnPermission {
			d.talkReadAsync(req.Session)
		}
	case "session_end":
		if exited {
			if s, ok := d.sessions.Get(req.Session); ok {
				d.noteAgentExited(s)
			}
		}
	}
	if req.Event == "stop" {
		d.flushHandoffsOnStop(req.Session)
		d.captureLearningsAsync(req.Session)
		d.captureProfileDisputesAsync(req.Session)
	}
	// Turn checkpoints (checkpoints.go): the state every turn ENDED in, plus a
	// baseline the first time a turn STARTS so turn 1 can be undone too. Async —
	// a snapshot hashes files and must never hold up the agent's hook.
	if req.Event == "stop" || req.Event == "user_prompt" {
		d.recordCheckpointAsync(req.Session, req.Event)
	}
	return ok
}

// segmentRe is a transcript's base name. Nothing else is ever kept: internal/agentfeed never
// opens a path a hook handed over, and hookEvent is on the sandbox bridge.
var segmentRe = regexp.MustCompile(`^[0-9a-f-]{36}\.jsonl$`)

// maxSegments is the cap on Session.TranscriptSegments.
const maxSegments = 32

// appendSegment notes the transcript file this hook's conversation id names, once.
func appendSegment(sess *session.Session, agentSession string) {
	name := agentSession + ".jsonl"
	if !segmentRe.MatchString(name) || slices.Contains(sess.TranscriptSegments, name) {
		return
	}
	sess.TranscriptSegments = append(sess.TranscriptSegments, name)
	if over := len(sess.TranscriptSegments) - maxSegments; over > 0 {
		sess.TranscriptSegments = slices.Delete(sess.TranscriptSegments, 0, over)
	}
}

// flushHandoffsOnStop delivers a deferred review hand-off the moment the worker
// goes idle, instead of waiting for the next observer cycle. The Stop hook is
// the ONLY event that opens the AtPrompt gate, so this is the earliest — and
// most reliable — delivery point: findings deferred at PR-open (where the worker
// is essentially always mid-turn) used to have to survive up to 30s of cadence
// before a flush looked, and Claude Code's idle notification routinely closed
// the gate first.
//
// It runs ASYNC on a shutdown-shielded context, because a hook sits on the
// agent's critical path (bounded 2s, always exits 0) and the flush execs
// send-keys. Registering with the conn drain group means graceful shutdown waits
// for an in-flight hand-off rather than SIGKILLing it mid-send; a daemon already
// draining simply skips (the stash survives for the next cycle).
func (d *Daemon) flushHandoffsOnStop(id string) {
	if s, ok := d.sessions.Get(id); ok && s.GoalManaged() {
		return
	}
	if id == "" || !d.beginConnWork() {
		return
	}
	go func() {
		defer d.connWg.Done()
		defer func() {
			if r := recover(); r != nil {
				d.logf("", "hookEvent: hand-off flush panicked for %s: %v", id, r)
			}
		}()
		// Background, not the request context: the connection's context dies with
		// the hook reply, which lands long before a send-keys can finish. Queued
		// notices (plan verdicts, Linear replies) go first; one typed message per
		// resting prompt, so a delivered notice leaves the hand-off for later.
		ctx := context.Background()
		if d.flushAgentNotices(ctx, id) || d.flushReviewHandoffs(ctx, id) {
			return
		}
		// Stop runs before the agent finishes redrawing its composer. Give queued
		// Conversation input a short chance to land before the next observer tick.
		for _, delay := range []time.Duration{250 * time.Millisecond, time.Second} {
			s, ok := d.sessions.Get(id)
			if !ok || (len(s.PendingFeedbackItems) == 0 && s.PendingSSH == "") ||
				s.QueueHeld || time.Now().Before(s.StopHoldUntil) {
				return
			}
			time.Sleep(delay)
			if d.deliverFeedback(ctx, id) || d.deliverSSHQueue(ctx, id) {
				return
			}
		}
	}()
}

// warnUnknownHookSession logs an unknown hookEvent session once per ID: hooks
// fire after every turn and tool call, so a session that raced adoption or
// aged out of the store would otherwise flood the daemon log.
func (d *Daemon) warnUnknownHookSession(id, event string) {
	d.hookWarnMu.Lock()
	defer d.hookWarnMu.Unlock()
	if d.hookWarned[id] {
		return
	}
	d.hookWarned[id] = true
	d.logf("", "hookEvent: unknown session %q (event %s) — acknowledged, not tracked", id, event)
}

// sessionsData builds the reply for cmd=sessions from the observer's cached
// store snapshot. Nothing is exec'd on the request path — a stale-but-instant
// answer beats a request that hangs on ao/gh/tmux (observer cadence is 30s).
// prStaleFailures is how many consecutive failed gh PR fetches make the
// session's PR facts "stale" on the wire (SessionInfo.PRStale): one failure is
// routine (a blip, a rate limit); three ≈ 90s of blindness is worth a warning.
const prStaleFailures = 3

func (d *Daemon) sessionsData() protocol.SessionsData {
	snap := d.sessions.Snapshot()
	now := time.Now()
	// The ci_failed retry budget is the "N/M" denominator of the reacting
	// label; reactions config is global, read once under the config lock. The
	// interpreter's confidence floor gates the display overlay below.
	d.mu.Lock()
	ciBudget := d.cfg.Reactions.CIFailed.Retries
	minConfidence := d.cfg.StatusAgent.MinConfidence
	// dev_commands per project, so a client knows whether the Active toggle
	// applies at all (and what each "<id>-dev-N" tab runs) without a second
	// round trip into config.
	devCommands := map[string][]string{}
	devParallel := map[string]bool{}
	for _, p := range d.cfg.Projects {
		if _, _, _, ok := p.PortLease(); ok {
			devParallel[p.Name] = true
		}
		if len(p.DevCommands) > 0 {
			devCommands[p.Name] = slices.Clone(p.DevCommands)
		}
	}
	cfg := d.cfg
	d.mu.Unlock()
	out := protocol.SessionsData{Sessions: make([]protocol.SessionInfo, 0, len(snap))}
	attached := d.shareAttachments()
	for _, s := range snap {
		si := protocol.SessionInfo{
			GoalID: s.GoalID, TaskID: s.TaskID, AttemptID: s.AttemptID,
			ID:                 s.ID,
			Project:            s.Project,
			Issue:              s.Issue,
			Title:              s.DisplayTitle(),
			Location:           s.Location,
			AgentTabParent:     s.AgentTabParent,
			PrimaryShellClosed: s.PrimaryShellClosed,
			CanOpenAgentTab:    agentTabKind(s, cfg) != "",

			Branch:    s.Branch,
			Agent:     agent.Parse(s.Agent).String(), // "" (legacy) reads as claude
			Status:    s.Status,
			TmuxName:  s.TmuxName,
			Source:    s.Source,
			Age:       timefmt.Short(s.FirstSeen, now),
			FirstSeen: s.FirstSeen,
			CIRetries: s.CIRetries,
			Escalated: s.Escalated,
			Reacting:  reactingLabel(s.Delivery, s.CIRetries, s.Escalated, ciBudget),

			AgentState:       string(s.AgentState),
			Delivery:         string(s.Delivery),
			StatusSince:      s.StatusSince,
			AgentStateSince:  s.AgentStateSince,
			LastActivityAt:   s.LastActivityAt,
			ActivitySource:   string(s.ActivitySource),
			PRObservedAt:     s.PRObservedAt,
			PRStale:          s.PR != nil && s.PRFetchFailures >= prStaleFailures,
			AtPrompt:         s.AtPrompt,
			InputReason:      string(s.InputReason),
			CurrentTool:      s.CurrentTool,
			LastNotification: s.LastNotification,

			DevActive:   s.DevActive,
			DevCommands: devCommands[s.Project],
			DevParallel: devParallel[s.Project],
			Ports:       leasedPorts(d.ports, s.ID),
			DevURLs:     s.DevURLs,
			DevForwards: devForwardInfos(s.DevForwards),
			DevStartAsk: devStartAsk(s.DevStartAsk, s.DevActive),

			FeedbackPending: s.PendingFeedback != "",
			Usage:           d.sessionUsage(s.ID),

			ReviewRunning: d.reviewRunningFor(s.ID),
			ReviewTallies: reviewTallyInfos(s),
		}

		if !sessionSupportsDev(s) {
			si.DevCommands = nil
		}
		if c := s.DevClash; c != nil {
			si.DevClash = &protocol.DevClashInfo{
				Tab:     c.Tab,
				Command: c.Command,
				Port:    c.Port,
				PID:     c.PID,
				Proc:    c.Proc,
				Dir:     c.Dir,
				Ours:    c.Ours,
			}
		}
		if s.Source == "native" {
			// Native sessions live in worktrees the daemon created at
			// <home>/worktrees/<project>/<id> (see newNativeRuntime); the
			// store record carries no path, so derive it for the TUI.
			si.Worktree = filepath.Join(d.home, "worktrees", s.Project, s.ID)
			if s.Location == runtime.LocationSSH || s.Kind == session.KindLocal {
				si.Worktree = s.Worktree // SSH scratch folder or borrowed checkout
			}
		}
		if s.PR != nil {
			si.PRURL = s.PR.URL
			si.PRNumber = s.PR.Number
			si.Checks = s.PR.ChecksState
			si.Review = s.PR.ReviewDecision
		}
		if s.Kind == session.KindLocal {
			si.AttachmentRoot = attachmentRoot(d.home, s)
		}
		si.Sandbox = s.Sandbox
		si.SSH = d.sshGlance(s.ID)
		if s.Stack {
			si.Stack = true
			si.Apps = d.appsInfo(cfg, s)
			si.FocusApp = s.FocusApp()
			// The CI retry streak is per app; the row shows the focus app's.
			if i := s.AppIndex(si.FocusApp); i >= 0 {
				a := s.Apps[i]
				si.CIRetries, si.Escalated = a.CIRetries, a.Escalated
				si.Reacting = reactingLabel(s.Delivery, a.CIRetries, a.Escalated, ciBudget)
			}
			// The dev toggle runs each app's own dev_commands (apps.go devPlan).
			plan, parallel := devPlan(cfg, s, si.Worktree)
			si.DevCommands, si.DevParallel = devLabels(plan), parallel
		}
		// Final only now: a stack replaces DevParallel with its members' verdict.
		si.PortSetupAsk = portSetupAsk(s.PortSetupAsk, si.DevParallel)
		// [statusagent] display overlay, pre-gated here (the ONE consumer of
		// the overlay fields): clients render what arrives or nothing.
		if istate, headline, waitingOn, at := displayOverlay(s, minConfidence, now); headline != "" || istate != "" {
			si.InterpretedState = istate
			si.Headline = headline
			si.WaitingOn = waitingOn
			si.HeadlineAgo = formatAgo(now.Sub(at))
			si.HeadlineAt = at
		}
		// The agent's own report — display-only, like the overlay above.
		si.Board = boardInfo(s.Board, auditClaims(s), now)
		si.Tasks = s.Tasks
		si.Hub = hubSessionHub(s)
		si.Share = d.sessionShare(s, attached)
		for _, o := range s.Overlaps {
			si.Overlaps = append(si.Overlaps, protocol.SessionOverlap{
				Session: o.Session, Issue: o.Issue, Files: slices.Clone(o.Files), More: o.More,
			})
		}
		if s.MergeQueuePos > 0 {
			si.MergeQueue = &protocol.MergeQueueInfo{Position: s.MergeQueuePos, Step: s.MergeQueueStep}
		}
		si.Model = s.Model
		if s.BestOf != "" {
			si.BestOf = &protocol.BestOfInfo{Group: s.BestOf, Attempt: s.Attempt, Of: s.Attempts, Winner: s.BestOfWinner}
		}
		si.Plan = planInfo(s)
		si.LinearAgentURL = d.agentSessionURL(s.AgentSessionID)
		out.Sessions = append(out.Sessions, si)
	}
	out.Events = d.eventFeed(now)
	return out
}

// reactingLabel summarizes the reaction engine's current posture for a session
// into a short human label, derived purely from the persisted reaction state
// (the DELIVERY axis + CIRetries + Escalated) plus the configured ci_failed
// retry budget (the "N/M" denominator). "" means there is no reaction posture
// worth surfacing beyond the status pill; the label never re-states the pill
// verbatim. Escalated wins over everything: it is set only while CI is still
// failing and the session has been handed to a human.
//
// It reads the SAME axis the engine dispatches on (see react), and it has to:
// derived from the rolled-up status it went silent for exactly the sessions
// that most needed it explained, because a live agent waiting on a human
// outranks every PR state in Rollup — so a session mid ci-retry showed "ci
// retry 1/2" only while its agent happened not to be at a prompt.
func reactingLabel(d state.DeliveryState, ciRetries int, escalated bool, ciBudget int) string {
	switch {
	case escalated:
		return "escalated"
	case d == state.DeliveryCIFailed:
		return fmt.Sprintf("ci retry %d/%d", ciRetries, ciBudget)
	case d == state.DeliveryCIPending && ciRetries > 0:
		// A recovery prompt is in flight and CI is re-running.
		return fmt.Sprintf("ci retry %d/%d", ciRetries, ciBudget)
	case d == state.DeliveryChangesRequested:
		return "addressing review"
	case d == state.DeliveryMergeConflict:
		return "rebasing"
	case d == state.DeliveryApproved:
		return "ready to merge"
	case d == state.DeliveryReviewPending:
		return "awaiting review"
	}
	return ""
}

// formatAgo is the "how long ago" of a POINT in time, as concise as the age
// allows: "<1m", "5m", "3h", "2d" — one unit, never the remainder. Callers
// append "ago". A minute count inside an hours-old stamp ("10h51m") is
// precision nobody reads.
// Kept for legacy wire fields whose consumers append "ago". New consumers
// should use the raw timestamp with timefmt or the frontend TimeAgo component.
func formatAgo(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "<1m"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours())/24)
	}
}

func dataResponse(v any) protocol.Response {
	b, err := json.Marshal(v)
	if err != nil {
		return protocol.Response{OK: false, Error: err.Error()}
	}
	return protocol.Response{OK: true, Data: b}
}

// decodeArgs unmarshals Request.Args into v; absent args leave v zero.
func decodeArgs(raw json.RawMessage, v any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	return json.Unmarshal(raw, v)
}

// handleReload re-reads config.DefaultPath and applies it live. An invalid
// config is rejected: the old one keeps running.
func (d *Daemon) handleReload(ctx context.Context) error {
	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	// Label names are resolved against Linear, outside d.mu, so another writer
	// (a poll disable, a bulk edit) may save config.toml meanwhile. Remember the
	// bytes this candidate was built from and install it only if the file still
	// holds them; otherwise rebuild from the new file.
	var (
		nc   *config.Config
		tp   teamPolicyState
		memo labelMemo
	)
	for attempt := 0; ; attempt++ {
		before, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		nc, err = config.Load(path)
		if err != nil {
			return err
		}
		if err := nc.Validate(); err != nil {
			return fmt.Errorf("config invalid, keeping previous: %w", err)
		}
		// The team policy overlay goes on AFTER validation (hubpolicy.go).
		tp = overlayTeamPolicy(nc, d.hubDir())
		d.mu.Lock()
		prev := d.labelMemo
		d.mu.Unlock()
		var notes []string
		notes, memo = resolveLabelRefs(ctx, nc, nil, prev)
		for _, n := range notes {
			d.log.Printf("labels: %s", n)
		}
		d.mu.Lock()
		now, rerr := os.ReadFile(path)
		if rerr == nil && bytes.Equal(now, before) {
			break // keep d.mu: the swap below runs under it
		}
		d.mu.Unlock()
		if rerr != nil {
			return rerr
		}
		if attempt >= 2 {
			return fmt.Errorf("config.toml kept changing during reload, keeping previous; try again")
		}
	}
	old := d.cfg
	d.cfg = nc
	d.teamPolicy = tp
	d.labelMemo = memo
	d.cfgErr = "" // a validated config lifts the startup hold on polls
	if old.Linear != nc.Linear {
		d.lin = nil // key source / endpoint changed: re-resolve lazily
		d.viewerID = ""
	}
	// Rebuild the reaction notifier from the new [notify] table (the resolved
	// [reactions] config lives on d.cfg and is read live by the engine). The
	// webhook URL is re-resolved from its env-var name and never logged.
	d.notifier = notify.New(nc.ResolveNotify())
	// Rebuild the brain summarizer from the new [brain] table (P5.25): an
	// operator can enable/disable it or change model/timeout via reload. A now-
	// disabled or newly-unavailable brain drops back to generic templates.
	d.setBrainLocked(nc.Brain)
	d.setStatusAgentLocked(nc.StatusAgent)
	// Rebuild the flexible review provider catalog + per-kind clients from the new
	// config (the [[review.provider]] catalog, or legacy synthesis): enabling/
	// disabling a provider or changing its command/timeout/transports/fallback
	// takes effect live. A now-disabled or newly-unavailable pass leaves its seam
	// nil (that provider off). Under d.mu, like the brain.
	d.setReviewProvidersLocked(nc)
	if d.realNative && (!reflect.DeepEqual(old.Projects, nc.Projects) ||
		!reflect.DeepEqual(old.Sandbox, nc.Sandbox) ||
		old.TmuxSocketName() != nc.TmuxSocketName()) {
		// The native runtime captures both its config reference (for the project
		// registry) AND its tmux socket at construction, so recreate it whenever
		// the [[project]] set OR [tmux].socket_name changes. Rebuilding on a
		// socket change keeps the runtime's Alive/Adopt/Kill/Spawn on the same
		// server as d.tmuxClient's live send-keys/capture; without it a
		// socket-only reload would leave the observer reading the OLD server while
		// keys go to the NEW one.
		nat := newNativeRuntime(nc, d.home, d.lolaBin, d.linearKey, d.nativeLogf, d.ports, d.hookToken, d.knowledgeBrief)
		nat.SessionRecorded = d.sessionRecorded
		d.native = nat
	}
	// [remote] is compared exactly (config.RemoteConfig is comparable) so an
	// unrelated reload never touches a live listener. Applied AFTER the unlock:
	// rebinding loads the device identity and binds a socket, and doing that
	// under the lock every tick and every socket command takes would stall the
	// daemon for the length of a TLS listener's teardown. See reloadRemote for
	// why a change is a full rebind rather than an in-place mutation.
	// A hub join or leave changes whether a relay-only server should exist
	// without touching [remote], so the answer of Serves is compared too.
	remoteOld := old.Remote
	d.mu.Unlock()
	d.sshOnReload()

	joined := d.hubRelayJoined(nc.Hub)
	serves := nc.Remote.Serves(joined) || d.shareActive(joined)
	if remoteOld != nc.Remote || serves != d.remoteServes.Load() {
		d.reloadRemote()
	}
	// A share keeps the relay open (not idle) whichever way the phone switch goes,
	// so the loop never sees this as a leave: say the phone set changed, and
	// relayEntries (which honours the switch) is posted to the hub.
	if remoteOld.RelayOff != nc.Remote.RelayOff {
		d.hubRelayDirty()
	}
	d.hubRelayNudge()
	if bctx := d.shutdownCtx; bctx != nil {
		d.syncHookBridge(bctx)
	}
	d.syncWorkers(ctx)
	d.hubPolicyStale()
	d.hubNudge() // a join or leave edits [hub] and reloads: act on it now
	// Display names, dev commands and the project list feed the watched topics.
	d.watch.PokeGlobal(pokeSessionsAll | pokeProjects | pokeStatus)
	d.logf("", "config reloaded")
	// Always re-read the credential file, even when only the password changed.
	if err := d.syncWeb(); err != nil {
		return fmt.Errorf("config reloaded but web access is unavailable: %w", err)
	}
	return nil
}

// handleEnable flips a poll's Enabled flag, validates the whole config
// (which resolves the poll's [[project]] reference), saves, and applies live.
func (d *Daemon) handleEnable(ctx context.Context, name string, enable bool) error {
	if name == "" {
		return errors.New("poll name required")
	}

	// Edit the FILE, never the live config: d.cfg may carry the team policy
	// overlay, which must not be frozen into config.toml (config.Save refuses
	// it). The live flag is then flipped to match.
	if err := d.enablePollInFile(name, enable); err != nil {
		return err
	}

	d.syncWorkers(ctx)
	d.watch.PokeGlobal(pokeSessionsAll | pokeProjects | pokeStatus)
	verb := "disabled"
	if enable {
		verb = "enabled"
	}
	d.logf(name, "poll %s", verb)
	return nil
}

// enablePollInFile writes enable for poll name into config.toml (re-loaded
// from disk) and mirrors it onto the live config. It takes d.mu.
func (d *Daemon) enablePollInFile(name string, enable bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	live := d.cfg.PollByName(name)
	if live == nil {
		return fmt.Errorf("unknown poll %q", name)
	}
	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	fc, err := config.Load(path)
	if err != nil {
		return err
	}
	fp := fc.PollByName(name)
	if fp == nil {
		return fmt.Errorf("unknown poll %q in %s (reload first)", name, path)
	}
	fp.Enabled = enable
	if err := fc.Validate(); err != nil {
		return err
	}
	if err := fc.Save(path); err != nil {
		return err
	}
	live.Enabled = enable
	return nil
}

// handlePollOnce runs one tick now, mutually exclusive with the poll's
// ticker (a tick never runs twice concurrently for one poll). dryRun
// evaluates with zero side effects.
func (d *Daemon) handlePollOnce(ctx context.Context, name string, dryRun bool) (protocol.PollOnceData, error) {
	if name == "" {
		return protocol.PollOnceData{}, errors.New("poll name required")
	}
	d.mu.Lock()
	cfgErr := d.cfgErr
	d.mu.Unlock()
	if cfgErr != "" {
		return protocol.PollOnceData{}, errors.New(cfgErr + " (fix config.toml and run `lola reload`)")
	}
	// Register with the drain group so graceful shutdown waits for this
	// tick, and shield it from the shutdown cancellation like worker ticks.
	if !d.beginConnWork() {
		return protocol.PollOnceData{}, errors.New("daemon is shutting down")
	}
	defer d.connWg.Done()
	mu := d.tickMutex(name)
	mu.Lock()
	defer mu.Unlock()
	return d.tick(context.WithoutCancel(ctx), name, dryRun)
}

// leasedPorts is the session's port lease for the wire, nil without one.
func leasedPorts(r *portlease.Registry, id string) []int {
	if l, ok := r.Get(id); ok {
		return slices.Clone(l.Ports)
	}
	return nil
}
