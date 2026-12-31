<script lang="ts">
  import { store } from "$lib/store.svelte";
  import { work } from "$lib/work.svelte";
  import type { NoticeLevel } from "$lib/workUpdates";
  import { managerNotices } from "./noticeSettings.svelte";
  import Button from "../Button.svelte";
  import Select from "../Select.svelte";
  import SettingsGroup from "../SettingsGroup.svelte";

  const description: Record<NoticeLevel,string> = {
    all: "Reports, replies and items that need your attention.",
    attention: "Questions, errors, proposed tasks and tickets that need you.",
    off: "You can still find updates in Work.",
  };
  const id = $props.id();

  function preview() {
    const owner = work.data.managers.find(m => m.id === "lola") ?? work.data.managers[0];
    store.setFlash("Preview · New report ready", "good", {
      manager: { id: owner?.id ?? "", name: owner?.name ?? "Lola", pose: "done", preview: true },
    });
  }
</script>

<SettingsGroup title="Managers" description="Show updates inside Lola while you work.">
  <div class="grid min-w-0 gap-1.5">
    <label for={id}>In-app notifications</label>
    <Select {id} class="w-full"
      value={managerNotices.level} onchange={e => managerNotices.set(e.currentTarget.value as NoticeLevel)}>
      <option value="all">All manager updates</option>
      <option value="attention">Needs you only</option>
      <option value="off">Off</option>
    </Select>
    <p class="text-sm text-faint">{description[managerNotices.level]}</p>
  </div>
  <div class="flex flex-wrap items-center justify-between gap-2">
    <Button variant="secondary" onclick={preview} disabled={!!store.flash && !store.flash.manager?.preview}>Preview notification</Button>
    <span class="text-sm {managerNotices.temporary ? 'text-orange' : 'text-faint'}">
      {managerNotices.temporary ? "Only for this session" : "Saved immediately on this Mac"}
    </span>
  </div>
</SettingsGroup>
