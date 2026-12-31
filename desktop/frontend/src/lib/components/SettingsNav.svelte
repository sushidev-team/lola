<script lang="ts" module>
  import type { IconName } from "$lib/icons";
  export type SettingsTab = { id:string; label:string; group?:string; icon?:IconName; alert?:boolean };
</script>

<script lang="ts">
  import type { Snippet } from "svelte";
  import { scrollfade } from "$lib/scrollfade";
  import Button from "./Button.svelte";
  import Icon from "./Icon.svelte";
  import Select from "./Select.svelte";

  let { tabs, active, onSelect, ariaLabel, children }: {
    tabs:readonly SettingsTab[];
    active:string;
    onSelect:(id:string)=>void;
    ariaLabel:string;
    children:Snippet;
  } = $props();

  let width = $state(0);
  let rail = $state<HTMLElement>();
  const narrow = $derived(width>0 && width<650);
  const groups = $derived([...new Set(tabs.map(t=>t.group))]);

  function navigate(event:KeyboardEvent, index:number) {
    if (!["ArrowDown","ArrowUp","Home","End"].includes(event.key)) return;
    event.preventDefault();
    const next = event.key==="Home" ? 0 : event.key==="End" ? tabs.length-1
      : (index + (event.key==="ArrowDown" ? 1 : -1) + tabs.length) % tabs.length;
    onSelect(tabs[next].id);
    rail?.querySelectorAll<HTMLButtonElement>('[role="tab"]')[next]?.focus();
  }

  // An external link or validation error can select a section below the fold
  // without moving focus out of the editor.
  $effect(()=>{
    if (active && rail) rail.querySelector('[aria-selected="true"]')?.scrollIntoView?.({block:"nearest"});
  });
</script>

<div bind:clientWidth={width} class="settings-layout grid min-h-0 min-w-0 overflow-hidden" class:narrow>
  {#if narrow}
    <nav aria-label={ariaLabel} class="min-w-0 border-b border-edge px-5 pt-1 pb-3">
      <Select aria-label={ariaLabel} value={active} onchange={event=>onSelect(event.currentTarget.value)}>
        {#each groups as group}
          {#if group}
            <optgroup label={group}>
              {#each tabs.filter(t=>t.group===group) as t (t.id)}<option value={t.id}>{t.label}</option>{/each}
            </optgroup>
          {:else}
            {#each tabs.filter(t=>!t.group) as t (t.id)}<option value={t.id}>{t.label}</option>{/each}
          {/if}
        {/each}
      </Select>
    </nav>
  {:else}
    <nav aria-label={ariaLabel} bind:this={rail} use:scrollfade class="min-h-0 overflow-y-auto overscroll-contain border-r border-edge px-3 pt-1 pb-4">
      <div role="tablist" aria-label={ariaLabel} aria-orientation="vertical" class="grid min-w-0 grid-cols-1 gap-y-0.5">
        {#each tabs as t,i (t.id)}
          {#if t.group && t.group!==tabs[i-1]?.group}
            <div class="label px-2 pt-3 pb-1 text-faint first:pt-0">{t.group}</div>
          {/if}
          <Button block variant="bare" role="tab" aria-selected={active===t.id} tabindex={active===t.id ? 0 : -1}
            class="min-h-7 min-w-0 gap-2! px-2! {t.id===active ? 'bg-sel font-medium text-accent-ink!' : 'text-ink-2! enabled:hover:bg-sel/50 enabled:hover:text-ink!'}"
            onclick={()=>onSelect(t.id)} onkeydown={e=>navigate(e,i)}>
            {#if t.icon}<Icon name={t.icon} size={15}/>{/if}
            <span class="truncate">{t.label}</span>
            {#if t.alert}<Icon name="triangle-alert" size={14} class="ml-auto text-orange" aria-label="Needs attention"/>{/if}
          </Button>
        {/each}
      </div>
    </nav>
  {/if}
  {@render children()}
</div>

<style>
  .settings-layout { grid-template-columns:188px minmax(0,1fr); grid-template-rows:minmax(0,1fr); }
  .settings-layout.narrow { grid-template-columns:minmax(0,1fr); grid-template-rows:auto minmax(0,1fr); row-gap:12px; }
</style>
