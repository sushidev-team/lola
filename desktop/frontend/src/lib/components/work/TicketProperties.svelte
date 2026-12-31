<script lang="ts">
  import { confirm } from "$lib/confirm.svelte";
  import { configuredRules, ruleAction, ruleHint } from "./ticketRules";
  import AssigneeAvatar from "./AssigneeAvatar.svelte";
  import type { WorkTicket } from "$lib/work";
  import { work, projectNames } from "$lib/work.svelte";
  import TicketStatus from "./TicketStatus.svelte";
  import TicketPriority from "./TicketPriority.svelte";
  import TicketProperty from "./TicketProperty.svelte";
  import { toMillis } from "$lib/time";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";

  let { ticket:t, close }: { ticket:WorkTicket; close?:()=>void } = $props();
  const parent = $derived(work.byID.get(t.parent));
  const waiting = $derived(t.sessions.some(id => work.waiting.some(w => w.id === id)));
  const siblings = $derived(parent ? (work.byParent.get(parent.id) ?? []).filter(v=>v.id!==t.id) : []);
  const canApply=$derived(t.state==="draft" && !t.parent && !t.link && !t.sessions.length && !t.attempts &&
    !t.after.length && !work.byParent.get(t.id)?.length && (t.manualOnly || work.manager?.ticketRules?.length));
  const matching=$derived(configuredRules(work.manager,t));
  function toggleAutomation() {
    const {id,rev,manualOnly}=t;
    const apply=()=>void work.change({op:"setProperty",ticketId:id,rev,property:"automation",ticket:{manualOnly:!manualOnly}});
    if (!manualOnly || matching.length!==1) return apply();
    const rule=matching[0];
    const manager=work.manager;
    confirm.ask({
      title:"Allow ticket rules?", subject:id+" · "+t.title, body:ruleHint(manager,t),
      fileGroups:rule.mode==="merge" ? [{text:"Files Lola may merge after checks",files:rule.files ?? []}] : undefined,
      confirmLabel:"Allow ticket rules", confirmVariant:rule.mode==="merge" ? "danger-solid" : "primary",
      onConfirm:()=>{
        if (manager?.rev!==work.manager?.rev || manager?.id!==work.manager?.id) {
          work.error="Manager settings changed. Review the ticket rules again.";
          return;
        }
        apply();
      },
    });
  }
  function stamp(at:string) {
    const time=toMillis(at);
    if (!Number.isFinite(time)) return "";
    const date=new Date(time);
    return date.toLocaleString(undefined,{month:"short",day:"numeric",year:date.getFullYear()===new Date().getFullYear() ? undefined : "numeric",hour:"2-digit",minute:"2-digit"});
  }
</script>

<aside class="min-h-0 overflow-y-auto border-l border-edge bg-panel p-4 [overflow-wrap:anywhere] {close ? 'absolute inset-x-0 bottom-0 z-20 max-h-[85%] rounded-t-xl border-t' : ''}" aria-label="Ticket properties">
  <div class="flex items-center justify-between">
    <h2 class="font-semibold">Properties</h2>
    {#if close}<Button icon aria-label="Close details" onclick={close}><Icon name="x" /></Button>{/if}
  </div>
  <dl>
    <dt>Status</dt>
    <dd>
      <TicketProperty ticket={t} field="status" chip>
        <TicketStatus state={t.state} {waiting} picker/>
      </TicketProperty>
    </dd>
    <dt>Assignee</dt>
    <dd>
      <TicketProperty ticket={t} field="assignee">
        {#if work.manager}
          <AssigneeAvatar manager={work.manager} size={18}/>
          <span class="min-w-0 truncate">{work.manager.name}</span>
        {:else}Unassigned{/if}
      </TicketProperty>
    </dd>
    <dt>Priority</dt>
    <dd><TicketProperty ticket={t} field="priority"><TicketPriority priority={t.priority}/></TicketProperty></dd>
    <dt>{t.projects.length>1 ? "Projects" : "Project"}</dt>
    <dd>
      <TicketProperty ticket={t} field="project">
        <Icon name="folder" class="text-faint" size={14}/>
        <span class="min-w-0 whitespace-normal">{projectNames(t.projects) || "Unscoped"}</span>
      </TicketProperty>
    </dd>
    <dt>Labels</dt>
    <dd>
      <TicketProperty ticket={t} field="labels">
        <span class="flex min-w-0 flex-wrap gap-1">
          {#each t.labels as label}
            <span class="max-w-full rounded-full bg-sel px-2 py-0.5 text-sm whitespace-normal text-ink-2">{label}</span>
          {:else}<span class="text-ink-2">None</span>{/each}
        </span>
      </TicketProperty>
    </dd>
    {#if canApply}
      <dt>Ticket rules</dt>
      <dd>
        <Button size="sm" class="max-w-full px-1.5!" disabled={!!work.saving || !!work.readError}
          aria-label="Apply ticket rules" aria-pressed={!t.manualOnly}
          onclick={toggleAutomation}>
          <Icon name={t.manualOnly ? "circle-pause" : "list-checks"} size={14}/>
          <span class="truncate">{t.manualOnly ? "Manual only" : matching.length>1 ? "Multiple rules" : matching.length===1 ? ruleAction(matching[0].mode).title : "Allowed"}</span>
        </Button>
      </dd>
    {/if}
    {#if t.delivery}
      <dt>Delivery</dt>
      <dd>{t.delivery==="merge" ? "Merge after checks" : t.delivery==="pr" ? "Open pull request" : "Local changes"}</dd>
    {/if}
  </dl>
  {#if parent}
    <section>
      <h2 class="mb-1.5 font-semibold">Parent ticket</h2>
      <Button block class="h-auto! whitespace-normal! px-0! text-left text-ink!" onclick={()=>work.open(parent)}>{parent.id} · {parent.title}</Button>
      {#if siblings.length}
        <h3 class="mt-3 mb-1 font-medium">Other subtasks</h3>
        {#each siblings as s (s.id)}
          <Button block class="min-w-0 px-0! text-ink-2!" onclick={()=>work.open(s)}>
            <TicketStatus state={s.state} iconOnly/><span class="truncate">{s.id} · {s.title}</span>
          </Button>
        {/each}
      {/if}
    </section>
  {/if}
  {#if t.created || t.updated}
    <section>
      <dl class="dates text-sm text-ink-2">
        {#if t.created}<dt>Created</dt><dd><time datetime={t.created}>{stamp(t.created)}</time></dd>{/if}
        {#if t.updated && t.updated!==t.created}<dt>Updated</dt><dd><time datetime={t.updated}>{stamp(t.updated)}</time></dd>{/if}
      </dl>
    </section>
  {/if}
</aside>

<style>
  aside { container-type:inline-size; }
  section { border-top:1px solid var(--color-edge); margin-top:12px; padding-top:12px; }
  dl { --row:28px; display:grid; grid-template-columns:84px minmax(0,1fr); gap:2px 10px; }
  dl.dates { --row:20px; }
  div + dl { margin-top:6px; }
  dt, dd { display:flex; align-items:center; min-width:0; min-height:var(--row); }
  dt { color:var(--color-ink-2); font-size:var(--text-sm); align-self:start; }
  dd { user-select:text; }
  @container (max-width:210px) {
    dl { grid-template-columns:minmax(0,1fr); row-gap:0; }
    dt { min-height:0; margin-top:6px; }
  }
</style>
