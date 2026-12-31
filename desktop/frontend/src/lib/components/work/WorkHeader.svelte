<script lang="ts">
  import type { Snippet } from "svelte";
  import { work } from "$lib/work.svelte";
  import Button from "../Button.svelte";
  import HelpText from "../HelpText.svelte";
  import Icon from "../Icon.svelte";

  let { title, subtitle="", help, menuButton, leading, children, inert=false, wrap=false }: {
    title:string;
    subtitle?:string;
    help?:{label:string;detail:string};
    menuButton:Snippet;
    leading?:Snippet;
    children:Snippet;
    inert?:boolean;
    wrap?:boolean;
  } = $props();
</script>

<header class="flex min-w-0 items-center gap-2 border-b border-edge px-4 {wrap ? 'flex-wrap py-2.5' : 'py-3'}" {inert}>
  {@render menuButton()}
  {@render leading?.()}
  <div class="mr-auto min-w-0 {wrap ? 'flex-1 basis-36' : ''}">
    <div class="flex items-center gap-1">
      <h1 class="truncate text-xl font-semibold" title={title}>{title}</h1>
      {#if help}<HelpText {...help}/>{/if}
    </div>
    {#if subtitle}<div class="truncate text-sm text-faint" title={subtitle}>{subtitle}</div>{/if}
  </div>
  {@render children()}
  <Button icon aria-label="Refresh work" title="Refresh work" disabled={!!work.saving} onclick={()=>work.refresh()}><Icon name="refresh-cw" size={14}/></Button>
</header>
