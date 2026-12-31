<script lang="ts">
  import { onMount, untrack } from "svelte";
  import { store } from "$lib/store.svelte";
  import { managerAllows, work } from "$lib/work.svelte";
  import type { WorkChange, WorkManager, WorkTicket } from "$lib/work";
  import { ticketActions, ticketPlan, ticketTransitions, type TicketAction } from "./ticketDetail";
  import Button from "../Button.svelte";
  import MenuItem from "../MenuItem.svelte";
  import Icon from "../Icon.svelte";
  import AssigneeAvatar from "./AssigneeAvatar.svelte";
  import TicketStatus from "./TicketStatus.svelte";
  import { ruleHint } from "./ticketRules";
  import TicketPriority from "./TicketPriority.svelte";

  let { ticket:initial, anchor:trigger, field, action, onclose }: {
    ticket:WorkTicket; anchor:HTMLButtonElement; field:NonNullable<WorkChange["property"]>; action:string; onclose:()=>void;
  } = $props();

  const {ticket,anchor} = untrack(()=>({ticket:initial,anchor:trigger}));
  type Choice = {
    value:string; name:string; current?:boolean; disabled?:string;
    manager?:WorkManager; state?:WorkTicket["state"]; run?:TicketAction;
  };
  const dispatch=ticketActions();
  const plan=$derived(ticketPlan(ticket));
  const owner=$derived(work.data.managers.find(m=>m.id===ticket.manager));
  const stale=$derived(work.byID.get(ticket.id)?.rev!==ticket.rev);
  const locked=$derived(!!work.readError || !!work.saving || stale);
  const blocked=$derived.by(()=>{
    if (stale) return "This ticket changed. Open the menu again.";
    if (plan.handedOff) return "Manage this ticket from its goal.";
    if (["assignee","agent","project"].includes(field)) {
      if (!plan.canEdit || ticket.sessions.length) return "Worker settings are fixed after launch.";
      if (plan.children.length) return "Edit the plan to change its workers.";
      if (plan.parent && field!=="agent") return "This subtask belongs to "+plan.parent.id+".";
      if (field==="project" && ticket.link) return "Remove the linked issue before changing projects.";
    }
    return "";
  });
  const choices=$derived.by(():Choice[]=>{
    if (blocked) return [];
    switch (field) {
      case "priority": return ["Normal","High","Urgent"].map((name,i)=>({value:String(i),name,current:i===ticket.priority})).reverse();
      case "agent": return [["","Project default"],["claude","Claude"],["codex","Codex"],["opencode","OpenCode"]]
        .map(([value,name])=>({name,value,current:value===(ticket.agent || "")}));
      case "assignee": return work.data.managers.map(manager=>{
        const current=manager.id===ticket.manager;
        const allowed=ticket.projects.every(id=>{
          const project=store.projectByName(id);
          return !!project && managerAllows(manager,project);
        });
        return {value:manager.id,name:manager.name,manager,current,
          disabled:manager.paused ? "Paused" : !allowed && !current ? "No access" : ""};
      });
      case "project": return store.projects.filter(p=>p.kind!=="stack" && owner && managerAllows(owner,p))
        .map(p=>({value:p.name,name:store.displayNameFor(p.name),current:ticket.projects.length===1 && p.name===ticket.projects[0]}));
      case "status": return ticketTransitions(ticket,plan).map(item=>({...item,value:item.run}));
      default:return [];
    }
  });
  let menu:HTMLDivElement;
  let input=$state<HTMLInputElement>();
  let query=$state("");
  let labels=$state<string[]>(untrack(()=>[...ticket.labels]));
  const known=$derived([...new Set([...ticket.labels,...work.data.tickets.flatMap(t=>t.labels),...work.data.managers.flatMap(m=>m.ticketRules?.flatMap(r=>r.labels ?? []) ?? [])])]);
  const suggestions=$derived(known.filter(l=>!labels.includes(l) && matches(l)).slice(0,8));
  const visible=$derived(choices.filter(c=>matches(c.name)));
  const label=$derived(query.trim());
  const canAdd=$derived(!!label && !labels.includes(label) && labels.length<20);
  function automatic(change:Partial<WorkTicket>, manager=owner) {
    if (ticket.state!=="draft" || ticket.manualOnly || ticket.parent || ticket.link || ticket.attempts ||
        ticket.sessions.length || plan.children.length || ticket.after.length || ticket.delivery) return "";
    return ruleHint(manager,{...ticket,...change});
  }
  const labelHint=$derived(field==="labels" && automatic({labels:canAdd ? [...labels,label] : labels}));
  function choiceHint(c:Choice) {
    if (c.disabled || c.current) return "";
    if (field==="assignee") return automatic({},c.manager);
    if (field==="project") return automatic({projects:[c.value]});
    if (field==="agent") return automatic({agent:c.value});
    return "";
  }
  function matches(value:string) {return value.toLowerCase().includes(query.trim().toLowerCase());}
  function focusable() {return [...menu.querySelectorAll<HTMLElement>("input,button:not(:disabled)")];}
  function close(focus=true) {
    onclose();
    if (focus && anchor.isConnected) anchor.focus({preventScroll:true});
  }
  function select(c:Choice) {
    if (locked || c.disabled) return;
    close();
    if (c.run) dispatch(ticket,c.run);
    else if (!c.current) void work.setProperty(ticket,field,c.value,c.manager?.rev);
  }
  function add(text:string) {
    if (text && !labels.includes(text) && labels.length<20) labels=[...labels,text];
    query="";
    input?.focus();
  }
  function save() {
    if (locked || blocked || (label && !canAdd)) return;
    const updated=canAdd ? [...labels,label] : labels;
    close();
    if (JSON.stringify(updated)!==JSON.stringify(ticket.labels)) void work.setProperty(ticket,"labels",updated);
  }
  function portal(node:HTMLElement) {
    document.body.appendChild(node);
    return {destroy:()=>node.remove()};
  }
  onMount(()=>{
    const rect=anchor.getBoundingClientRect();
    const below=window.innerHeight-rect.bottom-12;
    const above=rect.top-12;
    const up=below<Math.max(145,menu.offsetHeight) && above>below;
    menu.style.left=Math.max(8,Math.min(rect.left,window.innerWidth-menu.offsetWidth-8))+"px";
    menu.style.maxHeight=Math.min(380,Math.max(90,up ? above : below))+"px";
    if (up) menu.style.bottom=window.innerHeight-rect.top+4+"px";
    else menu.style.top=rect.bottom+4+"px";
    (input || menu.querySelector<HTMLElement>("[aria-current=true]:enabled") || focusable()[0] || menu).focus({preventScroll:true});
    function outside(e:Event) {
      const node=e.target as Node;
      if (!(node instanceof Node) || (!menu.contains(node) && !anchor.contains(node))) close(false);
    }
    function key(e:KeyboardEvent) {
      if (e.key==="Escape") {e.preventDefault();e.stopPropagation();close();return;}
      if (!menu.contains(e.target as Node)) return;
      if (e.key==="Tab" && field!=="labels") { close(); return; }
      if (e.key==="Enter" && e.target===input && !e.isComposing) {
        e.preventDefault(); e.stopPropagation();

        if (field==="labels") { if (canAdd) add(label); else if (!label) save(); }
        else {const first=visible.find(c=>!c.disabled); if (first) select(first);}
        return;
      }
      if (!["ArrowDown","ArrowUp","Home","End","Tab"].includes(e.key)) return;
      if (e.target===input && ["Home","End"].includes(e.key)) return;
      e.preventDefault(); e.stopPropagation();
      const items=focusable();
      const index=items.indexOf(document.activeElement as HTMLElement);
      const direction=e.key==="ArrowUp" || e.shiftKey ? -1 : 1;
      items[e.key==="Home" ? 0 : e.key==="End" ? items.length-1 : (index+direction+items.length)%items.length]?.focus();
    }
    window.addEventListener("pointerdown",outside,true);
    window.addEventListener("scroll",outside,true);
    window.addEventListener("resize",outside);
    window.addEventListener("keydown",key,true);
    return ()=>{
      window.removeEventListener("pointerdown",outside,true);
      window.removeEventListener("scroll",outside,true);
      window.removeEventListener("resize",outside);
      window.removeEventListener("keydown",key,true);
    };
  });
