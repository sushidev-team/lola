<script lang="ts">
  import { onMount, tick } from "svelte";
  import { work, phase } from "$lib/work.svelte";
  import type { WorkManager, WorkTicket } from "$lib/work";
  import { columnSize } from "$lib/workTickets";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import TicketBoardCard from "./TicketBoardCard.svelte";
  import TicketStatus from "./TicketStatus.svelte";
  import { ticketActions, ticketTransitions } from "./ticketDetail";

  let { managers, waiting }: {managers:Map<string,WorkManager>; waiting:Set<string>} = $props();
  const uid = $props.id();
  const dispatch = ticketActions();
  let pane:HTMLDivElement;
  let focused = $state("");
  let width = $state(0);
  export const edges=$state({before:false,after:false});

  function measure() {
    edges.before=pane.scrollLeft>1;
    edges.after=pane.scrollLeft+pane.clientWidth<pane.scrollWidth-1;
  }
  $effect(()=>{
    if (width && work.listing.sections.length) measure();
  });
  export function scrollColumn(direction:-1|1) {
    const [first,second]=pane.querySelectorAll<HTMLElement>(".lane");
    if (second) pane.scrollLeft+=direction*(second.offsetLeft-first.offsetLeft);
  }
  export function resetScroll() {
    pane.scrollLeft=0;
    for (const column of pane.querySelectorAll<HTMLElement>("[data-column]")) column.scrollTop=0;
    focused="";
  }

  onMount(()=>{
    focused=work.listFocus;
    work.listFocus="";
    // Previous/next can cross a column's current page while the board is gone.
    const target=work.byID.get(focused);
    const root=target && (work.byID.get(target.parent) ?? target);
    if (root) {
      const index=work.listing.sequence.filter(t=>t.state===root.state).findIndex(t=>t.id===root.id);
      if (index >= (work.filters.columns[root.state] ?? columnSize)) work.filters.columns[root.state]=index+1;
    }
    void tick().then(()=>{
      if (!pane?.isConnected) return;
      pane.scrollLeft=work.scroll.get("kanban:left") ?? 0;
      for (const column of pane.querySelectorAll<HTMLElement>("[data-column]")) {
        column.scrollTop=work.scroll.get("kanban:"+column.dataset.column) ?? 0;
      }
      const button=focused && document.getElementById(uid+"-"+focused);
      if (button) {
        button.focus({preventScroll:true});
        button.scrollIntoView?.({block:"nearest",inline:"nearest"});
      }
    });
  });

  // Preserve ordinary clicks, including on an immovable ticket. Only start a
  // drag on the main button, never on a property or a subtask.
  let start:{id:number; x:number; y:number; ticket:WorkTicket} | undefined;
  let drag=$state.raw<WorkTicket>();
  let point=$state({x:0,y:0,flipX:false,flipY:false});
  let over=$state("");
  let suppressClick=false;
  const choices=$derived(drag ? ticketTransitions(drag) : []);
  const target=$derived(choices.find(item=>item.state===over));
  const other=$derived(choices.filter(item=>!item.disabled && !work.listing.sections.some(s=>s.state===item.state)));

  function press(e:PointerEvent,ticket:WorkTicket) {
    suppressClick=false;
    if (e.button!==0 || e.ctrlKey || e.pointerType==="touch" || work.saving || work.readError || work.ticketEdits[ticket.id]) return;
    if (!ticketTransitions(ticket).some(item=>!item.disabled)) return;
    start={id:e.pointerId,x:e.clientX,y:e.clientY,ticket};
    (e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId);
  }
  function open(e:MouseEvent,ticket:WorkTicket) {
    if (suppressClick && e.detail) return;
    work.open(ticket);
  }
  function destination(e:Pick<PointerEvent,"clientX"|"clientY">) {
    const element=document.elementFromPoint(e.clientX,e.clientY)?.closest<HTMLElement>("[data-lane]");
    return element && pane.parentElement?.contains(element) ? element.dataset.lane ?? "" : "";
  }
  function move(e:PointerEvent) {
    if (!start || e.pointerId!==start.id) return;
    if (!drag && Math.hypot(e.clientX-start.x,e.clientY-start.y)<5) return;
    suppressClick=true;
    drag=start.ticket;
    over=destination(e);
    const rect=pane.getBoundingClientRect();
    const x=e.clientX-rect.left, y=e.clientY-rect.top;
    point={x,y,flipX:x>rect.width/2,flipY:y>rect.height/2};
  }
  // Scroll a wide board under a held pointer. Recompute the drop target
  // even when the mouse itself is stationary.
  $effect(()=>{
    if (!drag || point.y<0 || point.y>pane.clientHeight || point.x<0 || point.x>width) return;
    const direction=point.x<32 ? -1 : point.x>width-32 ? 1 : 0;
    if (!direction) return;
    let frame=requestAnimationFrame(pan);
    function pan() {
      const previous=pane.scrollLeft;
      pane.scrollLeft+=direction*8;
      if (pane.scrollLeft===previous) return;
      const rect=pane.getBoundingClientRect();
      over=destination({clientX:rect.left+point.x,clientY:rect.top+point.y});
      frame=requestAnimationFrame(pan);
    }
    return ()=>cancelAnimationFrame(frame);
  });
  function cancel() {
    start=undefined;
    drag=undefined;
    over="";
  }
  function drop(e:PointerEvent) {
    if (!start || e.pointerId!==start.id) return;
    const ticket=drag;
    const state=ticket && destination(e);
    const item=choices.find(c=>c.state===state && !c.disabled);
    cancel();
    if (ticket && item) dispatch(ticket,item.run);
  }
  function escape(e:KeyboardEvent) {
    if (start && e.key==="Escape") {
      e.preventDefault();
      e.stopPropagation();
      cancel();
    }
  }
