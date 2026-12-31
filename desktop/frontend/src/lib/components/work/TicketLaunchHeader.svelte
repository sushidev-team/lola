<script lang="ts">
  import type { WorkManager } from "$lib/work";
  import AssigneeAvatar from "./AssigneeAvatar.svelte";
  import HelpText from "../HelpText.svelte";

  let { title, manager }: { title:string; manager?:WorkManager } = $props();
</script>

<div class="flex min-w-0 items-center gap-2">
  <h2 class="min-w-0 max-w-[74%] shrink-0 text-[18px] leading-7 font-semibold tracking-[-.02em]">{title}</h2>
  {#if manager}
    <span class="ml-auto flex min-w-0 items-center gap-1.5 text-sm text-ink-2">
      <AssigneeAvatar {manager} size={19}/><span class="truncate">{manager.name}</span>
    </span>
  {/if}
  <HelpText label="permissions and costs"
    detail="Workers use project tools and permissions. They’re asked to keep changes local, but a worktree alone doesn’t block publishing. Agent usage may incur charges. Retries count toward the launch limit."/>
</div>
