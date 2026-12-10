<script lang="ts" module>
  export type Tag = { value: string; label: string; mono?: boolean };
  export type Suggestion = { value: string; label: string; hint?: string };
</script>

<script lang="ts">
  // A tag input with suggestions (ARIA combobox + listbox): chips for what is
  // chosen, one text field that filters the suggestions, and free entry for
  // anything not suggested. Enter adds the highlighted suggestion or the typed
  // text; Backspace in an empty field removes the last chip; Escape closes the
  // list (and stops there, so a surrounding dialog stays open).
  //
  // Keyboard: focus stays in the field (aria-activedescendant names the
  // highlighted option). ↓/↑ open the list and move through it, wrapping;
  // Home/End jump while it is open; the highlighted option scrolls into view.
  import Button from "$lib/components/Button.svelte";
  import Icon from "$lib/components/Icon.svelte";

  let {
    label,
    tags,
    suggestions,
    onlySuggestions = false,
    placeholder = "",
    error = "",
    onAdd,
    onRemove,
  }: {
    label: string;
    tags: Tag[];
    suggestions: Suggestion[];
    onlySuggestions?: boolean;
    placeholder?: string;
    error?: string;
    /** Returns false when the text was refused (the field keeps it). */
    onAdd: (text: string) => boolean;
    onRemove: (value: string) => void;
  } = $props();

  const id = $props.id();
  let query = $state("");
  let open = $state(false);
  let active = $state(-1);
  let input = $state<HTMLInputElement>();

  const shown = $derived.by(() => {
    const q = query.trim().toLowerCase();
    const matches = suggestions.filter((s) => !q || s.label.toLowerCase().includes(q) || s.value.toLowerCase().includes(q));
    return onlySuggestions ? matches : matches.slice(0, 8);
  });

  function add(text: string) {
    if (!text.trim()) return;
    if (onAdd(text.trim())) {
      query = "";
      active = -1;
    }
  }

  const listOpen = $derived(open && shown.length > 0);

  function move(to: number) {
    open = true;
    const n = shown.length;
    if (!n) return;
    active = ((to % n) + n) % n;
    // The list renders on open; scroll once it is there.
    queueMicrotask(() => document.getElementById(`${id}-opt-${active}`)?.scrollIntoView?.({ block: "nearest" }));
  }

  function onkeydown(e: KeyboardEvent) {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      move(listOpen ? active + 1 : 0);
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      move(listOpen ? (active < 0 ? shown.length - 1 : active - 1) : shown.length - 1);
    } else if ((e.key === "Home" || e.key === "End") && listOpen && active >= 0) {
      e.preventDefault();
      move(e.key === "Home" ? 0 : shown.length - 1);
    } else if (e.key === "Enter") {
      e.preventDefault();
      const choice = open ? shown[active] : undefined;
      if (choice) add(choice.value);
      else if (!onlySuggestions) add(query);
      else if (open && query.trim() && shown.length) add(shown[0].value);
    } else if (e.key === "Escape") {
      if (open) {
        e.stopPropagation();
        open = false;
        active = -1;
      }
    } else if (e.key === "Backspace" && query === "" && tags.length > 0) {
      onRemove(tags[tags.length - 1].value);
    }
  }
</script>

<div class="relative grid gap-1">
  <div class="flex min-h-9 flex-wrap items-center gap-1.5 rounded border border-edge bg-canvas px-1.5 py-1 focus-within:border-accent">
    {#each tags as tag (tag.value)}
      <span class="inline-flex items-center gap-1 rounded bg-panel py-0.5 pl-2 pr-0.5 text-sm text-ink {tag.mono ? 'font-mono' : ''}">
        {tag.label}
        <Button size="xs" icon aria-label={`Remove ${tag.label}`} onclick={() => { onRemove(tag.value); input?.focus(); }}>
          <Icon name="x" size={12} />
        </Button>
      </span>
    {/each}
    <input
      bind:this={input}
      class="min-w-[8rem] flex-1 bg-transparent px-1 py-0.5 text-ink outline-none placeholder:text-placeholder"
      role="combobox"
      aria-label={label}
      aria-expanded={listOpen}
      aria-controls={listOpen ? `${id}-list` : undefined}
      aria-haspopup="listbox"
      aria-autocomplete="list"
      aria-activedescendant={listOpen && active >= 0 ? `${id}-opt-${active}` : undefined}
      aria-invalid={error ? "true" : undefined}
      spellcheck="false"
      autocomplete="off"
      {placeholder}
      bind:value={query}
      oninput={() => { open = true; active = onlySuggestions ? 0 : -1; }}
      onclick={() => (open = true)}
      onfocus={() => (open = true)}
      onblur={() => { open = false; active = -1; }}
      {onkeydown}
    />
  </div>
  {#if listOpen}
    <ul id={`${id}-list`} role="listbox" aria-label={`${label} suggestions`}
      class="absolute left-0 right-0 top-full z-20 mt-1 max-h-64 overflow-auto rounded border border-edge bg-panel py-1 shadow-lg">
      {#each shown as s, i (s.value)}
        <!-- Options are reached from the field (aria-activedescendant), so
             they take no focus themselves; a pointer press keeps the field's.
             A press adds on mousedown; a click with no press behind it (an
             assistive technology activating the option) adds on click. -->
        <!-- svelte-ignore a11y_click_events_have_key_events -->
        <li id={`${id}-opt-${i}`} role="option" aria-selected={i === active} tabindex="-1"
          data-active={i === active ? "" : undefined}
          class="flex cursor-pointer items-center justify-between gap-3 px-2.5 py-1.5 text-sm {i === active ? 'bg-edge text-ink' : 'text-ink'}"
          onmousedown={(e) => { e.preventDefault(); add(s.value); }}
          onclick={(e) => { if (e.detail === 0) { add(s.value); input?.focus(); } }}
          onmouseenter={() => (active = i)}>
          <span>{s.label}</span>
          {#if s.hint}<span class="text-faint">{s.hint}</span>{/if}
        </li>
      {/each}
    </ul>
  {/if}
  {#if onlySuggestions && open && !shown.length}
    <p role="status" class="text-sm text-faint">{query ? "No matches" : "No more options"}</p>
  {/if}
  {#if error}<p role="alert" class="text-sm text-bad">{error}</p>{/if}
</div>
