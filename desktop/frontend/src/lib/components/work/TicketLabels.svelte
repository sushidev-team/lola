<script lang="ts">
  import { work } from "$lib/work.svelte";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";

  let { labels=$bindable(), label="Ticket labels", examples=[] }: {
    labels:string[]; label?:string; examples?:string[];
  }=$props();
  const id=$props.id();
  let query=$state("");
  let input:HTMLInputElement;
  const known=$derived([...new Set([...work.data.tickets.flatMap(t=>t.labels), ...work.data.managers.flatMap(m=>m.ticketRules?.flatMap(r=>r.labels ?? []) ?? []),...examples])]);
  const suggestions=$derived(known.filter(l=>!labels.includes(l) && l.toLowerCase().includes(query.trim().toLowerCase())).slice(0,6));

  function add(text:string) {
    const next=[...new Set([...labels,...text.split(",").map(s=>s.trim()).filter(Boolean)])];
    if (next.length>20) {
      input.setCustomValidity("Use up to 20 labels.");
      input.reportValidity();
      return;
    }
    input.setCustomValidity("");
    labels=next;
    query="";
  }
  function key(e:KeyboardEvent) {
    if (e.isComposing) return;
    if (e.key==="Enter" || e.key===",") {
      e.preventDefault();
      add(query);
    } else if (e.key==="Backspace" && !query) labels=labels.slice(0,-1);
  }
</script>

<div class="grid min-w-0 gap-1.5">
  <label for={id}>{label}</label>
  <div class="flex min-h-[34px] min-w-0 flex-wrap items-center gap-1.5 rounded-lg border border-edge bg-panel px-2 py-1 focus-within:border-accent">
    {#each labels as item (item)}
      <Button size="xs" class="max-w-full rounded-full! bg-accent/12 px-2! text-accent-ink!" aria-label={"Remove "+item}
        onclick={()=>{ labels=labels.filter(l=>l!==item); input.setCustomValidity(""); input.focus(); }}>
        <span class="truncate">{item}</span><Icon name="x" size={12}/>
      </Button>
    {/each}
    <input {id} bind:this={input} class="m-0! h-6! min-w-0 flex-1 basis-32 border-0! bg-transparent! px-0.5! py-0! outline-none!"
      bind:value={query} maxlength="80" placeholder={labels.length ? "Add label…" : "Type a label and press Enter"} onkeydown={key}
      oninput={()=>input.setCustomValidity("")} onblur={()=>{if (query.trim()) add(query);}}/>
  </div>
  {#if suggestions.length && labels.length<20}
    <div class="flex min-w-0 flex-wrap items-center gap-1.5">
      {#each suggestions as item (item)}
        <Button size="xs" variant="secondary" class="max-w-full rounded-full! text-sm! text-ink-2!" aria-label={"Add label "+item}
          onpointerdown={e=>e.preventDefault()} onclick={()=>{ add(item); input.focus(); }}>
          <Icon name="plus" size={12}/><span class="truncate">{item}</span>
        </Button>
      {/each}
    </div>
  {/if}
</div>
