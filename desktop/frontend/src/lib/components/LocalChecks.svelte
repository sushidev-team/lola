<script lang="ts" module>
  /** A test command lola saw run in this session: its latest outcome, and how often it ran. */
  export type CheckRun = { id: string; command: string; status: string; runs: number; claim?: BoardCheck };
</script>

<script lang="ts">
  // One row design for both sources. Which one a row comes from is said by the caption its caller
  // puts above it and in the tooltip, never by a different look.
  import type { BoardCheck } from "@bindings/internal/protocol";
  import { checkKind, EVIDENCE_TAG } from "$lib/board";
  import { activityStatus } from "$lib/sessionactivity";
  import { tooltip } from "$lib/tooltip";
  import BoardMarker from "./BoardMarker.svelte";
  import Icon from "./Icon.svelte";
  let { checks = [], runs = [], live = false, onJump }: { checks?: BoardCheck[]; runs?: CheckRun[]; live?: boolean; onJump?: (id: string) => void } = $props();

  const CLAIM_WORD = { pass: "Passed", fail: "Failed", running: "Running" } as const;
  const runKind = (status: string) => (status === "ok" ? "pass" : status === "error" ? "fail" : status === "running" ? "running" : "unknown");
  /** A claim the run beside it contradicts. Both stay on the row: neither may hide the other. */
  const disagrees = (r: CheckRun) => !!r.claim && ((r.claim.state === "pass" && r.status === "error") || (r.claim.state === "fail" && r.status === "ok"));
</script>

{#snippet warn(text: string, word: string)}
  <span class="shrink-0 text-warn" use:tooltip={{ text }}><Icon name="triangle-alert" size={13} /><span class="sr-only">{word}</span></span>
{/snippet}

{#snippet word(kind: string, text: string)}
  <span class={kind === "pass" ? "sr-only" : "check-word"}>{text}</span>
{/snippet}

<ul class="local-checks">
  {#each runs as r (r.id)}
    {@const kind = runKind(r.status)}
    <li>
      <button type="button" class="check-row check-run" onclick={() => onJump?.(r.id)}
        use:tooltip={{ text: r.command, heading: "Ran in this session", meta: [activityStatus(r.status), r.runs > 1 ? `${r.runs} runs, latest shown` : ""].filter(Boolean).join(" · "), tone: "tests" }}>
        <BoardMarker {kind} live={kind === "running"} />
        <span class="check-content">
          <span class="check-command">{r.command}</span>
          {#if r.claim?.summary}<span class="check-detail">{r.claim.summary}</span>{/if}
          {#if r.claim && disagrees(r)}{@render warn(`The agent reported ${CLAIM_WORD[checkKind(r.claim.state)].toLowerCase()}`, `The agent reported ${CLAIM_WORD[checkKind(r.claim.state)].toLowerCase()}`)}{/if}
        </span>
        {@render word(kind, activityStatus(r.status))}
      </button>
    </li>
  {/each}
  {#each checks as c (c.name)}
    {@const kind = checkKind(c.state)}
    <li class="check-row" use:tooltip={{ text: c.evidenceNote || (c.evidence ? EVIDENCE_TAG[c.evidence]?.word : "") || "Agent-reported result" }}>
      <BoardMarker {kind} {live} />
      <span class="check-content">
        <span class="check-name" title={c.name}>{c.name}</span>
        {#if c.summary}<span class="check-detail selectable" title={c.summary}>{c.summary}</span>{/if}
        {#if c.evidence === "unverified" || c.evidence === "contradicted"}{@render warn(c.evidenceNote || EVIDENCE_TAG[c.evidence].word, EVIDENCE_TAG[c.evidence].word)}{/if}
      </span>
      {@render word(kind, CLAIM_WORD[kind])}
    </li>
  {/each}
</ul>

<style>
  .local-checks { display: grid; grid-template-columns: minmax(0, 1fr); }
  .check-row { display: grid; width: 100%; grid-template-columns: 16px minmax(0, 1fr) auto; gap: 8px; align-items: start; padding: 4px 0; text-align: left; font-size: 12px; line-height: 20px; }
  .check-row > :global(svg) { margin-top: 2px; }
  .check-run { margin-inline: -6px; padding-inline: 6px; width: calc(100% + 12px); border-radius: 4px; cursor: pointer; transition: background-color 120ms ease-out; }
  .check-run:hover { background: color-mix(in srgb, var(--color-sel) 45%, transparent); }
  .check-run:focus-visible { outline: 2px solid var(--color-accent); outline-offset: -2px; }
  .check-content { display: flex; flex-wrap: wrap; align-items: baseline; gap: 0 8px; min-width: 0; }
  .check-name, .check-command { min-width: 0; overflow-wrap: anywhere; color: var(--color-ink); }
  .check-command { font-family: var(--font-mono); }
  .check-detail { min-width: 0; overflow-wrap: anywhere; color: var(--color-faint); }
  .check-word { color: var(--color-ink-2); white-space: nowrap; }
</style>