</script>

<div use:portal data-ticket-menu bind:this={menu} role={field==="labels" ? "dialog" : "menu"} aria-label={action}
  class="fixed z-50 max-h-[380px] w-64 max-w-[calc(100vw-16px)] overflow-y-auto rounded-lg border border-edge bg-panel p-1 text-ink shadow-xl"
  tabindex="-1">
  {#if blocked}
    <p class="p-2 text-sm text-ink-2">{blocked}</p>
  {:else if field==="labels"}
    <div class="p-1">
      <input class="lola-field w-full" aria-label="Find or create label" placeholder="Find or create label" bind:this={input} bind:value={query} maxlength="80"/>
      {#if labels.length}
        <div class="mt-2 flex flex-wrap gap-1">
          {#each labels as item (item)}
            <Button size="xs" class="max-w-full rounded-full! bg-sel text-ink!" aria-label={"Remove "+item}
              onclick={()=>labels=labels.filter(l=>l!==item)}><span class="truncate">{item}</span><Icon name="x" size={12}/></Button>
          {/each}
        </div>
      {/if}
      <div class="mt-1 max-h-36 overflow-y-auto">
        {#if canAdd && !known.includes(label)}
          <Button block variant="accent" onclick={()=>add(label)}><Icon name="plus" size={14}/><span class="truncate">Add “{label}”</span></Button>
        {/if}
        {#each suggestions as item (item)}
          <Button block disabled={labels.length>=20} class="text-ink-2!" onclick={()=>add(item)}><Icon name="tag" size={14}/><span class="truncate">{item}</span></Button>
        {/each}
      </div>
      {#if labelHint}<p class="mt-2 text-sm text-orange">{labelHint}</p>{/if}
      <div class="mt-2 flex items-center justify-end gap-1 border-t border-edge pt-2">
        <Button onclick={()=>close()}>Cancel</Button>
        <Button variant="primary" disabled={locked || (!!label && !canAdd)} onclick={save}>Save labels</Button>
      </div>
    </div>
  {:else}
    {#if choices.length>7}
      <input class="lola-field mb-1 w-full" placeholder={"Find "+field} aria-label={"Find "+field} bind:this={input} bind:value={query}/>
    {:else}
      <div class="px-2 pt-1.5 pb-1 text-sm font-medium text-faint">{field==="status" ? "Change status" : field==="agent" ? "Worker agent" : field[0].toUpperCase()+field.slice(1)}</div>
    {/if}
    {#each visible as item (item.value)}
      {@const hint=choiceHint(item)}
      <MenuItem trailing={item.current ? "✓" : ""} aria-current={item.current || undefined}
        aria-label={item.disabled ? item.name+" · "+item.disabled : item.name} disabled={locked || !!item.disabled} onclick={()=>select(item)}>
        {#snippet leading()}
          {#if item.manager}<AssigneeAvatar manager={item.manager} size={18}/>
          {:else if field==="priority"}<TicketPriority priority={Number(item.value)} iconOnly/>
          {:else if item.state}<TicketStatus state={item.state} iconOnly/>
          {:else}<Icon name={field==="project" ? "folder" : "cpu"} size={14} class="text-faint"/>{/if}
        {/snippet}
        <span class="flex items-center gap-2">
          <span class="min-w-0 flex-1 truncate">{item.name}</span>
          {#if item.disabled}<span class="text-sm">{item.disabled}</span>{/if}
        </span>
      </MenuItem>
      {#if hint}<p class="px-2 pt-0.5 pb-2 text-sm text-orange">{hint}</p>{/if}
    {:else}
      <p class="p-2 text-sm text-ink-2">{query ? "No matches" : "No available changes"}</p>
    {/each}
  {/if}
</div>
