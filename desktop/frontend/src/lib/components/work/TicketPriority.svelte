<script lang="ts">
  let { priority=0, iconOnly=false }: {priority?:number; iconOnly?:boolean}=$props();
</script>

<span class="inline-flex items-center gap-1.5 align-middle">
  <svg width="15" height="15" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true" class={priority===2 ? "text-[#f76b15]" : priority ? "text-ink-2" : "text-faint"}>
    {#if priority===2}
      <rect x="1" y="1" width="14" height="14" rx="3"/>
      <path d="M8 4.4v4.1m0 2.8v.1" stroke="white" stroke-width="1.65" stroke-linecap="round"/>
    {:else}
      <rect x="2" y="9" width="3" height="4" rx=".8"/>
      <rect x="6.5" y="6" width="3" height="7" rx=".8"/>
      <rect x="11" y="3" width="3" height="10" rx=".8" opacity={priority ? 1 : .35}/>
    {/if}
  </svg>
  <span class:sr-only={iconOnly}>{priority===2 ? "Urgent" : priority ? "High" : "Normal"}</span>
</span>
