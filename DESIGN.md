---
name: Lola desktop
description: Persistent session workspace with resizable sidebar and coordinated color themes
colors:
  mocha-canvas: "#181825"
  mocha-panel: "#1e1e2e"
  mocha-ink: "#e4e5f3"
  mocha-accent: "#83d6e8"
  midnight-canvas: "#121624"
  midnight-panel: "#191d2f"
  midnight-ink: "#e6e9f5"
  midnight-cyan: "#7fddea"
  midnight-violet: "#b986ff"
typography:
  body:
    fontFamily: '-apple-system, BlinkMacSystemFont, "Segoe UI", system-ui, sans-serif'
    fontSize: "13px"
    lineHeight: "18px"
  reading:
    fontSize: "14px"
    lineHeight: "22px"
  metadata:
    fontSize: "12px"
    lineHeight: "16px"
  section:
    fontSize: "15px"
    lineHeight: "20px"
    fontWeight: 600
  title:
    fontSize: "18px"
    lineHeight: "24px"
    fontWeight: 600
  dialog-title:
    fontSize: "18px"
    lineHeight: "28px"
    fontWeight: 600
    letterSpacing: "-0.02em"
  dialog-body:
    fontSize: "14px"
    lineHeight: 1.55
  dialog-detail:
    fontSize: "13px"
    lineHeight: 1.55
rounded:
  dialog: "16px"
  dialog-action: "8px"
  panel: "10px"
  overview: "9px"
  session-row: "6px"
  session-search: "5px"
components:
  dialog-window:
    backgroundColor: "var(--color-panel)"
    textColor: "var(--color-ink)"
    rounded: "{rounded.dialog}"
  dialog-confirmation:
    backgroundColor: "var(--color-panel)"
    textColor: "var(--color-ink)"
    rounded: "{rounded.dialog}"
    width: "480px"
  dialog-title:
    typography: "{typography.dialog-title}"
  dialog-confirmation-body:
    typography: "{typography.dialog-body}"
    textColor: "var(--color-ink)"
  dialog-confirmation-detail:
    typography: "{typography.dialog-detail}"
    textColor: "var(--color-ink-2)"
  dialog-action:
    rounded: "{rounded.dialog-action}"
    padding: "8px 12px"
  overview-card:
    backgroundColor: "color-mix(in srgb, var(--color-panel) 80%, var(--color-canvas))"
    textColor: "var(--color-ink)"
    rounded: "{rounded.overview}"
    padding: "15px"
  session-navigation-row:
    textColor: "var(--color-ink)"
    rounded: "{rounded.session-row}"
    padding: "7px 10px"
  session-search:
    backgroundColor: "var(--color-panel)"
    textColor: "var(--color-ink)"
    rounded: "{rounded.session-search}"
    height: "30px"
    padding: "4px 26px 4px 9px"
---

# Design System: Lola desktop

## Overview

Lola uses a compact operational interface: quiet layered surfaces, readable conversation text, and semantic color for state and navigation. This is a scoped source record of the existing desktop system and its coordinated theme family, not a replacement visual identity.

Sources: `desktop/frontend/src/app.css`, `desktop/frontend/src/lib/catppuccin.ts`, `desktop/frontend/src/lib/components/Button.svelte`, `desktop/frontend/src/lib/tooltip.ts`, and the session activity and overview components. Workspace navigation is defined in `App.svelte`, `Sidebar.svelte`, `SidebarRoster.svelte`, `SidebarSessionTools.svelte`, `SidebarResize.svelte`, `SessionsColumn.svelte`, `lib/roster.ts`, `lib/sidebarwidth.ts` and `lib/nav.svelte.ts`. Theme integration also lives in `internal/tui/catppuccin.go`, `internal/config/ui.go`, and `desktop/main.go`.

No root PRODUCT.md or earlier DESIGN.md was available at the initial extraction. This record is based on implementation. The earlier user-confirmed activity-strip screenshot predates the tooltip fixes and sidebar workspace redesign. No current visual capture or approval is available; this record does not certify rendered layout or contrast.

## Colors

### Primary

Cyan identifies actions and focus. Components use semantic runtime tokens, so the configured palette controls chrome, terminal colors and pane snapshots together.

### Secondary

Violet distinguishes agent activity. Orange marks file activity, cyan commands, and green test commands. Labels and statuses provide meaning beyond color.

