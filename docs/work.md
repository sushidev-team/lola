# Work in Lola

Use **Work** to decide what to do, **Runs** to inspect a worker and **Git** to review the resulting changes. Managers, conversations and tickets belong to the daemon on the machine that owns your repositories. Start the daemon and add at least one project. You can leave Linear disconnected.

## First run

1. Open **Work** and add a manager. Choose one project, a selection, or all projects. All includes future projects. Exclusions take precedence, including an excluded stack's apps. Give the manager a short brief and choose Claude or Codex for its conversations. If your workspace defaults to OpenCode, choose one of those two explicitly. OpenCode can still run coding tasks.
2. **Send** asks a question. **Propose** offers tasks for review in **Needs you**. **Plan** creates one to four local tasks in **To do** or asks for clarification. You can also create a ticket yourself. A manager can see scoped ticket summaries and session status. It can use explicitly attached committed files, approved lessons, reported progress, review tallies and linked Goal states. Terminal output stays private.
3. Open a **To do** ticket and edit the brief, project and acceptance criteria. Requesting a revision on a single draft updates it in place. If you edit it before the reply arrives, your changes win. If a manager or ticket changes while you type, check the latest revision before sending your draft. Tickets wait for you to start them unless you enable a matching [ticket rule](#ticket-rules).
4. Review the children, prerequisites, providers and launch limit. **Start** authorizes the listed work, including delayed launches. Each executable task needs exactly one repository. A parent can span repositories. A stack can define scope, but select an app for execution.
5. Check **Needs you** for questions. Open the linked session for its conversation, changes, review, provider switch or existing best-of comparison. Switching a provider uses the session’s normal permissions and context rules. It does not start a new ticket attempt.
6. Review each result and record evidence. Accepting a child releases eligible dependents. Record the final verification separately on the parent. Completing a ticket does not publish or merge a branch. Duplicate a plan to reuse the briefs and dependencies with fresh IDs, without carrying forward links, sessions or approvals.

## Workspace manager

Choose **Lola** in the sidebar if you want one conversation for triage across projects. Setup is optional. When active, Lola is the default conversation. You can rename or pause it. Its ID stays `lola`, and other managers keep their own settings and conversations.

Start with the prefilled instructions. **Workspace default** follows the agent set on the daemon and shows its name when available. If it’s OpenCode, choose Claude or Codex for this manager. Project workers keep their own agent settings. Choose only the projects Lola should see. **All projects** includes future projects. Leave memory empty until you have a recurring preference, such as “Flag blocked releases first.”

**On demand** means saving the manager schedules no checks. Try asking “Which releases are blocked, what decision do you need from me, and what can wait?” Use **Propose** to get suggested tasks in **Needs you**. Add an automation when you want a recurring check. Enable web search or dependency alerts only if a check needs them.

Use the same manager for checks that share a conversation and project access. For example, Lola can summarize open work and highlight blocked releases in the same projects. For competitor research about one product, a separate manager lets you limit project access to that product, keep its findings together and give it its own daily run limit.

The optional Brain helper handles summaries independently. With **Show session alerts in chat** enabled, Lola also displays new in-scope CI escalation and approved PR summaries for standalone repositories. These private notes never enter manager prompts or worker instructions.

## Profiles and handoffs

Choose a recurring responsibility for each manager. Release watch tracks readiness across PRs, Security follows reported vulnerabilities, Delivery tracks cross-project blockers, Triage organizes intake, Quality follows recurring gaps and Architecture coordinates interface changes. Each profile suggests standing instructions and a prompt for the **On a schedule** template. Choosing a profile leaves custom text intact and never starts a routine. The editor draws a local portrait while typing. After a 700 ms pause (1.2 seconds with instructions or appearance preferences) it requests the costume and motion automatically. Choose **Customize** to describe a look or gesture, or **Regenerate** for a fresh preview.

In a manager conversation, choose **@ Manager** or begin a message with `@`, choose another active manager and review the message. **Ask** sends a single request to that manager and opens its conversation. Each conversation has a link back to the other. The receiving manager uses its own scope and history. No source attachments, tickets, previous messages or approvals are forwarded. Only a user can initiate a handoff.

## Using a manager

Open **Overview** from a manager conversation for waiting decisions, active tasks, prerequisites, project sessions, pull requests and recent decisions. **Draft from report** copies a worker's current task, blocker or summary to an editable follow-up. Verify the report before relying on it. A question and its ticket share an inbox entry. Open the ticket to reach its worker.

Type `#` in your message or choose **# Project** to search the manager’s projects. Select one to attach its approved lessons, then click its name to add up to four paths. Type `#` again or choose **# Compare** to include a second project. The conversation records the selected paths and pinned commits. Use `.` for the root or `src/` for a directory listing. The daemon resolves the configured default branch once, preferring the local origin tracking ref. It reads committed regular text files up to 64 KiB and sends the first 8,000 bytes of each. It does not fetch or read working copies. Choose files suitable for the manager provider. An answer or proposed ticket may retain information from the excerpts. The model has no shell or file tools.

```sh
lola work chat manager-1 "Where does request validation live?" --context-project api --file . --file src/
lola work propose manager-1 "Suggest compatibility checks for this release" --context-project api --file go.mod
lola work plan manager-1 "Add CSV export" --context-project api --file README.md --compare-project web --compare-file src/
lola work split manager-1 "Break this into reviewable steps" --ticket LOL-1
```

**Split into tasks** preserves the original draft and asks for two to four dependent subtasks. A new ticket can also use **Implement, then verify** or **Parallel changes across repositories**. Both workflows produce editable drafts without a model call. Assign providers on each child. Start approves the displayed tasks. A verifier receives accepted checkout commit IDs when available. It must report missing revisions. Its read-only brief is an instruction, and the worker retains the project's normal execution permissions. Changes in separate repositories still need combined testing.

## Find and edit tickets

Open **Work → Tickets** and choose **List** or **Kanban**. Lola remembers your layout on this device. Both views share **Active**, **Closed** and **All**, search by ID, title or label, and filters for assignee and project. Counts cover top-level tickets. Subtasks stay with their parent.

In **List**, hover over a **To do** row or tab to its first control. If the ticket can start, **Start** replaces the ID on the left. Review the worker details before confirming. Click the title to open the ticket.

**By status** puts higher priorities first within each collapsible group. Choose **Priority first**, **Recently updated** or **Newest first** to sort across groups. In **Kanban**, sorting applies within each status column. Expand a card’s subtask count to open individual tasks.

Drag a card to a highlighted column or use its status menu. Dragging to **In progress** opens the worker confirmation. Lola asks for evidence before completing work. Additional targets such as **Mark done** appear below the board when the current view hides that column. Press **Esc** to cancel a drag. Queued and blocked states follow worker activity.

Open the ID or title for the brief, criteria, history and linked sessions. **View original suggestion** takes you back to the proposal when available. Step through the filtered list with **Previous ticket** and **Next ticket**. Back returns to your filters and scroll position.

For a **To do** ticket, click the title, description or acceptance criteria to type directly. Select text for formatting, including headings, lists, quotes and code. Use **⌘B** for bold and **⌘I** for italics. Click outside the document or press **⌘Enter** to save. **Enter** also saves the title. **Esc** discards your unsaved edits. If the ticket changed elsewhere, compare the saved text before choosing which version to keep. Use **More ticket actions → Ticket settings** for references, dependencies and launch limits.

For a single unstarted ticket, use the arrow beside **Start 1 session** to choose a coding agent. **Start** shows the agent, base branch, environment and launch budget before you confirm. The info button explains permissions and possible charges. **Properties** shows the ticket’s assignee and, for automated work, the delivery rule.

In **Activity**, each launch has one row with the agent, status and branch. Use **Open session** to continue with the agent. Expand the row for the launch history, review tools and agent switching. Each retry has its own row, and failures stay visible when the history is closed.

Click a property in the list, on a card or in the **Ticket properties** panel to change it. The checkmark on the right shows the current selection. Hover over a row or focus its controls to find the agent and add labels. Hover over a shortened title to read it in full. Manage Goal-owned tickets from their Goal.

- **Assignee** is the manager responsible for the ticket. Reassign an unstarted, standalone **To do** ticket to an active manager with access to all its projects. Subtasks share their parent's manager.
- **Project** can change on an unlinked, unstarted standalone ticket in **To do**. Pick a repository in the assignee's scope.
- **Agent** runs the coding session. Use the project default or choose Claude, Codex or OpenCode. You can change it on an unstarted **To do** ticket without children, including a subtask while the plan is still in **To do**.
- **Priority** and **Labels** stay editable during and after work. A ticket can have up to 20 labels.
- **Status** offers the actions available for that ticket. Starting work still requires confirmation and completing work still requires evidence. If someone changes a ticket while you edit it, review the new version before trying again.

## Ticket rules

Keep the manager that owns the tickets. A **ticket rule** lets that manager start its own **To do** tickets in one project. You can apply it to existing work, future work or tasks produced by a recurring check.

1. Open a **To do** ticket and choose **… → Automate similar tickets**. Lola fills in the manager, project and labels. You can also open a manager’s **Ticket rules** from **Work & managers** in workspace or project settings.
2. Select one repository. A stack app can run independently. Selecting it leaves the other apps outside this rule. Match **All of these labels** or **Any of these labels**. Lola uses exact, case-sensitive local labels. **All eligible tickets** includes unlabelled work and is available only for local workers.
3. Choose how far the worker can go. The permission comes from the saved rule. A label, a prompt or an agent’s confidence alone grants no permission.
4. Review the matching tickets, set **Runs per day** and **Max workers**, then select **Enable rule**. New rules start off. Saving checks the worker’s repository, branch, agent and environment. Confirm the current tickets and permission. If the selection changed, review it again.

| Action | What happens |
| --- | --- |
| **Start a worker** | Queue a coding session with instructions to keep the changes local. |
| **Open a pull request** | The worker can push its assigned branch and open a PR for review in the configured GitHub repository. |
| **Merge after checks** | Also let Lola merge a verified PR that edits only files you list, one exact repository-relative path per line. |

For a dependency update, for example, require both `Dependencies` and `Approved` in the relevant project. Start with **Open a pull request** and **Max workers** set to 1. To allow automatic merging later, list the existing files the patch may edit, such as `package.json` and `package-lock.json`. Added, renamed or deleted files and changes outside that list need review. A merge still requires a successful CI job, required checks and reviews, an up-to-date branch, a clean matching checkout and team permission. If a check cannot be verified, Lola waits. These conditions apply to Lola’s merge action. The worker’s actual access depends on its credentials and runtime.

For unattended CVE fixes based on verified repository alerts, use [unattended dependency fixes](#unattended-dependency-fixes). For other recurring work, choose **Create Lola tickets · To do** in the automation’s results and select ticket labels. Only the labels you configure are applied. A model cannot assign itself permission by suggesting labels. Keep untrusted sources on **Propose tasks for review**.

Rules pick up unstarted standalone tickets with a brief, acceptance criteria and one project. Linked issues, plans, comparisons, previous attempts and tickets set to **Manual only** stay out. If two rules match, the ticket waits. Lola queues one match per manager per pass, highest priority first. Each queued ticket uses one run in addition to the report that created it. **Max workers** and project and workspace limits control concurrent sessions.

Select **Start manually only** on a new ticket or use **Ticket rules** in an unstarted ticket’s properties to opt out. Editing or pausing a manager withdraws outstanding permissions. Queued automatic tickets return to **To do** for manual start. Running sessions continue and already submitted merge requests may complete.

## Review proposed tasks

Use **Propose** in a manager conversation or turn on **Propose tasks for review** for a report. A manager can offer up to four independent tasks in one response. It can also report that nothing needs action. For a report you kept in chat, **Propose follow-ups** asks for suggestions from that particular reply in one more model call. It does not fetch the sources again. This shortcut is available for new reports since the last settings change.

Review suggestions in the conversation, **Automations → Results** or **Work → Needs you**. Expand report sections and sources for more detail. Use the arrow beside a task to preview its **Brief**, **Criteria** or **Evidence**. Choose **Show full** to read the rest or click the title to edit the repository, title, brief and acceptance criteria. Each suggestion stays in the inbox until you decide.

- **Add to Lola** saves one local ticket in **To do** with the complete brief and criteria. A rule for **All eligible tickets** can start local work on it.
- **Add all to Lola** saves two to four eligible tickets from one reply together. The count excludes suggestions that need individual review, such as a matching ticket or an unconfirmed Linear submission. If any selected task is no longer valid, Lola saves none of the batch. The conversation links to each new ticket.
- The **Linear** icon opens **Preview Linear issue**. It shows the team, optional project and exact issue text from the selected repository and your edits. Check for sensitive content and matching issues, then choose **Create Linear issue**. Only the title, brief and criteria go into the issue. The submission creates no local draft and adds no labels or assignments. Your existing Linear polling rules can still pick up the issue. If the result is uncertain, refresh Work and retry the same proposal so Lola can check its reserved issue ID.
- **Dismiss** records your decision. Repeated titles for the same manager and repository are suppressed while pending. A recurring report also skips an identical title and evidence after a decision. A differently worded suggestion may still be a duplicate.

### Start selected tickets

**Start work** asks for local work only. A finished session can produce an audit or a local patch without opening a pull request. Open **Overview** in Runs to see the ticket brief, the requested delivery mode and a link back to the ticket. The conversation keeps the original instructions.

To publish from an existing **To do** ticket, set a [ticket rule](#ticket-rules) before launching it. Saving a new rule cannot give an earlier session permission to publish or merge.

Once you decide on every suggestion in a reply, choose **Start all** in the conversation. The button reads **Start remaining** for a subset or **Start work** for one ticket. Uncheck any tasks you want to leave in **To do**. Check each repository, branch, agent and runtime before confirming **Start work**.

You can select up to four independent **To do** tickets with the same active assignee. Each needs a brief, criteria and one repository, with no linked work, subtasks or previous sessions. Lola skips tickets marked **Unsaved** until you save or discard your edits. If the manager or any selected ticket has changed, Lola queues none of them. Otherwise each receives approval for one session. Tickets stay **Queued** until capacity is available. To start one before deciding on every suggestion, open its ticket.

## Comparing and checking work

Choose **Compare Claude and Codex locally** for one repository without a Linear link. Review both drafts and start them as a plan. Send the attempts to review with evidence, or mark an unavailable attempt failed. Choose a reviewed winner on the parent. Lola rechecks the reviewed revisions and keeps both checkouts. Selection never merges, publishes or kills a session. Duplicate the comparison to try another round.

For two to four distinct repositories, accept each child after committing the changes. While the parent is running, use its current revision to run an independent check. Supply a local image pinned by digest and a command you trust. For example, with the image reference in `CHECK_IMAGE` and two projects named api and web, run

```sh
lola work check LOL-1 --rev 9 --image "$CHECK_IMAGE" --command 'sh api/test-integration.sh web'
```

The check copies the accepted commits into project folders under `/workspace`. Each repository may contain up to 50,000 regular files and 256 MiB. Symlinks and submodules are refused. The container runs offline for up to three minutes with disposable copies, no Git metadata and no host working tree. A private ticket receipt records the revisions, command, image, result and up to 4,000 trailing characters of output. Keep secrets out of commands and logs. Inspect the receipt and accept the parent yourself.

## Automations and alerts

Open a manager and select **Settings** to choose its agent, project access, instructions, memory and limits. Under **Capabilities**, allow web search or access to dependency alerts. GitHub Dependabot is the current alert source. The setting does not include update pull requests from other bots.

**Show session alerts in chat** adds a short note and a link to the session when a project in scope needs input, has failed checks, receives a change request or encounters a merge conflict. The manager skips additional notes for sessions already linked to its tickets. This preference does not run an agent, copy a transcript or create a task. To have an agent investigate these events, choose **Session needs attention** as an automation trigger. Both options work independently.

Select **Automations** in the same header. Each row shows the trigger, result and status. Select a row to edit, pause or remove it. **All automations** in the header returns to this manager’s list and keeps your edits. The top bar shows where Back or Escape will take you. Use **Add automation** to choose a template or **Start from scratch**. The first visit shows these choices immediately. Changes to both tabs take effect together when you save.

For each report, give the automation a name, edit the prompt, choose a **Trigger** and set **Follow-up tasks**. **Inputs** always includes project activity. Select **Web search** or **Dependency alerts** to include those sources. Only automations that request an input use it. A template can preselect access for a new manager. For an existing manager, select a locked input to open its permission. Allow it and choose **Back to automation** to return to the same draft. Turning off access puts affected automations on hold, including **Run once**. They keep their prompts and triggers. Restore access or remove the input to run them again. Older managers keep their existing choices.

**Work → Automations** lists all managers with automations. Choose **Manage** for one manager’s list or select an individual automation to edit it. Use **New automation** and select **Lola · Set up workspace manager** to set up Lola and its first automation together. A manager can run up to nine report automations, one at a time. They share project scope, conversation context and the daily run limit. Linear intake planning has its own trigger and shares that limit.

**Results** shows reports, sources and related suggestions. **List** shows the next expected check. **Week** and **Day** show upcoming checks in local time. Estimates assume the desktop and daemon share a time zone. **History** tracks queued, running, completed and failed reports and Linear intake plans. Older reports without outcome data appear as recorded. Select an entry to open its manager conversation.

The schedule preview shows upcoming times, current scoped session alerts and overlapping watchers without querying GitHub, Linear or a model. **Check destination** separately reads the configured Linear team and project. These are examples of the available inputs. They do not predict model output or replay past events.

### In-app notifications

In the desktop app, choose **Settings → Notifications → Managers**. The choice is saved immediately on this Mac. **Preview notification** displays a sample without starting an agent. The desktop notification and Slack settings are independent.

- **All manager updates** shows new replies and reports as well as requests for your attention. This is the default.
- **Needs you only** shows proposals, questions, errors and tickets that need review or are blocked or failed.
- **Off** hides manager pop-ups and the avatar cue on the Work switch. Open **Needs you** to review outstanding items at any time.

When an update arrives outside the current conversation, the manager’s avatar appears with a shortcut to the message, ticket or review. Multiple proposals from a run open **Needs you** together. **Review** opens the suggestion without creating anything. Session notes alone do not trigger pop-ups. Returning after a restart does not replay old conversations. Use an updated daemon for notifications outside Work.

### Recurring checks

| Starting point | What to configure | What to look for |
| --- | --- | --- |
| **Review dependency alerts** | Select the repositories. Change **Trigger** to **Daily** for weekend coverage. | Open GitHub alerts, missing access and specific fixes to verify. |
| **Track releases** | Replace the placeholder with your software and installed versions. Select **Web search** under **Inputs**. | New versions, breaking changes and verification tasks. There is no automatic inventory of installed dependencies. |
| **Watch competitors** | Describe your product and customers in the prompt. Select **Web search** under **Inputs**. The agent discovers competitors and revisits known ones. | New alternatives, pricing or feature changes with sources, and experiments worth testing. |

### Choose what happens after a check

Set **Results → Follow-up tasks** separately for each automation. The three monitoring templates start with proposal review. Find reports in **Results** and the manager conversation.

| Result | On a scheduled or event run |
| --- | --- |
| **Report only** | Save the summary without creating tasks. |
| **Propose tasks for review** | Offer up to four suggestions in **Needs you** for you to edit, create or dismiss. |
| **Create Lola tickets · To do** | Create up to four local tickets. Optionally add labels for [ticket rules](#ticket-rules). |
| **Create Linear issues automatically** | Publish up to four issues in the checked team and optional project. Existing Linear polls may start workers. |
| **Queue Lola workers** | Create and queue up to four tickets for one project. Each worker gets one attempt and instructions to keep changes local for review. |
| **Open a dependency fix PR** | Queue up to one worker to fix eligible Dependabot alerts and open a pull request. You decide when to merge. |
| **Merge dependency fixes after checks** | Also authorize Lola to merge that pull request once checks and review requirements pass. |

Automatic creation and worker modes require a schedule or event trigger, a daily run limit and confirmation when saving. Review every automation in the confirmation. Manager-generated tickets and issues can contain sensitive or misleading information from any source in scope. Use proposal review for sensitive projects or untrusted inputs.

For Linear, choose one standalone repository under **Linear destination** and select **Check destination**. If the destination changes or creation cannot be confirmed, check **Needs you**. Lola does not automatically resubmit an interrupted batch.

For any **Start work automatically** option, set **Max workers**, choose a single **Worker project** with a default branch and select **Check worker**. Review the repository, branch, coding agent and runtime (**Host** or **Docker**). This checks local settings only. Verify permissions, credentials and CI separately. Check the worker again if the project settings change.

### Try an automation

Manual runs can call a paid provider outside **Runs per day**. The button depends on the selected result.

- **Run once** runs a report or requests proposals for review.
- **Run once for review** tests automatic Lola or Linear creation. Suggestions go to **Needs you**. Decide on them there. Automatic creation skips titles already offered by a report for this manager and repository, including these test suggestions.
- **Preview run** shows which tasks a worker automation would queue. It creates no pending proposals, tickets, sessions or pull requests. The schedule stays active and the same findings remain eligible on the next run.

### Web research

**Search the web** runs a separate research step with the manager’s Claude or Codex provider. Enable web access for that provider. If Lola cannot confirm a completed search or parse the source list, the run fails without creating tasks. Each automatic web run counts once against the daily limit and can use two model calls. The web agent searches again on every run, even when local project activity is unchanged.

Use only public information in the prompt. The search step receives the prompt, date and up to 36 previously found names for this automation since the last settings change. These can appear in searches. Keep private details in the manager’s standing instructions. Lola supplies scoped project context, alert data and previous summaries only to the manager analyzing the results. Check the original sources before relying on a finding. The first search establishes a baseline. Later results mark names missing from the recent list as **New**, regardless of when the product launched.

Older fixed URL checks remain suspended until you select **Remove old URLs** in the automation. Replace the old instructions with a research prompt, include web results and save.

### Dependency alerts

**Review dependency alerts** starts a Security draft with weekday checks at 06:00. For a custom report, allow **Read dependency alerts** in manager settings and choose **Dependency alerts** under **Inputs**. The daemon's GitHub CLI account needs permission to read [open Dependabot alerts](https://docs.github.com/en/rest/dependabot/alerts#list-dependabot-alerts-for-a-repository) on the selected repositories. This input reads existing alerts without scanning files or changing alerts.

Outside the two dependency PR modes, Lola counts open alerts across all pages by severity. The provider receives up to 4 KiB per repository, with critical and high alerts first. Details include alert numbers, package names, manifest paths, advisory IDs and first patched versions when available. A shortened list of examples still includes the full counts.

Each report allows 20 seconds for up to 12 repositories. A read that fails or exceeds 8 MiB, 100 pages or 5,000 alerts leaves the repository's count unknown. Skipped repositories also have unknown coverage. An empty alert list cannot establish that a repository is safe.

### Unattended dependency fixes

Use the same manager for checks and fixes. In **Automations**, open its scheduled check and choose **Dependency alerts** under **Inputs**. Leave **Web search** off if you only need verified repository alerts. Under **Results → Follow-up tasks**, choose **Open a dependency fix PR** for human review or **Merge dependency fixes after checks** to allow automatic merging. Select the app, check the worker and confirm the scope when saving. A stack app runs in its own checkout. Changes to stack membership require a new check.

**Preview run** shows eligible fixes. The next scheduled check creates a new fix ticket if needed. Avoid running a separate ticket rule for the same updates. Changing modes applies to future work.

Both PR modes require a configured GitHub repository and **Dependency alerts**. Set **Minimum severity** (initially **High and critical**). The daemon reads open alerts for the selected repository and stops if it cannot verify the full list. Lola selects fixes from GitHub alert data. Prompts and web findings can inform the report but cannot select packages for publication.

Lola groups up to six new eligible alerts per run, highest severity first. Each needs a known patched version and a supported manifest or lockfile. Unsupported or incomplete alerts need manual review. Lola skips alerts already assigned to an automatic fix and avoids overlapping fixes for one project. Check the existing ticket if an attempt fails.

The worker needs permission to push its branch and open a PR against the default branch in the same repository. It receives instructions to verify exposure, make minimal dependency changes and run existing tests. The worker's credentials, runtime, repository scripts and hooks determine its actual access. A worker can push before any merge checks run.

**Merge dependency fixes after checks** gives the daemon separate merge permission. It needs GitHub access to read PRs, checks and branch rules and to merge. A team policy can forbid automatic merging. Otherwise this option works independently of the general merge queue. It can merge without a human decision if the repository permits it.

Before requesting a merge, Lola rechecks the automation's permission, the idle worker, a clean checkout matching the PR revision and an up-to-date branch. GitHub must report the PR ready and mergeable. Review threads must be resolved, required GitHub and Lola reviews satisfied, and at least one CI job successful. Skipped required jobs and unknown branch rules block the merge.

Each affected file must change. Only recognized companion manifests or lockfiles in the same directory may change alongside it. This check covers paths only. It cannot verify the safety of a script inside a manifest or prove that the patch fixes the vulnerability. Choose **Open a dependency fix PR** to inspect the diff before merging.

While permission remains active, Lola closes the ticket when GitHub confirms the matching merge. If a merge request is unconfirmed, check GitHub before retrying manually. Pausing the manager or saving changes to it withdraws outstanding automation permissions and returns queued automatic tickets to **To do**. Existing workers continue. A push or merge request already sent cannot be recalled.

## Triggers and limits

- Select **Manual only** to keep a prompt available for **Run once**. Choose a report or proposals for review.
- Select **Session needs attention** or **CI failures** as the trigger, or choose **Add event trigger** alongside a recurring schedule. These events require a daily limit. The daemon groups alerts while busy and waits at least 15 minutes after setup or the last run for an event check. Pausing or editing the manager clears pending alerts.
- **CI failures** uses the daemon’s CI verdict for tracked session PRs. A failing head triggers once until recovery or a new head. The event filter leaves scheduled checks unchanged.
- **Show session alerts in chat** is independent of model triggers. Five managers watching the same project share one session observation but can log five conversation entries. Each enabled event report can make a separate paid call. Use **Needs you** for one shared inbox.
- Choose **Daily**, **Monday to Friday**, **Weekly** for any combination of days, or **Monthly** for a date or the last day. A date past the end of a shorter month falls on its last day. Use **Add time** for up to eight distinct local times on the daemon host. After sleep Lola checks missed times once for the current day. Saving or resuming starts from now. The first check and changed observations use a model call. Unchanged checks stay local unless dependency alerts or web search are enabled. Event and scheduled reports share the prompt, last check and budget.
- **Custom interval** accepts minutes, hours or days from 15 minutes to seven days. A 1440-minute interval follows the last check. Choose **Daily** for a fixed clock time across daylight saving changes.
- **Plan incoming Linear issues** allows one planning request on a new routed draft. The issue description goes to the configured provider. A busy manager or exhausted budget leaves the draft for manual review. Planning never grants a worker permission to run.

**Runs per day** counts automatic checks, incoming plans and tickets queued by ticket rules across the manager, including failed attempts. Choose 1–96 for event triggers, automatic planning, task creation or worker launches. Simple scheduled reports and proposals allow 0 for unlimited runs. The count resets at midnight UTC. Editing settings does not refill it. Manual requests and the time workers spend coding do not use this limit.

**Max workers** limits concurrent Work launches and active coding sessions across this manager's tickets and plans. An idle worker without a PR still occupies a slot, even if its last turn shows **Done**. Choose 1–16 for automatic workers. Otherwise **Default** (`--worker-cap 0`) leaves capacity to workspace and project limits. Those limits always apply. For example, a run can queue four tickets with **Max workers** set to one. Each waits for a slot. Ordinary Linear dispatch and manual Best-of keep their own capacity rules.

**Plan usage** shows account-wide consumption and reset times reported by Claude and Codex when available. It includes activity outside this manager. These meters are informational. Missing usage data does not mean that the account has unlimited access.

**Estimated cost limit** (`--worker-usd`) is an optional hold on new Work launches. Zero turns it off. Lola sums the recorded dollar estimates for this manager’s worker attempts, including retries, for the daemon’s local calendar day. Claude uses estimated API prices even on a subscription. Codex records tokens without a dollar value. OpenCode uses reported costs where available. Manager requests, ordinary Linear dispatch and manually linked sessions are excluded. Recording can lag or miss usage. Active workers continue, so this setting cannot cap an invoice or reserve subscription capacity.

When starting an individual standalone ticket with two launches available, you can authorize **Retry once** in the confirmation. Marking the stopped worker failed queues a second attempt at the original base. Pausing or editing the manager, sending the result to review or choosing **Revoke retry** clears unused retry permission. A missing worker alone never triggers a retry.

### Linear routing

For a standalone polling repository, open project settings → **Work & managers** → **Manager for new Linear matches**. Choose an active manager with access to the project. Its linked tickets stay out of local ticket rules. Use **Direct start label** only for Linear issues you trust to bypass Work and start a coding session directly.

To configure this in TOML, copy the manager ID from Overview into the project’s config and reload.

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

The CLI shows `draft` for **To do**, `ready` for **Queued** and `running` for **In progress**. Use `lola work ticket edit` on drafts. To approve one reviewed ticket or plan, use `lola work start LOL-1 --rev 3 --request export-approval-1` with the current root revision. A stale revision is rejected. Reuse a request ID only for the exact same request.

With `lola work manager create`, use `--routine` for the prompt, `--report-at 06:00,16:00 --weekdays-only` for local times or `--interval` for a repeat interval in minutes. Choose `--on-ci` or `--on-attention` with a positive `--daily-runs` for events. Use `--watch` for session alerts in chat. The flags `--dependabot` and `--web` grant access and include those inputs when you supply a routine. Without a routine, they only grant access.

The create command offers reports or proposals for review (`--propose`). Use the desktop to check destinations and authorize automatic creation or workers. For less common actions, `lola work change` submits a JSON change directly or reads it from standard input with `-`. For example, `lola work change '{"op":"pause","managerId":"manager-1","rev":1}'` pauses a manager at revision 1.

## Boundaries and recovery

- **Costs.** Chat, planning and enabled routines invoke the configured provider. Each distinct custom avatar preview can send the draft name, standing instructions and optional appearance preferences to the manager provider before saving. These calls are outside the routine limit. Cancel discards the edit but cannot undo a provider call. Built-in templates keep their original art unless customized.
- **Approvals.** Schedules need a running daemon. A report can queue workers directly or create tickets for an enabled ticket rule. Pausing the manager stops new launches and clears pending manager turns. Existing workers continue. Cancel a ticket to withdraw its queued approval.
- **Workers.** Each attempt gets a separate `lola-work/` branch and tmux session. Lola pins the locally available origin branch tip at approval, falling back to the local branch. Fetch before approving if necessary. Up to two children per plan can work at once. The default limit of four launches includes retries. Workers receive instructions to keep changes local unless authorized to open a PR. Actual access depends on the runtime, sandbox and repository hooks. Automatic merging requires an explicit grant from [ticket rules](#ticket-rules) or [dependency fixes](#unattended-dependency-fixes).
- **Integrations.** Follow a live session to observe existing work. A Linear issue promoted from the picker follows its matching worker. Remove that reference explicitly to start separate local work. PR, preview, checklist and review references provide context. They do not authorize external changes. An eligible standalone draft can be handed to [Goals](workspace-goals.md), which retains its own authorization, Docker and acceptance gates. Choose **Move to To do** on the ticket to cancel an unstarted Goal and retain its history. For a running Goal, cancel it in Goals first and wait for its workers to stop.
- **Phone.** Paired devices with read access receive ticket titles, structure, status and recent session activity. The phone does not receive pending proposals, private instructions, ticket briefs, evidence or manager chat. Open the worker to reply with the existing session permissions. Plan approval and changes to Work are local.
- **Read-only mode.** Restart the daemon with `LOLA_WORK_READ_ONLY=1` to stop manager turns, launches and ticket edits while retaining history and access to Runs. Review existing queues before resuming.
- **Storage.** The daemon atomically replaces a versioned snapshot at `$LOLA_HOME/state/work.json` (normally `~/.lola/state/work.json`). It contains private conversation history, report settings, pending proposals, decisions, request IDs, launch intents and receipts. Keep backups private. Use `lola work list --json` for the listing and `lola work show ID --json` for details. Stop the daemon before restoring a backup. Never replay an approval based only on an older snapshot.
- **Interruption.** If the daemon stops during a launch, it looks for the recorded worker on restart. An uncertain launch blocks for inspection. Check Runs, the branch and the retained worktree before retrying. A surviving terminal that Lola can only identify as a shell or orphan still blocks a retry until you stop it. An interrupted paid turn requires an explicit new request. An unreadable snapshot disables Work and preserves the file for recovery.

See [Drawing and animating a Lola manager](lola-characters.md) for the visual style, joint conventions and checklist for adding a role.
