# Work in Lola

Use **Work** to decide what to do, **Code** to inspect a worker and **Git** to review the resulting changes. Managers, conversations and tickets belong to the daemon on the machine that owns your repositories. Start the daemon and add at least one project. You can leave Linear disconnected.

## First run

1. Open **Work** and add a manager. Choose one project, a selection, or all projects. All includes future projects. Exclusions take precedence, including an excluded stack's apps. Give the manager a short brief and choose Claude or Codex for its conversations. If your workspace defaults to OpenCode, choose one of those two explicitly. OpenCode can still run coding tasks.
2. **Send** asks a question. **Plan** requests one to four draft tasks or a clarification. You can also create a ticket yourself. A manager can see scoped ticket summaries and session status. It can use explicitly attached committed files, approved lessons, reported progress, review tallies and linked Goal states. Terminal output stays private.
3. Open a draft and edit the brief, project and acceptance criteria. Requesting a revision on a single draft updates it in place. If you edit it before the reply arrives, your changes win. If a manager or ticket changes while you type, check the latest revision before sending your draft. The manager's reply cannot authorize execution.
4. Review the children, prerequisites, providers and launch limit. **Start** authorizes the listed work, including delayed launches. Each executable task needs exactly one repository. A parent can span repositories. A stack can define scope, but select an app for execution.
5. Check **Needs you** for questions. Open the linked session for its conversation, changes, review, provider switch or existing best-of comparison. Switching a provider uses Code's normal permissions and context rules. It does not start a new ticket attempt.
6. Review each result and record evidence. Accepting a child releases eligible dependents. Record the final verification separately on the parent. Completing a ticket does not publish or merge a branch. Duplicate a plan to reuse the briefs and dependencies with fresh IDs, without carrying forward links, sessions or approvals.

## Profiles and handoffs

Choose **Lola** in the sidebar to set up the protected workspace manager. Select its scope before saving. It starts on demand and becomes the default conversation while active. Pause it or change its settings at any time. Its stable ID is `lola`. Existing managers keep their identities. The optional Brain helper still handles summaries independently. With Watch enabled, Lola displays new in-scope CI escalation and approved PR summaries for standalone repositories. These private notes never enter manager prompts or worker instructions.

Choose a recurring responsibility for each manager. Release watch tracks readiness across PRs, Security follows reported vulnerabilities, Delivery tracks cross-project blockers, Triage organizes intake, Quality follows recurring gaps and Architecture coordinates interface changes. Each suggests instructions and a read-only prompt. Choosing a profile leaves custom text intact and never enables a paid routine. The editor draws a local portrait while typing. After a 700 ms pause (1.2 seconds with instructions or appearance preferences) it requests the costume and motion automatically. Choose **Customize** to describe a look or gesture, or **Regenerate** for a fresh preview.

In a manager conversation, click **@** or begin a message with `@`, choose another active manager and review the message. **Ask** sends a single request to that manager and opens its conversation. Each conversation has a link back to the other. The receiving manager uses its own scope and history. No source attachments, tickets, previous messages or approvals are forwarded. Only a user can initiate a handoff.

## Using a manager

Open **Overview** from a manager conversation for waiting decisions, active tasks, prerequisites, project sessions, pull requests and recent decisions. **Draft from report** copies a worker's current task, blocker or summary to an editable follow-up. Verify the report before relying on it. A question and its ticket share an inbox entry. Open the ticket to reach its worker.

**Add project context** attaches approved project lessons and up to four paths per repository to the next message. Use **Compare with** to include a second project. The conversation records the selected paths and pinned commits. Use `.` for the root or `src/` for a directory listing. The daemon resolves the configured default branch once, preferring the local origin tracking ref. It reads committed regular text files up to 64 KiB and sends the first 8,000 bytes of each. It does not fetch or read working copies. Choose files suitable for the manager provider. An answer or proposed ticket may retain information from the excerpts. The model has no shell or file tools.

```sh
lola work chat manager-1 "Where does request validation live?" --context-project api --file . --file src/
lola work plan manager-1 "Add CSV export" --context-project api --file README.md --compare-project web --compare-file src/
lola work split manager-1 "Break this into reviewable steps" --ticket LOL-1
```

