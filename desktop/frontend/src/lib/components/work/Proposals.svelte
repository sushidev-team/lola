<script lang="ts">
  import { work } from "$lib/work.svelte";
  import type { WorkProposal } from "$lib/work";
  import ProposalGroup from "./ProposalGroup.svelte";

  let { manager }: { manager?:string } = $props();
  const managers = $derived(new Map(work.data.managers.map(m=>[m.id,m])));
  const items = $derived(work.proposals.filter(p => !manager || p.manager===manager));
  const groups = $derived.by(()=>{
    const grouped = new Map<number,WorkProposal[]>();
    for (const p of items) {
      const key=p.replyId || p.id;
      const group=grouped.get(key);
      if (group) group.push(p);
      else grouped.set(key,[p]);
    }
    return [...grouped.values()];
  });
</script>

{#if items.length}
  <section class="mb-6 max-w-[860px]" aria-label="Proposed tasks">
    <h2 class="text-lg font-semibold">Proposed tasks <span class="ml-1 num text-orange">{items.length}</span></h2>
    {#each groups as group (group[0].replyId || group[0].id)}
      {@const first=group[0]}
      <ProposalGroup items={group} author={managers.get(first.manager)} source={first.source} portrait={!manager}/>
    {/each}
  </section>
{/if}
