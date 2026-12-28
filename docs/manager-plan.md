# Manager implementation plan

The four phases build on the existing Work store. Direct sessions and ordinary Linear dispatch remain available. See [Work](work.md) for setup and operating limits.

## 1. Ground manager decisions

- [x] Pin up to two configured repositories at enqueue time. Admit up to four explicit committed paths or directory listings per repository and relevant approved lessons.
- [x] Recheck manager scope, project settings and ticket revisions. Keep shell tools, pane output, working trees and automatic attachment of private files out of manager calls.
- [x] Include current review counts, worker status and progress, dependency links and linked Goal states. Display recent decisions and session summaries locally.
- [x] Compare two repositories in one request. Keep a visible receipt of the paths and pinned revisions without saving the raw attachments.

## 2. Connect existing workflows

- [x] Group duplicate inbox signals and show manager decisions, active work, prerequisites, project sessions, pull requests and worker reports in Overview.
- [x] Route eligible Linear matches into local drafts. Share validation and export reviewed steps to the existing Linear plan format. Preserve the existing release and Goal approval paths.
- [x] Open PR reviews, offer Best-of for linked Linear drafts and allow worker tasks and their requirements to seed tickets.
- [x] Preview and reconcile draft text manually in either direction after exporting to Linear. Support competing implementations for purely local tickets without requiring a Linear issue.

## 3. Automate repeated work

- [x] Provide implementation and verification steps, parallel repository drafts and existing plan duplication. Allow provider overrides per task.
- [x] Support splitting an existing draft in place, scheduled reports, attention-triggered reports and automatic planning of newly routed issues.
- [x] Pass accepted checkout revisions to dependent workers. Surface proposed follow-ups for human review from the worker's existing task and reporting channels.
- [x] Assemble accepted commits into a disposable multi-repository Docker check and record the result. A human accepts the parent separately.

## 4. Bound autonomous work

- [x] Limit automatic model requests by UTC day and concurrent Work launches by manager. Keep per-plan launch limits, project capacity, load and spending controls.
- [x] Permit ordinary dispatch for an explicitly trusted Linear label. Check scope and pause state at admission and again before claiming the issue. Record spawned sessions in the manager conversation.
- [x] Keep model output advisory. Require separate approval for Work starts, retries, acceptance and external publication.
- [x] Hold new launches at a per-manager threshold for recorded worker costs and offer revocable preapproval for a single retry after the user marks a stopped worker failed. No general approval can be inferred from a conversation or worker report.

### Choosing an autonomy level

These are suggested configurations. Each permission is independent, so enabling reports never grants launch rights.

| Role | Suggested setup | Human decision |
| --- | --- | --- |
| Assistant | Chat and local Watch | Ask for a plan and start each job |
| Coordinator | Route Linear matches to drafts and enable automatic planning with a daily limit | Review a plan before starting it |
| Supervisor | Add attention reports, a verification step and a worker limit | Resolve blockers and accept results |
| Limited autonomous dispatch | Configure a trusted Linear label on one polling repository | Control who can assign the label and review the resulting PR |

Use a separate test project to try label dispatch. It uses ordinary Linear automation, including any existing write-back or merge policy. The manager's worker limit applies only to Work launches.

### Boundaries

Manager calls share the daemon’s helper accounting. They have independent run counts but do not have separately metered dollar amounts. Worker spending thresholds use the usage ledger and can lag actual charges. Linear synchronization is explicit and limited to draft text. The check runner supports regular committed files in distinct repositories.

## Verification

Run the Work, config, gitrepo, CLI and daemon tests, including dry runs, graph validation, stale state, interrupted launches, scope exclusions, daily limits and idempotent intake. Run the Work UI tests and type checking, then the full suites. Exercise live provider, tracker and publishing paths only with deliberately configured test accounts.
