<script lang="ts">
  import { answerSections, linkHost } from "./workAnswers";
  import { inlineSpans, linkify, type InlineSpan, type RichBlock } from "$lib/ssh";
  import { store } from "$lib/store.svelte";
  import type { Finding } from "$lib/work";
  import Button from "../Button.svelte";
  import Chevron from "../Chevron.svelte";
  import Icon from "../Icon.svelte";

  // Display only. Agent output is untrusted text, never HTML or an action.
  let { text, findings, compact=false }: {text:string; findings?:Finding[]; compact?:boolean} = $props();
  const sections=$derived(answerSections(text ?? ""));
  const sources=$derived(new Map(findings?.map((f,i)=>[f.url,i+1])));
  const uid=$props.id();
  let folded=$state<Record<number,boolean>>({});
  const expanded=(i:number)=>folded[i] ?? sections[i].expanded;
</script>

{#snippet citation(url:string, label?:string)}
  {@const host=linkHost(url)}
  {#if host}
    <a class="source" href={url} title={url} aria-label={[label,host,url].filter(Boolean).join(" · ")}
      onclick={e=>{e.preventDefault();e.stopPropagation();void store.openURL(url);}}>
      {#if label && label!==url}<span>{label}</span>{/if}
      <span class="reference">{#if sources.has(url)}<span class="num">[{sources.get(url)}]</span>{/if}{host}<Icon name="external-link" size={11}/></span>
    </a>
  {:else}
    {label ? label+" ("+url+")" : url}
  {/if}
{/snippet}

{#snippet plain(line:string)}
  {#each linkify(line) as part}{#if part.url}{@render citation(part.text)}{:else}{part.text}{/if}{/each}
{/snippet}

{#snippet inline(spans:InlineSpan[])}
  {#each spans as span}{#if span.kind==="bold" || span.kind==="em"}<svelte:element this={span.kind==="bold" ? "strong" : "em"}>{#if span.spans}{@render inline(span.spans)}{:else}{@render plain(span.text)}{/if}</svelte:element>{:else if span.kind==="link"}{@render citation(span.href,span.text)}{:else if span.kind==="code"}<code>{span.text}</code>{:else}{@render plain(span.text)}{/if}{/each}
{/snippet}

{#snippet line(value:string)}{@render inline(inlineSpans(value))}{/snippet}

{#snippet sublist(items?:string[])}
  {#if items?.length}
    <ul class="mt-1 list-disc pl-5 text-ink-2">
      {#each items as item}<li>{@render line(item)}</li>{/each}
    </ul>
  {/if}
{/snippet}

{#snippet renderBlocks(blocks:RichBlock[])}
  {#each blocks as b}
    {#if b.kind==="heading"}
      <h4>{@render line(b.text)}</h4>
    {:else if b.kind==="lead" || b.kind==="p"}
      <p class:lead={b.kind==="lead"}>{@render line(b.text)}</p>
    {:else if b.kind==="ul" || b.kind==="ol"}
      <svelte:element this={b.kind} class="points">
        {#each b.items as item,i}
          <li><div>{@render line(item)}{@render sublist(b.subs?.[i])}</div></li>
        {/each}
      </svelte:element>
    {:else if b.kind==="ledger"}
      <dl class="facts">
        {#each b.rows as row}
          <div>
            <dt>
              {#if row.status}<Icon name={row.status==="ok" ? "check" : "circle-alert"} size={14} aria-label={row.status} role="img"/>{/if}
              {@render line(row.label)}
            </dt>
            <dd>{@render line(row.text)}{@render sublist(row.subs)}</dd>
          </div>
        {/each}
      </dl>
    {:else if b.kind==="table"}
      <div class="overflow-x-auto">
        <table>
          <thead><tr>{#each b.head as cell}<th>{@render line(cell)}</th>{/each}</tr></thead>
          <tbody>{#each b.rows as cells}<tr>{#each cells as cell}<td>{@render line(cell)}</td>{/each}</tr>{/each}</tbody>
        </table>
      </div>
    {:else if b.kind==="code"}
      <pre><code>{b.text}</code></pre>
    {:else if b.kind==="fold"}
      <details>
        <summary class="cursor-pointer font-medium"><Chevron class="disclosure-chevron"/>{b.title}</summary>
        <div class="blocks">{@render renderBlocks(b.blocks)}</div>
      </details>
    {:else if b.kind==="question" || b.kind==="callout"}
      <div class="note">
        <Icon name={b.kind==="question" || b.action ? "message-square-text" : b.tone==="warn" || b.tone==="bad" ? "triangle-alert" : "circle-alert"} size={16}/>
        <div>{#if b.kind==="callout" && b.word}<strong>{b.word}</strong> {/if}{@render line(b.text)}</div>
      </div>
    {/if}
  {/each}
{/snippet}

<div class="answer" class:compact>
  {#each sections as part,i}
    {#if part.title && part.body.length}
      <section>
        <h4>
          <Button block variant="bare" class="h-auto! justify-start! gap-2! px-0! py-2.5! text-left whitespace-normal! enabled:hover:text-accent-ink"
            aria-expanded={expanded(i)} aria-controls={uid+"-section-"+i} onclick={()=>folded[i]=!expanded(i)}>
            <Chevron open={expanded(i)} class="shrink-0 text-faint"/>
            <span class="min-w-0 flex-1">{part.title}</span>
            {#if part.count}<span aria-hidden="true" class="num px-1 text-sm font-medium text-ink-2">{part.count}</span>{/if}
          </Button>
        </h4>
        <div id={uid+"-section-"+i} hidden={!expanded(i)}>
          <div class="blocks">{@render renderBlocks(part.body)}</div>
        </div>
      </section>
    {:else if part.title}
      <h4>{part.title}</h4>
    {:else}
      <div class="blocks">{@render renderBlocks(part.body)}</div>
    {/if}
  {/each}
</div>

<style>
  .answer { min-width:0; overflow-wrap:anywhere; font-size:14px; line-height:1.55; user-select:text; }
  .answer.compact { font-size:13px; }
  .blocks { display:grid; grid-template-columns:minmax(0,1fr); gap:10px; }
  .blocks + section { margin-top:14px; }
  section { border-top:1px solid var(--color-edge); }
  section .blocks { margin:0 2px 14px 22px; }
  h4, strong, .lead, dt, th { font-weight:600; color:var(--color-ink); }
  p, dd, .note { white-space:pre-wrap; }
  .reference { display:inline-flex; align-items:center; gap:4px; max-width:100%; vertical-align:baseline; font-size:12px; line-height:1.5; }
  .reference .num { font-weight:600; }
  .source { color:var(--color-info); cursor:pointer; }
  .source:hover, .source:focus-visible { text-decoration:underline; text-underline-offset:2px; }
  .source > span + .reference { margin-left:.4em; }
  pre { white-space:pre-wrap; overflow-wrap:anywhere; }
  code { padding:1px 4px; background:var(--color-sel); border-radius:4px; font-family:var(--font-mono); font-size:.91em; }
  pre code { display:block; padding:10px; }
  .points { display:grid; gap:7px; padding-left:1.35em; }
  ul.points { list-style:disc; }
  ol.points { list-style:decimal; }
  .points > li { padding-left:4px; }
  .points > li::marker { color:var(--color-accent-ink); font-weight:600; font-variant-numeric:tabular-nums; }
  .facts > div { display:flex; flex-wrap:wrap; align-items:baseline; gap:2px 14px; padding:7px 0; }
  .facts > div + div, tr + tr, tbody { border-top:1px solid var(--color-edge); }
  dt { flex:1 1 36%; }
  dd { flex:1 1 52%; min-width:0; }
  dt:empty { display:none; }
  dd:has(> .source:only-child) { flex:0 1 auto; }
  table { width:100%; text-align:left; font-size:13px; }
  th, td { padding:7px 12px 7px 0; min-width:7em; vertical-align:top; }
  .note { display:flex; align-items:baseline; gap:8px; }
  .note > :global(svg) { flex:none; color:var(--color-info); transform:translateY(3px); }
</style>
