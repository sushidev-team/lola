<script lang="ts" module>
  export type KeyPart = { kind: "chord"; keys: string[]; text: string } | { kind: "word"; text: string };

  // "⌘⇧N / ⌘W" is two chords; "⌘ + click" is a key and a word. A bare "/" with no
  // spaces is the slash key itself.
  export function keyParts(value: string): KeyPart[] {
    return value.split(/( \/ | \+ |, )/).filter(Boolean).map((text): KeyPart => {
      if (/^( \/ | \+ |, )$/.test(text) || /^(middle-click|click|arrows)$/.test(text)) return { kind: "word", text: text.trim() };
      return { kind: "chord", keys: text.match(/[⌘⇧⌥⌃]|Ctrl(?=-)|[^⌘⇧⌥⌃-]+/g) ?? [text], text };
    });
  }
</script>

<script lang="ts">
  let { keys }: { keys: string } = $props();
  const parts = $derived(keyParts(keys));
</script>

<span class="inline-flex shrink-0 items-center gap-1 whitespace-nowrap text-sm text-faint">
  {#each parts as part}
    {#if part.kind === "word"}<span>{part.text}</span>
    {:else}
      <span role="img" aria-label={part.text} class="inline-flex gap-0.5">
        {#each part.keys as key}<kbd aria-hidden="true" class="grid h-5 min-w-5 place-items-center rounded border border-edge/80 bg-sel/50 px-1 font-sans text-sm leading-none text-ink-2">{key}</kbd>{/each}
      </span>
    {/if}
  {/each}
</span>
