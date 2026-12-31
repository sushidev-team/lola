<script lang="ts">
  // Desktop commands first. Control-specific navigation stays with its control.
  import Icon from "$lib/components/Icon.svelte";
  import Keycaps from "$lib/components/Keycaps.svelte";
  import { nav } from "$lib/nav.svelte";
  import Modal from "$lib/components/Modal.svelte";

  const groups: { title: string; keys: [string, string][] }[] = [
    { title: "Navigation", keys: [
      ["⌘⇧G", "Git workspace / previous view"],
      ["T", "Team chores"],
      ["⌘K", "Open or close the command palette"],
      ["⌘B", "Show or hide sidebar"],
      ["⌘N", "Show or hide right sidebar"],
      ["⌘⇧E", "Focus sessions sidebar"],
      ["⌘J / ⌘⇧J", "Next / previous waiting session"],
      ["⌘/", "Keyboard shortcuts"],
    ] },
    { title: "Ticket editor", keys: [
      ["⌘B", "Bold selected text"],
      ["⌘I", "Italicize selected text"],
      ["⌘E", "Format as inline code"],
      ["⌘⇧7 / ⌘⇧8", "Numbered / bulleted list"],
      ["⌘↵", "Save ticket changes"],
      ["Esc", "Discard unsaved ticket text"],
    ] },
    { title: "Session", keys: [
      ["C", "New session"],
      ["⌘⇧N", "New temporary shell"],
      ["⌘L", "Focus conversation composer"],
      ["⌘\\", "Terminal / conversation"],
      ["⌘⇧D", "Show or hide changes"],
      ["⌘T / ⌘W", "New shell / close active tab"],
      ["⌘.", "Stop the current turn"],
      ["⌘⇧K", "Kill session…"],
      ["⌘⇧O", "Open pull request in browser"],
      ["⌘⇧R", "Run configured review"],
    ] },
    { title: "Preview", keys: [
      ["⌘⇧P", "Open preview / return to previous view"],
      ["⌘⇧G", "Close Preview and open Git"],
      ["⌘L", "Edit the current page address"],
      ["↓ / ↑, Return", "Choose and open a recent address"],
      ["⌘⌥I", "Toggle developer tools"],
      ["C", "Comment on a page element"],
      ["⌘⇧Enter", "Send preview feedback"],
      ["⌘W / middle-click", "Close a tab, or Preview on the last tab"],
      ["⌘D", "Duplicate the current page and viewport"],
      ["⌘T", "Open a blank tab and enter an address"],
      ["⌘⌥← / ⌘⌥→", "Previous / next preview tab"],
      ["⌘R", "Reload the current page"],
      ["⌘B", "Show or hide the page sidebar"],
    ] },
    { title: "Project Git", keys: [
      ["⌘F", "Search commit history"],
      ["⌘ + click", "Select commits to compare"],
      ["← / →", "Resize focused column divider"],
      ["↑ / ↓", "Resize focused section divider"],
      ["Esc", "Back to the previous view"],
    ] },
    { title: "Focused controls", keys: [
      ["↑ / ↓", "Navigate sessions or timeline"],
      ["Home / End", "First / last session"],
      ["Enter", "Open selected item"],
      ["Esc", "Close dialog or move focus back"],
      ["Ctrl-Q", "Release terminal keyboard focus"],
      ["⌥ + arrows", "Move projects or folders"],
      ["⌥↓ / ⌥↑", "Next / previous command palette section"],
      ["⌘L", "Show or hide actions for the selected palette result"],
    ] },
    { title: "Host sessions", keys: [
      ["⌘⇧H", "New SSH session"],
      ["⌘⇧L", "Take or return control"],
      ["⌘⇧A", "Review next approval"],
    ] },
  ];

  let query = $state("");
  const shown = $derived.by(() => {
    const words = query.toLocaleLowerCase().split(/\s+/).filter(Boolean);
    return groups
      .map((g) => ({ ...g, keys: g.keys.filter(([k, d]) => words.every((w) => `${g.title} ${d} ${k}`.toLocaleLowerCase().includes(w))) }))
      .filter((g) => g.keys.length);
  });
  // Two columns of near-equal height, in reading order: each group goes to the shorter one.
  const columns = $derived.by(() => {
    const out: (typeof groups)[] = [[], []];
    const height = [0, 0];
    for (const g of shown) {
      const at = height[1] < height[0] ? 1 : 0;
      out[at].push(g);
      height[at] += g.keys.length + 2;
    }
    return out.filter((c) => c.length);
  });
</script>

<Modal title="Keyboard shortcuts" onClose={() => nav.closeOverlay()} width="800px">
  <div class="relative mb-5">
    <Icon name="search" size={14} class="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-faint" />
    <input data-initial-focus class="h-8 w-full rounded border border-edge bg-canvas pl-8! text-ink" type="text" spellcheck="false" autocomplete="off" aria-label="Filter shortcuts" placeholder="Filter by name or key" bind:value={query} />
  </div>
  <!-- A fixed floor, so the dialog does not jump while the list narrows. -->
  <div class="min-h-[min(30rem,52vh)]">
    <div class="grid gap-x-10 gap-y-6 sm:grid-cols-2">
      {#each columns as column}
        <div class="flex min-w-0 flex-col gap-6">
          {#each column as g (g.title)}
            <section>
              <h3 class="label mb-1.5 text-faint">{g.title}</h3>
              <ul>
                {#each g.keys as [k, d] (k)}
                  <li class="flex min-h-8 items-center gap-4 border-b border-edge/40 py-1 last:border-b-0">
                    <span class="min-w-0 flex-1 text-ink">{d}</span>
                    <Keycaps keys={k} />
                  </li>
                {/each}
              </ul>
            </section>
          {/each}
        </div>
      {/each}
    </div>
    {#if !shown.length}
      <div class="grid justify-items-center gap-1 py-20 text-center" role="status">
        <p class="text-ink">No shortcut matches “{query.trim()}”</p>
        <p class="text-sm text-faint">Try an action, such as “review”, or a key, such as “⌘K”.</p>
      </div>
    {/if}
  </div>
  <p class="copy mt-5 text-sm text-faint">⌘ commands also work from text fields and terminals. On Windows and Linux, use Ctrl instead of ⌘.</p>
</Modal>
