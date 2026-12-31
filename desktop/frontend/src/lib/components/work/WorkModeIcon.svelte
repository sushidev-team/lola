<script lang="ts">
  import { store } from "$lib/store.svelte";
  import { work } from "$lib/work.svelte";
  import { managerNotices } from "./noticeSettings.svelte";
  import Icon from "../Icon.svelte";
  import LolaSprite from "./LolaSprite.svelte";

  // Once a toast has gone, leave one quiet cue on the existing Work switch.
  // Never run an animation for every item in the inbox.
  const owner = $derived.by(() => {
    if (!store.alive || work.readError || managerNotices.level === "off") return;
    const managers = new Map(work.data.managers.filter(m => !m.paused).map(m => [m.id, m]));
    for (const list of [work.questions, work.proposals, work.inboxTickets]) {
      for (const item of list) {
        const manager = managers.get(item.manager);
        if (manager) return manager;
      }
    }
  });
</script>

{#if owner}
  <span aria-hidden="true" class="relative inline-grid h-[13px] w-[13px] place-content-center" data-work-attention>
    <LolaSprite manager={owner} name={owner.name} instructions={owner.instructions} avatar={owner.avatar}
      size={22} reaction="idle" />
    <span class="absolute -top-0.5 -right-0.5 size-1.5 rounded-full bg-warn ring-1 ring-panel"></span>
  </span>
{:else}
  <Icon name="layers" size={13}/>
{/if}