**Split into tasks** preserves the original draft and asks for two to four dependent subtasks. A new ticket can also use **Implement, then verify** or **Parallel changes across repositories**. Both workflows produce editable drafts without a model call. Assign providers on each child. Start approves the displayed tasks. A verifier receives accepted checkout commit IDs when available. It must report missing revisions. Its read-only brief is an instruction, and the worker retains the project's normal execution permissions. Changes in separate repositories still need combined testing.

## Comparing and checking work

Choose **Compare Claude and Codex locally** for one repository without a Linear link. Review both drafts and start them as a plan. Send the attempts to review with evidence, or mark an unavailable attempt failed. Choose a reviewed winner on the parent. Lola rechecks the reviewed revisions and keeps both checkouts. Selection never merges, publishes or kills a session. Duplicate the comparison to try another round.

For two to four distinct repositories, accept each child after committing the changes. While the parent is running, use its current revision to run an independent check. Supply a local image pinned by digest and a command you trust. For example, with the image reference in `CHECK_IMAGE` and two projects named api and web, run

```sh
lola work check LOL-1 --rev 9 --image "$CHECK_IMAGE" --command 'sh api/test-integration.sh web'
```

The check copies the accepted commits into project folders under `/workspace`. Each repository may contain up to 50,000 regular files and 256 MiB. Symlinks and submodules are refused. The container runs offline for up to three minutes with disposable copies, no Git metadata and no host working tree. A private ticket receipt records the revisions, command, image, result and up to 4,000 trailing characters of output. Keep secrets out of commands and logs. Inspect the receipt and accept the parent yourself.

## Automations and alerts

Open **Work → Automations** to see managers with watches, scheduled checks, incoming plans or alert sources. Choose a new or existing manager, pick a starting point, then review the scope, triggers, prompt and budget before saving. Selecting an existing manager for a schedule, CI or Security adds an independent report. Choose **Edit → Independent reports** to add, pause or remove up to eight named reports. Each has its own prompt, trigger, clock and optional Dependabot data. Reports run one at a time and share scope, conversation context and the manager’s daily budget.

**List** shows the next expected check. **Week** and **Day** show upcoming checks in local time. Estimates assume the desktop and daemon share a time zone. **History** tracks queued, running, completed and failed reports and Linear intake plans. Older reports without outcome data appear as recorded. Select an entry to open its manager conversation.

The setup preview shows upcoming times, current scoped session alerts and overlapping watchers without querying GitHub, Linear or a model. These are examples of the available inputs. They do not predict model output or replay past events.

**Work → Tickets** groups parent tickets by Active, Closed or All, with search, manager and sort controls.