</script>

<svelte:window onpointermove={move} onpointerup={drop} onpointercancel={cancel} onblur={cancel} onkeydowncapture={escape}/>

<div class="relative min-h-0 min-w-0 overflow-hidden" class:moving={!!drag}>
  <div class="board" aria-label="Ticket board" role="region" bind:this={pane} bind:clientWidth={width}
    onscroll={()=>{work.scroll.set("kanban:left",pane.scrollLeft);measure();}}>
    {#each work.listing.sections as section (section.state)}
      {@const state=section.state}
      {#if state}
        {@const allowed=choices.some(item=>item.state===state && !item.disabled)}
        <section class="lane" data-lane={state} class:allowed class:highlight={allowed && over===state} aria-label={phase(state)}>
          <div class="heading">
            <h2 class="flex items-center gap-2 font-medium">
              <TicketStatus {state}/>
              <span class="num text-sm font-normal text-faint">{section.count}</span>
            </h2>
            {#if state==="draft" && section.count}
              <Button icon aria-label="New ticket in To do" title="New ticket" onclick={()=>work.newTicket()}><Icon name="plus" size={15}/></Button>
            {/if}
          </div>
          <div class="stack" data-column={state} onscroll={e=>work.scroll.set("kanban:"+state,e.currentTarget.scrollTop)}>
            {#each section.visible as ticket (ticket.id)}
              <TicketBoardCard {ticket} manager={managers.get(ticket.manager)} {waiting} {uid} {focused}
                {press} {open} dragging={drag?.id===ticket.id}/>
            {:else}
              {#if state==="draft" && !drag}
                <Button block class="h-10! border border-dashed border-edge" aria-label="New ticket in To do" onclick={()=>work.newTicket()}>
                  <Icon name="plus" size={14}/>New ticket
                </Button>
              {:else}
                <p class="empty text-sm text-faint">{allowed ? "Drop here" : "No tickets"}</p>
              {/if}
            {/each}
            {#if section.count>section.visible.length}
              <Button block class="justify-center!" onclick={()=>work.filters.columns[state]=section.visible.length+columnSize}>
                Show more ({section.count-section.visible.length} remaining)
              </Button>
            {/if}
          </div>
        </section>
      {/if}
    {/each}
  </div>
  {#if drag}
    {#if other.length}
      <div class="tray">
        {#each other as item (item.state)}
          <div class="drop-slot" class:highlight={over===item.state} data-lane={item.state}>
            <TicketStatus state={item.state} iconOnly/>{item.name}
          </div>
        {/each}
      </div>
    {/if}
    <div class="preview" aria-hidden="true" style:left={point.x+"px"} style:top={point.y+"px"}
      class:flipX={point.flipX} class:flipY={point.flipY}>
      <p class="flex gap-2 text-sm"><span class="num text-faint">{drag.id}</span>
        {#if target}<span class="text-accent-ink">{target.disabled || target.name}</span>{/if}
      </p>
      <p class="mt-1 truncate font-medium">{drag.title}</p>
    </div>
  {/if}
</div>

<style>
  .board {
    display:flex; height:100%; overflow-x:auto; overscroll-behavior-x:contain;
    gap:10px; padding:8px 12px 0;
  }
  .lane {
    flex:1 0 clamp(224px,25cqw - 14px,290px); min-width:0; display:grid;
    grid-template-rows:auto minmax(0,1fr); align-content:start;
    border-radius:10px; border:1px solid transparent;
  }
  .heading { display:flex; align-items:center; justify-content:space-between; height:36px; padding:0 6px 2px 9px; }
  .stack { overflow-y:auto; padding:2px 4px 16px; }
  .stack > :global(* + *) { margin-top:8px; }
  .empty { display:grid; height:40px; place-items:center; border-radius:8px; background:color-mix(in srgb,var(--color-panel) 65%,transparent); }
  .moving, .moving :global(button) { cursor:grabbing; user-select:none; -webkit-user-select:none; }
  .tray {
    display:flex; flex-wrap:wrap; justify-content:center; gap:6px; padding:6px; border:1px solid var(--color-edge);
    border-radius:10px; background:var(--color-panel); position:absolute; bottom:14px; left:50%; transform:translateX(-50%);
    width:max-content; max-width:calc(100% - 24px); box-shadow:0 4px 20px #0002;
  }
  .drop-slot { display:flex; align-items:center; gap:6px; padding:12px; border:1px dashed var(--color-edge); border-radius:6px; }
  .lane.allowed { border-color:var(--color-edge); border-style:dashed; }
  .lane.highlight, .drop-slot.highlight { border:1px solid var(--color-accent); background:var(--color-accent-fill); }
  .preview {
    position:absolute; z-index:2; width:min(216px,44%); padding:10px 12px; pointer-events:none; border-radius:8px;
    background:var(--color-panel); border:1px solid var(--color-edge); box-shadow:0 6px 20px #0003;
    transform:translate(var(--dx,12px),var(--dy,12px));
  }
  .flipX { --dx:calc(-100% - 12px); }
  .flipY { --dy:calc(-100% - 12px); }
</style>
