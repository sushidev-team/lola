<script lang="ts">
  import { untrack } from "svelte";
  import { store } from "$lib/store.svelte";
  import { nav } from "$lib/nav.svelte";
  import { confirm } from "$lib/confirm.svelte";
  import { sessionMenu } from "$lib/sessionmenu.svelte";
  import { work } from "$lib/work.svelte";
  import type { WorkSnapshot } from "$lib/work";
  import { groupUpdates, needsAction, stillRelevant, updateAutomation, updateLabel, updatesSince, type ManagerUpdate } from "$lib/workUpdates";
  import { managerNotices } from "./noticeSettings.svelte";

  // The desktop already gets status pushes in every workspace. Fetch Work only
  // on a new revision. The Work view keeps its existing poll for older daemons.
  let hidden = $state(document.hidden);
  const enabled = $derived(!hidden && store.alive && managerNotices.level!=="off");
  let previousHint=0;
  $effect(() => {
    if (!enabled || work.saving || nav.view==="work") return;
    const hint=store.status?.workVersion;
    if (!hint) return;
    const reset=hint<previousHint;
    previousHint=hint;
    if (!work.loaded || hint>work.data.version || reset) untrack(()=>void work.refresh());
  });

  // One short queue per window. Keep user-initiated confirmations and errors
  // ahead of passive activity, and never navigate away from an unsaved form.
  let previous: WorkSnapshot | undefined;
  let queue = $state.raw<ManagerUpdate[]>([]);
  let showing = $state.raw<ManagerUpdate[]>([]);
  const protectedView = $derived(!!nav.overlay || !!confirm.request || !!sessionMenu.request ||
    !!nav.pendingMode || !!work.saving || nav.view==="work" && (["settings","proposal","edit"].includes(work.page) || !!work.ticketEdits[work.ticketID]));

  function visible(u:ManagerUpdate) {
    if (nav.view!=="work") return false;
    if (work.page==="inbox") return needsAction(u);
    if (work.page==="chat") return work.manager?.id===u.manager;
    if (work.page==="ticket") return work.ticketID===u.ticket || work.byID.get(u.ticket)?.parent===work.ticketID;
    if (work.page==="overview") return work.manager?.id===u.manager && needsAction(u);
    return false;
  }
  function relevant(u:ManagerUpdate) {
    return enabled && (managerNotices.level==="all" || needsAction(u)) && !visible(u) &&
      stillRelevant(u,work.data,work.questions);
  }
  function open(items:ManagerUpdate[]) {
    if (protectedView || !items.every(relevant) || work.readError) return;
    const u=items[0];
    const inWork=nav.view==="work";
    nav.goWork();
    if (items.length>1) return work.go("inbox");
    if (u.kind==="proposal") {
      // The last Work page may belong to a different manager.
      if (!inWork) work.go("inbox");
      const proposal=work.proposals.find(p=>p.id===u.event);
      if (proposal) work.reviewProposal(proposal);
      else work.go("inbox");
      return;
    }
    const ticket=work.byID.get(u.ticket);
    if (ticket) {
      if (!inWork) work.go("tickets");
      work.open(ticket);
    } else {
      work.go("chat",u.manager,"",inWork);
    }
    work.focusEvent=u.event;
  }

  $effect(() => {
    const next=work.data;
    const level=managerNotices.level;
    if (!enabled || !work.loaded || work.readError) {
      previous=undefined;
      queue=[];
      return;
    }
    // A cached snapshot may predate a return from sleep or a muted period.
    // Wait for the first current image before comparing event IDs.
    if (!previous && (store.status?.workVersion ?? 0)>next.version) return;
    const fresh=previous && previous!==next ? updatesSince(previous,next,level,Date.now()) : [];
    previous=next;
    if (fresh.length) {
      untrack(()=>{
        const items=[...fresh.filter(relevant),...queue.filter(relevant)];
        queue=groupUpdates(items).slice(0,4).flat();
      });
    }
  });

  $effect(() => {
    const flash=store.flash;
    if (flash?.manager && !flash.manager.preview && (protectedView || work.readError || !showing.every(relevant))) {
      store.dismissFlash();
      return;
    }
    if (flash || protectedView || !queue.length || !enabled) return;
    const now=Date.now();
    const [items,...waiting]=groupUpdates(queue.filter(u=>now-u.at<45000 && relevant(u)));
    queue=waiting.flat();
    if (!items) return;
    const first=items[0];
    const manager=work.data.managers.find(m=>m.id===first.manager)!;
    const {text,action}=updateLabel(items,work.data);
    const attention=needsAction(first);
    showing=items;
    store.setFlash(text,attention ? "warn" : "good",{
      manager:{id:manager.id,name:manager.name,automation:updateAutomation(items,work.data),pose:attention ? "thinking" : "done"},
      action:{label:action, run:()=>open(items)},
    });
  });
</script>

<svelte:document onvisibilitychange={()=>hidden=document.hidden}/>
