<script lang="ts">
  import Button from "./Button.svelte";
  import Icon from "./Icon.svelte";

  // A command only the human can run: one line that scrolls, with its copy button beside it.
  let { command }: { command: string } = $props();
  let copied = $state(false);
  async function copy() {
    try {
      await navigator.clipboard.writeText(command);
      copied = true;
      setTimeout(() => (copied = false), 1500);
    } catch {
      copied = false; // the command stays selectable
    }
  }
</script>

<span class="grid w-fit max-w-full min-w-0 grid-cols-[minmax(0,max-content)_auto] items-center rounded bg-canvas pl-2 text-sm">
  <code class="selectable overflow-x-auto font-mono whitespace-nowrap text-ink [scrollbar-width:none]">{command}</code>
  <Button size="xs" icon aria-label={copied ? "Copied" : `Copy command: ${command}`} title={copied ? "Copied" : "Copy"} onclick={copy}>
    <Icon name={copied ? "check" : "copy"} size={14} />
  </Button>
</span>