**Review Dependabot alerts** starts a Security draft with weekday checks at 06:00. You can also enable **Include open Dependabot alerts** under Default report. The daemon uses its authenticated GitHub CLI to read [existing open Dependabot alerts](https://docs.github.com/en/rest/dependabot/alerts#list-dependabot-alerts-for-a-repository) during reports, including Run once. The account needs read access to Dependabot alerts on the selected repositories. The report sends alert numbers, package names, severity and advisory IDs to the configured provider. The reader does not scan files, change alerts or start workers.

Each report allows 20 seconds for up to 12 distinct configured repositories and includes at most the newest 10 open alerts per repository. Missing access, missing repository configuration, truncation and skipped reads mean incomplete coverage. Even an empty response cannot establish that a repository is safe. With this source enabled, each eligible scheduled report uses a model call even when local observations are unchanged. Daily limits still apply.

## Choosing what runs automatically

In manager settings, **Session notifications** controls local copies and optional attention reports. **Default report** supplies the shared read-only prompt for scheduled and attention reports. Save a prompt with both triggers off to run it manually from **Work details → Run once**. Linear planning works without a report prompt. **Run limits** applies to automatic manager calls and **Worker limits** applies to coding sessions.

- Leave Watch and routines off to use a manager on demand. **Watch project sessions** is opt-in. Five managers watching the same project share one session observation but can log five conversation entries. Each enabled event report can make a separate paid call. Use **Needs you** for one shared inbox.
- **Run the prompt when sessions need attention** requires Watch and a daily limit. The daemon groups alerts while busy and waits at least 15 minutes after setup or the last routine. An event report can run without a recurring schedule. Pausing or editing the manager clears pending alerts.
- Under **Report on**, choose **CI failures only** for a release manager. This uses the daemon’s CI verdict for tracked session PRs. A failing head triggers once until recovery or a new head. Other alerts remain visible locally. The filter only affects event reports. A schedule still checks all scoped changes.
- **Run the prompt on a schedule** offers daily or Monday–Friday checks. Use **+ Add time** for up to eight distinct local times on the daemon host. After sleep Lola checks missed times once for the current day. Saving or resuming starts from now. The first check and changed observations use a model call. Unchanged checks stay local unless Dependabot is enabled. Event and scheduled reports share the prompt, last check and budget.
- **Custom interval** preserves elapsed-time schedules of 15 to 10080 minutes. A 1440-minute interval follows the last check. Choose **Daily** for a fixed clock time across daylight saving changes.
- With the CLI, use `--report-at 06:00,16:00 --weekdays-only` instead of `--interval`, and `--on-ci` instead of `--on-attention` for CI-only alerts. Supply `--routine` for reports and both `--watch` and a positive `--daily-runs` for alerts.
- **Plan incoming Linear issues** allows one planning request on a new routed draft. The issue description goes to the configured provider. A busy manager or exhausted budget leaves the draft for manual review. Planning never grants a worker permission to run.
- **Automatic runs per UTC day** counts queued scheduled reports, attention reports and incoming plans, including failed attempts. Manual requests and coding sessions are separate. Editing settings does not refill the budget. The worker cap limits concurrent Work launches and slot-holding Work sessions across this manager's plans. Ordinary Linear dispatch and manual Best-of use their own existing capacity rules.

**Daily worker budget** or `--worker-usd` holds new launches at the recorded cost of the manager’s Work attempts for the local calendar day. Usage estimates can lag or be unavailable. Running sessions continue. This excludes manager calls, ordinary Linear dispatch, and sessions linked manually. Zero disables the threshold.

For a standalone draft with two launches available, you can authorize **Retry once** before starting. Marking the stopped worker failed queues a second attempt at the original base. Pausing or editing the manager, sending the result to review or choosing **Revoke retry** clears unused retry permission. A missing worker alone never triggers a retry.

### Linear routing

For a standalone polling repository, copy the manager ID from Overview into the project's config and reload. The manager must include this project.

```toml
# Within the existing [[project]] table
work_manager = "manager-1"
# Optional. Only enable for a label whose assignment you trust to start work.
# work_auto_label_id = "linear-label-uuid"
```

Without a manager configured the poll behaves as before. With one configured, a new eligible match is routed into Work as a linked draft. A paused or unavailable manager holds the match. A dry run writes nothing. Later edits require explicit reconciliation. A separate poll on another repository still follows its own rules.

For a linked draft, run `lola work sync LOL-1 --rev 4` to compare local and Linear text. For an exported child, include `--issue ENG-42` on both commands. The sub-issue must belong to the linked parent. Repeat the command with `--apply pull --review VALUE` to replace local text, or `--apply push --review VALUE` to replace Linear text. Use the preview’s Review value. Sync rereads the issue before writing and refuses a changed preview. Linear and local writes are separate, so check both sides after an interruption or concurrent edit. Sync covers titles, descriptions and exported child acceptance criteria. It never syncs states, dependencies or approvals.

The optional label ID permits ordinary dispatch for a new eligible issue carrying that label, including the normal PR, Linear write-back and Best-of rules. The manager records the resulting sessions. The label cannot release an issue that already has a Work ticket. Manual actions remain available. **Best of Claude and Codex** on a linked standalone draft starts two attempts for the original Linear issue and opens their comparison. Link the chosen worker separately.

To transfer a single-project draft with subtasks into the existing Linear planner, export its reviewed revision. For linked tickets use the linked issue UUID. Check the JSON and target poll before applying. Applying creates Linear sub-issues and can trigger polls. The local plan remains separate. Do not start it as well.

```sh
lola work export-plan LOL-1 ENG-42 --rev 3 > reviewed-plan.json
# After reviewing the file
lola plan ENG-42 --file reviewed-plan.json --project api --apply
```

## Example with two repositories

Give a delivery manager access to `api` and `web`. Ask it to add an export endpoint, add a browser download action, then verify both. Put the API and UI tasks in parallel if they agree on the response contract. Make verification depend on both. Each agent has its own checkout at the approved base commit. **A dependency orders work, it does not combine branches.** Give the verifier the candidate commits or bring them together in a test environment and record the result. If one implementation fails, fail only that ticket, stop the old worker and retry it. An observed change to a reviewed commit reopens the relevant work and invalidates completed dependent checks. Lola holds dependent work when it cannot read the reviewed revision. Keep the corresponding sessions and checkouts until verification is complete. Uncommitted edits require manual inspection.

## Terminal

Press **W** from the cockpit or project list for the terminal overview. The CLI uses the same daemon and request IDs. Substitute your project names and the IDs and revisions returned by Lola.

```sh
lola work manager create Delivery --project api,web
lola work chat manager-1 "Which workers need input?"
lola work plan manager-1 "Add CSV export to the API and web client"
lola work list
lola work show LOL-1
lola work ticket create "Verify CSV headers" --manager manager-1 --project api \
  --brief "Add a regression test for the header row" --criteria "The export tests pass"
lola work list --json
```

To launch after review, use `lola work start LOL-1 --rev 3 --request export-approval-1` with the current root revision. A stale revision is rejected. Reuse a request ID only for the exact same request. For less common actions, `lola work change` accepts a JSON change or reads it from standard input with `-`. For example, `lola work change '{"op":"pause","managerId":"manager-1","rev":1}'` pauses a manager at revision 1.

## Boundaries and recovery

- **Costs.** Chat, planning and enabled routines invoke the configured provider. Each distinct custom avatar preview can send the draft name, standing instructions and optional appearance preferences to the manager provider before saving. These calls are outside the routine limit. Cancel discards the edit but cannot undo a provider call. Built-in templates keep their original art unless customized. Enable local session copies explicitly in manager settings or with `--watch`. Watch reports attention changes without model calls. Uncheck **Watch project sessions** or create with `--watch=false` to opt out. Scheduling is off by default. Routines run every 15 minutes to seven days while the daemon is active. Missed intervals coalesce into one run. After the first scheduled call, unchanged project settings, ticket revisions and session statuses skip the call. A manual run bypasses that check. A routine posts a reply and cannot approve work. Pause stops new launches and clears pending manager turns. Existing workers continue. Cancel a ticket to withdraw queued approvals.
- **Workers.** Each new attempt gets a separate `lola-work/` branch and tmux session. Lola pins the locally available origin branch tip at approval, falling back to the local branch. Fetch before approving if necessary. Project and global capacity limits apply, with at most two active children per plan. The default limit of four launches includes retries. It is a count, not a spending cap. The worker receives instructions to keep changes local. Its actual access depends on the configured runtime, sandbox and repository hooks. Work branches are excluded from Lola's automatic merge queue.
- **Integrations.** Follow a live session to observe existing work. A Linear issue promoted from the picker follows its matching worker. Remove that reference explicitly to start separate local work. PR, preview, checklist and review references provide context. They do not authorize external changes. An eligible standalone draft can be handed to [Goals](workspace-goals.md), which retains its own authorization, Docker and acceptance gates. Choose **Return to draft** on the ticket to cancel an unstarted Goal and retain its history. For a running Goal, cancel it in Goals first and wait for its workers to stop.
- **Phone.** Paired devices with read access receive ticket titles, structure, status and recent session activity. Private instructions, ticket briefs, evidence and manager chat stay local. Open the worker to reply with the existing session permissions. Plan approval and changes to Work are local.
- **Read-only mode.** Restart the daemon with `LOLA_WORK_READ_ONLY=1` to stop manager turns, launches and ticket edits while retaining history and access to Code. Review existing queues before resuming.
- **Storage.** The daemon atomically replaces a versioned snapshot at `$LOLA_HOME/state/work.json` (normally `~/.lola/state/work.json`). It contains private conversation history, decisions, request IDs, launch intents and receipts. Keep backups private. Use `lola work list --json` for the listing and `lola work show ID --json` for details. Stop the daemon before restoring a backup. Never replay an approval based only on an older snapshot.
- **Interruption.** If the daemon stops during a launch, it looks for the recorded worker on restart. An uncertain launch blocks for inspection. Check Code, the branch and the retained worktree before retrying. A surviving terminal that Lola can only identify as a shell or orphan still blocks a retry until you stop it. An interrupted paid turn requires an explicit new request. An unreadable snapshot disables Work and preserves the file for recovery.

See [Drawing and animating a Lola manager](lola-characters.md) for the visual style, joint conventions and checklist for adding a role.