### Neutral

Midnight (`lola-midnight`) is the default navy palette with bright reading ink, cyan and violet. Mocha retains a softer violet ground, Macchiato a cooler slate ground, and Frappé a lighter slate ground with balanced accents. Latte pairs pale blue-white surfaces with deep colored ink. All themes share text hierarchy and semantic roles across chrome, terminal colors and pane snapshots; the Catppuccin ids name Lola-tuned adaptations. Explicitly saved theme choices remain valid.

Five additional light adaptations widen the range: [GitHub Light](https://github.com/primer/github-vscode-theme) uses neutral white surfaces and blue accents; [Solarized Light](https://ethanschoonover.com/solarized/) uses warm ivory and teal; [Rosé Pine Dawn](https://rosepinetheme.com/palette/) uses cream, rose and iris; [Gruvbox Light](https://github.com/morhetz/gruvbox) uses parchment and earthy accents; [One Light](https://github.com/atom/one-light-syntax) adds the most vibrant cobalt and magenta. These are Lola adaptations, with common contrast and semantic roles rather than exact upstream ports.

System appearance is opt-in. Light/dark tags filter two independent groups of compact palette cards. Each card uses its own surface, ink and color chips, with a checkmark and outline for the chosen theme. These share the fixed-theme swatch component and wrap into fewer columns on narrow screens; desktop and phone respond live to OS appearance, while the TUI uses its terminal's background report. Desktop previews and Cancel apply to the whole preference (mode plus both choices); Save persists it in `[ui]`. The phone stores its preference locally. Fixed choices remain available and Midnight remains the default.

For this installation, the user explicitly selected Midnight in place of the saved Macchiato preference. This is a saved local choice, not a change to the default for other installations.

**The Theme Choice Rule.** Add palettes through the shared theme mapping; keep the compiled stylesheet, native window, config and TUI defaults aligned with Midnight, and preserve explicit saved preferences.

### Colour budget

Colour identifies; it never decorates. States: orange waits on a person, red is broken, green is finished or healthy, cyan is working or the primary action, purple is merged, blue is ready for review or a link. Kinds of work: orange edits and modified files, green added files and tests, blue reads, cyan commands, purple agent text. The activity strip, the activity counts, tool headings and the Git views use the same hues. Staging is green, unstaging and discarding are red.

The Work/Runs/Git switch is a filled accent thumb. Segmented controls, selected toggles and active filters use the accent fill with accent ink. A project is a circle and a stack is the layers mark, coloured by its poll: green on, hollow off, red failing. Session rows carry a coloured state glyph; their second line stays neutral unless the session waits on a person or is broken.

## Typography

Micro-labels (`label`) are Sentence case at 12px/500 without tracking.

Use the system sans stack for the desktop interface, the configured monospace stack for code, and bundled Hack for terminals. The token ramp separates metadata, ordinary controls, reading text, section titles and view titles. Conversation reading text uses the reading role. Compact overview headings retain their local 13px/20px treatment; they are not a new global heading level.

## Layout

The desktop uses one full-height session workspace with persistent sidebar navigation. Sessions stay in the sidebar and conversation workspace. The List and Kanban layouts belong to Work tickets. Sidebar collapse changes the layout track without unmounting it; switching auxiliary views preserves the mounted session workspace beneath the view. Sessions and Projects tabs retain their own mounted content.

The sidebar preference defaults to 480px (184px of it for projects) and is stored locally in the webview, bounded to 280–760px. Below 440px the two columns become Projects and Sessions tabs. Available window width further limits the rendered sidebar to preserve 560px for the workspace, so a narrow window can render below the preferred minimum. Drag the separator to resize; arrow keys change width by 10px, Shift increases the step to 40px, Home/End select bounds, and double-click restores the default. Hover, drag and keyboard focus expose the cyan resize edge. At a sidebar container width of 275px or less, controls reduce horizontal padding and rows reduce column gaps.

Conversation and session overview remain separate working areas. Overview is one column of sections separated by space and a hairline, never cards: the brief, blockers and failed checks, review and PR, checks, progress, then tasks. A zero-minimum-width grid column (`minmax(0, 1fr)`) and constrained descendants keep long labels within the overview width. Nested tool rows retain compact, borderless rows with a 28px minimum height and their own columns. The activity strip is navigation within the conversation, with no independent header, filter or playback controls. Its narrower container treatment reduces horizontal padding at 520px.

### Work tickets

List and Kanban share search, filters, status symbols and inline property menus. The desktop remembers the selected layout. Board columns follow the ticket workflow, with subtasks grouped under their parent. A drag and the status menu use the same actions, confirmations and evidence requirements. Each status has one hover surface, including when a tinted chip is inside a button.

The ticket inspector uses 30px rows with aligned values and 28px minimum targets. Worker selection belongs beside Start. The launch dialog shows the execution details. An automation’s delivery rule stays visible with the ticket properties. Editable and read-only acceptance criteria use the same list spacing so focus changes keep text in place.

### Project repository workspace

History has no separate heading bar: working changes is its first aligned row, with on-demand ⌘F search. Metadata columns drop whole as width shrinks (SHA, then author, then age). Column controls in the history footer persist visibility and drag/keyboard widths. Commit details use the shared styled tooltip after a 500ms delay, anchored near the pointer and clamped to the viewport; keyboard focus anchors it to the row. The active local branch has a lane-colored fill and checkout icon; there is no checkout header above Local. Native disclosures and branch folders use the shared reduced-motion-aware transitions. File rows are 28px tall with an optional folder tree. Unstaged and staged lists scroll independently above the subject/body composer. Shift ranges and modifier toggles select files without staging them; neutral per-file actions overlay the row on hover/focus. Stage all and Unstage all are neutral; only discard turns red, on hover or focus. The signing shield sits to the right of Amend and uses a styled tooltip. Amendment reuses the existing message for an empty draft and requires confirmation of the specific HEAD.

The last-used Overview or Git tab is a webview-local preference shared across projects and restored on launch. Projects without Git support display Overview without replacing that preference. Repository navigation separates Local, Remote, Worktrees and Stashes with edge-to-edge sticky, icon-led section headers, semibold labels and count badges; navigation rows are square-edged. There is no instructional footer in the rail. Nested folders stay quieter and indented, with their own leading disclosure arrows. There is no All branches navigation row; the history's Clear branch filter action restores the full history.

Publishing an untracked local branch uses an inline form below the toolbar: source branch, remote selector, editable destination branch and a primary Publish action. Drafts survive rejected pushes; cancellation writes nothing. Set upstream reuses the form with an existing remote-branch selector and changes tracking without pushing. A local-to-remote branch drop offers both actions with its destination preselected. Worktree creation uses the shared focused dialog with a new folder, optional new branch and open-on-success checkbox. Commit cherry-pick/revert use the shared confirmation and recovery controls; merge commits ask for the parent before confirmation. Continue, Skip and Abort remain available in context menus during recovery. Working-copy comparisons keep their source and destination visible in the inspector and diff header.

The working-changes node connects to the checkout's actual HEAD, reserving a separate lane when newer commits precede it. Changed-file lists place a muted, shrinking directory prefix before the brighter filename. Tree rows omit that redundant prefix. File context menus preserve multi-selection and offer view, stage/unstage and copy-path actions, including through Shift-F10.

Project selection opens a workspace with Overview and Git tabs. A single 48px toolbar combines the project title, tabs, centered Git operations and session actions, replacing the shared breadcrumb header while this workspace is visible. Narrow layouts reduce toolbar labels to named icon buttons without adding another row; collapsed-sidebar waiting and daemon alarms stay visible. Overview places compact statistics above session rows and repository and automation facts; its secondary facts column moves below the sessions when space narrows. Shared buttons, semantic theme colors, system typography and fine dividers carry the existing operational style.

Git uses 13px commit and navigation text, 12px metadata and 34px commit rows. Working changes matches the commit text size, with a smaller count. Counts, SHAs, ages and diff totals use the existing JetBrains Mono numeric font. An aligned ref gutter sits to the left of the graph, naming branch tips and marking local checkouts, remote counterparts and worktrees. Branch labels use solid lane-color fills with semibold text and contrasting icons, a compact 20px height. Row alignment and lane colors associate labels with graph nodes; there are no decorative horizontal leaders. Hover softly tints a badge and reveals its full name in an overlay without shifting columns. Pointer dragging carries an exact-size copy of the original badge, preserving the grab point. A neutral hover band spans the message and metadata columns; the graph retains its lane tint. The lane tint stays inside the graph column only, fading from its right edge to transparent on the left; the ref column, commit text and metadata retain the neutral canvas. Matching ref glyphs, pointer hover and keyboard focus emphasize the same lineage. Slash-separated local and remote branch names form collapsible folders with descendant counts; each remote keeps its own hierarchy, and folder choices survive refreshes and branch selection. Selection retains its own outline and semantic fill. GitHub author avatars sit inside ordinary commit nodes, while merges remain solid junctions; remote groups pair their name with the repository owner avatar. Missing images use initials, with a subtle reduced-motion-aware shimmer only while an uncached profile is loading. Persisted avatars remain visible during startup refresh. The selected commit exposes every ref and a disclosure of branches that reach it through loaded ancestry, without claiming exclusive branch ownership. Worktrees lead with their branch names, and the active checkout stays visible in the footer even when the navigation rail collapses. Branch, worktree, remote, commit and stash context menus name their targets. Double-click checks out a branch; dragging branches opens a merge/rebase choice before confirmation. Stash and Pop sit next to the sync group, with Push carrying the primary emphasis. Git uses a full-height grid: branch and worktree navigation on the left, commit graph and history in the center, and staging or selected-commit details on the right. Selecting changes opens a diff below history; unified, split and wrap controls keep code inspection within that pane. Comparison direction stays visible. As the workspace narrows, repository navigation becomes a toggleable drawer, then history and the inspector stack vertically. Pane content scrolls within constrained grid tracks; long paths and commit text truncate or wrap without widening the workspace.

## Elevation & Depth

Tonal surface changes and thin borders carry most depth. Activity hover and focus brighten the segment, while keyboard focus adds a cyan outline. Reduced-motion preferences disable the strip's color and shadow transitions.

Windowed dialogs use a subdued semantic edge and two soft offset shadows, recorded in the sidecar. Their brief entrance is disabled under reduced motion.

## Shapes

Panels use gently rounded corners. Buttons retain the shared component's small rounded shape and 24/28/32px height ladder. These are desktop density choices, not a mobile touch-target specification.

## Components

### Icons

Use the official `@lucide/svelte` library through `Icon.svelte` in desktop and mobile. `icons.ts` contains explicit per-icon imports; extend that curated set instead of importing the full catalog. The default is 16px with a 2-unit stroke, 14px for compact sidebar and metadata icons, and 22px for mobile navigation. Icons inherit semantic text colors. `GlyphIcon` adapts existing status strings at the GUI boundary; daemon and terminal vocabularies remain unchanged. Decorative icons are hidden from assistive technology; icon-only actions need a meaningful accessible name on the control. Logos, QR codes, chart marks and terminal key labels are not UI icons.

### Buttons

Reuse `Button.svelte`: ghost, accent, secondary, primary, danger, danger-solid and bare variants share density and disabled behavior. Primary actions use a tinted accent background and readable accent text. Selected and toggled controls use the accent fill with accent ink. Buttons press to 97% for 100ms. Disabled controls do not acquire hover treatment.

### Dialogs

`Modal.svelte` gives every windowed dialog the same continuous panel surface, dialog radius and title role, with no header divider and one hairline above the footer. The horizontal inset and header top inset are 24px, becoming 20px at viewport widths of 480px or less. Default bodies have 16px top and 24px bottom padding (14px top when narrow); explicit custom body layouts retain their padding with 16px separation below the header. Footers share the panel surface and bottom inset. The shell retains a 16px viewport margin; fullscreen treatment is unchanged.

Shared `dialog-actions` rows place quiet Cancel left and the relevant primary, secondary or destructive actions right. Actions wrap, use a 32px minimum height, and become full-width stacked controls with a 40px minimum height at the narrow breakpoint. Standard footer buttons share the desktop sizing. Confirmations retain their width and copy roles, optional secondary alternative, solid destructive action and safe initial focus on the dialog itself. They name the subject in prose, list what is lost and what is kept, and put the verb and its object on the button (“Kill session”). Rename uses the same 480px width, a themed field with an accessible hint, and footer Cancel / Save name actions linked to the native form. New-session and SSH forms use the same action rows. Long labels wrap; focus trapping, restoration, guarded dismissal, native submission and error retention remain intact.

The scoped dialog review covered confirmation, rename, new-session and form-dialog captures, including narrow and light-theme examples, in `.impeccable/review/dialogs/`; that evidence applies to these shared components only.

On open, focus goes to the element marked `data-initial-focus` (the text field a dialog starts with), otherwise to the dialog box, which shows no focus ring. Escape closes a windowed dialog from inside it, innermost first; open lists and menus take the key before it. Scrolling bodies fade at the cut edge (`scrollfade`) as the only scroll cue. A dialog with tabs passes a fixed `height` so it does not jump between them. A disabled primary action states its reason in the same dialog. Toasts sit centred over the main pane, 12px below its header, tabs and turn rail, so they never cover the session name, a pending card or the composer; over a windowed dialog and in first run they sit at the top of the window.

### Command palette, menus and shortcuts

The palette opens without motion and with its first row selected. Rows are grouped under sentence-case sections, sessions carry their state mark, matched letters are highlighted, and shortcuts align right. `Keycaps.svelte` draws one cap per key and is the only way to show a chord. Lists and menus enter in 120ms from their trigger and not at all under reduced motion; the selected row uses the selected surface with normal ink and an aligned check. Destructive menu rows stay quiet until hover or focus.

### Sidebar session navigation

Search and the All / Needs you / Ended tabs sit above the grouped roster; an active project scope can be cleared separately. Live-session search matches all entered words across title, issue, branch, session identifier, project label and PR number. Groups retain configured project order and stable session ordering rather than reordering on status changes. Project headings toggle their session rows with a chevron and count, without closing the active workspace. Each search change reopens groups to reveal results. The + beside search offers new session, SSH session, and temporary shell creation with keyboard menu navigation. Empty SSH and Temporary sections are omitted; existing sessions in those groups remain listed. The lower waiting/running summary is removed.

Live rows are two lines at a fixed 48px, so nothing moves when a status changes. The title takes the whole first line; a waiting row adds how long it has waited. The second line is the issue, one status phrase (the most urgent fact wins) and the PR number. The phrase is coloured only while the session waits on a person. Broken work an agent is already on (failing CI, a merge conflict) keeps neutral words behind a 12px red x; the Projects page marks failing checks the same way. The header counts the sessions waiting on you and jumps through them, the same queue as ⌘J, the project badges and the Projects page. The state mark is one vocabulary, drawn the same in the row and before the open session's title: a check only for approved work, a merge glyph once merged, a ring at rest. A finish you have not seen is a 6px accent dot at the end of the title, never a different mark, so opening a session clears the dot and changes nothing else. With no session open, the main area says what is true (daemon not running, no project, no session) and offers the one next action.

Ended sessions have a dedicated tab with a scoped count, search, and the same row keyboard navigation; returning to All leaves the open conversation intact. Selecting a row opens its session without toggling it closed. Arrow keys move through the visible roster; Home/End reach its ends. Escape follows the existing overlay and editor dismissal order, then returns focus to the sidebar rather than closing the workspace. In sidebar search, Escape clears the query.

### Activity navigation

The strip is one chronological row. Recorded execution duration weights each entry's width; running entries use elapsed time. Pauses become small separators, capped at 5px each and constrained by the entry count, rather than consuming proportional time-axis space. Concurrent calls remain consecutive, individually navigable entries. Segments are thin bars, at least 6px wide, on an unframed track.

Clicking or dragging across the strip navigates the full conversation filter without opening disclosures. A hidden entry lands on its nearest visible activity group, command group, turn, or earlier-session summary. Search and evidence links retain their reveal behavior. Pointer capture supports scrubbing beyond the strip edges, deduplicates moves within one entry, and ends on release or cancellation; tooltips stay hidden during a drag. Accessible names include the action and timestamp, plus recorded duration when available. Durationless entries retain a visible minimum width without pretending they have measured duration. Arrow keys, Home and End move between entries; selection and focus have visible states. Entries are neutral; a failed one is red and a running one cyan.

Activity-map tooltips explicitly opt into immediate display on hover or focus and show the action category, status, duration and preceding pause when known. Other shared tooltips retain their 300ms delay. Only one tooltip is visible at a time across both modes. A short leave tolerance lets the pointer enter and scroll the card; Escape dismisses it.

### Session overview

The session brief anchors Overview. When dev commands are configured, a tinted footer spans the brief edge to edge and holds the dev toggle, URLs and setup requests. Below the brief, blockers, tasks awaiting a decision and failing local checks take priority. Review moves up when a PR exists or an idle agent has changes. While the agent works, its reported plan or progress takes precedence over routine sections.

Review is available from the checkout. Its Changes row shows measured file and line totals or an unloaded state, and opens Code changes in fullscreen Review. PR status joins the same section once a PR exists. Local checks appear when there is evidence and distinguish agent-reported results from observed command outcomes. The conversation retains command history and the full agent report.

**The Evidence Label Rule.** Distinguish observed diff totals from agent-reported commands and plans, and retain honest unloaded states.

## Do's and Don'ts

- **Do** reuse semantic color tokens and shared controls across palettes.
- **Do** keep conversation reading text distinct from compact metadata.
- **Do** retain keyboard navigation and visible focus on activity entries.
- **Don't** present command-run completion as a count of passing test cases.
- **Don't** treat this source record as final visual approval.


### Shared session tasks

Tasks live in the Overview sidebar as a compact outline, never above the conversation. Active tasks are single-line rows, with in-progress tasks first. A row expands to show its full title, status controls, and indented requirements. Requirement counts remain visible when folded; completed tasks sit behind one expandable Completed row. Tasks and Requirements are adjacent tabs. Requirements contains unassigned entries and deliberate global constraints; task-specific criteria remain nested under tasks. Add follows the active tab, and each task offers Add requirement with its parent preselected. Status is a small circular icon with one-third, two-thirds and full fills for To do, In progress and Done. Clicking it opens a compact keyboard-accessible picker. Requirements are single-line rows that expand for their full text and quiet edit, remove or assignment actions; no select fields occupy the list.

When the only task repeats the session issue title or identifier, its requirements appear as flat, fully readable rows in Tasks. The tab counts these items, completed rows fold away, and the issue task's original controls remain under Issue task details. This is presentation only: IDs, parent links and completion guards remain intact. Manual checks stay visible and actionable even under folded groups; global and unassigned checks also surface in Tasks.

Shared tasks persist with the daemon session and survive replacement or clearing of the agent's reported plan. Confirming an item saves its done state silently, without starting an agent turn or releasing a held conversation queue. The next ordinary message already asks the agent to read the task list. User additions, edits and reopening enter the conversation immediately through its existing delivery/queue path. Failed messages leave the saved card visible with a retry action. Agents can read, add and update tasks using `lola report task`; they cannot rewrite or remove user-authored requirements. Task completion can be reported by the agent or confirmed by the user; it never signals permission to resume work or merge.

The Overview no longer repeats session identity and token totals. Token usage sits beside the session menu, apart from the account limits at the far end of the bar. In a main column under 1100px it moves into the title's facts hover card, so the title gets the room. The limits stay as bars at every width: each agent's name with one bar per window, where length is the usage and colour the pace. Start time is in the same card. Completed agent plans fold to a single expandable row; blockers remain expanded. The entire Changes summary is one focusable navigation target.

The task hierarchy is a durable agreement, separate from the agent's replaceable plan. Agent-created requirements must name a task or explicitly use --global for a session-wide constraint. The agent reads current scope, reuses existing IDs, groups criteria under the outcome responsible for verifying them, and marks each criterion complete before completing its task. New or reopened criteria reopen a completed parent. Agents cannot rewrite user scope or remove a parent while leaving children unassigned. Launch instructions, user-item messages and `lola report task help` share one operating contract in `internal/taskboard/briefing.go`.

An inline terminal shares the remaining workspace height with conversation history so its prompt stays above the composer. The reply composer uses a neutral panel surface, 16px corners, a quiet offset shadow and a palette-derived border that becomes the accent on focus. The send button has a compact rounded-square shape, a neutral disabled state and an accent-filled ready state. Field and footer spacing stays shared with command mode; its existing environment colors and labels remain distinct.

Form fields share quiet borders, regular-weight labels, and a restrained accent focus ring. Select controls retain native form bindings and validation while presenting a themed, keyboard-accessible listbox instead of the operating-system popup.

### Disclosure controls

Use the shared `Chevron` component (or an existing drawn chevron icon) for every
expandable summary. Never use browser-native disclosure triangles or text arrow
glyphs. Native `details` semantics and keyboard behavior stay intact; the chevron
rotates with open state. Action-menu summaries can retain their ellipsis icon.


### PR review workspace

The review overview uses a quiet canvas with a short behavior summary and a
grouped What changed panel, followed by screenshot previews. Its 20px semibold
heading and count badge sit above 15px feature titles and 13px muted descriptions.
Descriptions remain visible, 4px below their headings; icons align independently
without increasing the heading row height. Supporting sub-features expand. Every feature spans
the panel in one aligned column, regardless of the feature count or viewport width.
Source revision and score methodology stay in disclosures. The risk panel shares
the feature panel’s heading, count badge and surface treatment. Likelihood and
impact are always visible as aligned rating badges with miniature level bars;
unknown values remain Not rated. Wide panels use comparison columns, while narrow
panels place both labelled ratings below the risk title. Assessment prose expands
on demand. Ratings remain explicitly agent-provided. A proportional decision
column gives the risk comparison enough room beside the changes and screenshots. Violet identifies
confidence, cyan carries the merge action, and semantic green/amber retains
its status meaning. Confidence blends observed outcomes (70%) with the agent’s
explicit self-assessment and rationale (30%), both tied to the reviewed revision.
Confidence scores use the bundled JetBrains Mono with tabular, lining figures. The overall score uses bold 44px numerals with a quiet 14px
denominator; numeric breakdowns share the face while labels remain sans serif.
The overall score is prominent; an info button beside Confidence opens the
breakdown, self-assessment trigger, rationale, and methodology in a popover. Pending or unavailable evidence is excluded and
the score is marked provisional; missing self-assessment leaves it unscored with
an action to request one. Approval is a separate workflow gate, while actual
failures and requested changes lower confidence. This is a heuristic assessment,
not a probability of correctness or permission to merge.
Shared palette tokens preserve light and dark themes. At narrow widths, the review
actions follow the summary, before changes and screenshots. Screenshot previews
keep their full image visible and open the existing comparison canvas. The scoped
BeforeMerge presentation leaves the ordinary session overview unchanged.

### Settings hierarchy

Workspace and project settings share a grouped left rail. Below 650px the rail
becomes a compact section picker. Workspace, Connections and Automation group
the global destinations. Both forms put Work & managers after General. The
workspace shows all managers, while a project shows its managers, rules and
Linear route. Open the manager editor to change a rule, preserving the project
filter. Page titles use 18px semibold text and named groups use the 15px
section role. `SettingsGroup.svelte` separates related field sets with 24px spacing
and a quiet divider, while fields within a group use 16px gaps. Labels use normal
ink and supporting text uses the smaller faint role directly below its control.
Numeric inputs are compact; paths and other text fields use the available column.
Fields stack when the content column is narrower than 440px, independently of the
window width. Navigation group names use sentence-case labels. The selected entry
uses the selected surface with accent text. Groups stay expanded
so all settings destinations remain visible. The project form uses the same field
captions. Both footers say whether anything is unsaved; Settings enables Save only
when something changed. Large numbers are grouped (20,000,000).

General leads with agent sessions, followed by shells and polling. Project defaults
cover worktree setup and PR follow-up. Linear pickup groups the match filters
and dispatch preferences. Automation separates enablement,
model selection, triggers, limits and evidence. Phones run in the order a person
meets them: Access, Paired phones, Away from home, On your network; security
explanations stay beside their controls.

Reviewers are flat divided rows: a checkbox, the name, and one line that says when
it reviews and whom it tells, or what it still lacks. A row unfolds to its model,
trigger, targets and commit status gate; enabling one unfolds it. Adding a reviewer
is an explicit disclosure, and specialists have their own group. Specialist IDs, rubric versions, evidence overrides and execution limits sit under
Advanced settings. These disclosures preserve every configured value while closed.

Team hub fields sit directly in their groups, without cards. A write-only secret
(`HubSecret.svelte`) shows whether one is set; a stored one folds its field away
behind Replace. Setup checks and Doctor share `adviceFor`: every open row is one
sentence with a next step, and a command to run is a `CommandCopy` line. SSH host
rows end with the tier tag in sentence case (Production, Staging, Dev), so the tags
align and stay visible whatever the host is called.

Local path fields pair editable text with a folder-icon Browse button that opens
the native file or folder chooser. File selection shows hidden files for SSH keys.
Remote directories and repository-relative filters remain text fields, since the
local chooser cannot resolve their filesystem context.
