<script lang="ts">
  let { name, instructions = "", avatar = 0, size = 32, animate = false }:
    {name:string; instructions?:string; avatar?:number; size?:number; animate?:boolean} = $props();
  const colors = ["#92daec","#ffd093","#c2b2ff","#96e2bf","#ffaead","#ebbae5"];
  const seed = $derived(Array.from(name.trim().toLowerCase()).reduce((n,c) => (Math.imul(n,31) + c.codePointAt(0)!) >>> 0, 7));
  function role(text:string) {
    if (/delivery|coordinate|feature/.test(text)) return 0;
    if (/release|deploy|ship/.test(text)) return 1;
    if (/triage|backlog/.test(text)) return 3;
    if (/bug|debug|incident/.test(text)) return 4;
    if (/design|architecture/.test(text)) return 5;
    if (/quality|test|review/.test(text)) return 2;
    return undefined;
  }
  const style = $derived(avatar ? avatar-1 : role(name.toLowerCase()) ?? role(instructions.toLowerCase()) ?? seed%6);
  const color = $derived(colors[avatar ? style : (style + seed%3)%6]);
</script>

<svg width={size} height={size} viewBox="0 0 56 56" class="shrink-0" class:animate aria-hidden="true" fill={color}>
  {#if style === 0 || style === 4}
    <path d="M28 17V8" stroke={color} stroke-width="4"/>
    <circle cx="28" cy="7" r="4"/>
  {:else if style === 1 || style === 3}
    <path d="M8 24Q4 -4 23 14H33Q52 -4 48 24Z"/>
  {:else}
    <path d="M24 17Q12 1 27 6L29 11Q44 -3 38 12L33 18Z"/>
  {/if}
  <rect x="3" y="12" width="50" height="40" rx={style%2 ? 18 : 14}/>
  <rect x="8" y="18" width="40" height="28" rx="13" fill="#222439"/>
  <g class="eyes" fill="#fffdf7">
    <rect x="17" y="25" width="5" height="8" rx="2.5"/>
    <rect x="34" y="25" width="5" height="8" rx="2.5"/>
  </g>
  <path d="M24 36Q28 41 32 36" fill="none" stroke="#fffdf7" stroke-width="2.2" stroke-linecap="round"/>
  <path d="M14 35h4m20 0h4" stroke="#ffadad" stroke-width="2.5" stroke-linecap="round"/>
  {#if style === 2 || style === 4}
    <g fill="none" stroke="#bce9ff" stroke-width="1.4"><circle cx="19.5" cy="29" r="7"/><circle cx="36.5" cy="29" r="7"/><path d="M26.5 29h3"/></g>
  {/if}
  {#if style === 5 || style === 3}
    <path d="M40 11l4 -6 3 6 6 2 -6 3 -3 6 -4 -6 -5 -3Z" fill="#fff6ac"/>
  {/if}
</svg>

<style>
  @media (prefers-reduced-motion: no-preference) {
    .animate .eyes { transform-origin: 28px 29px; animation: blink 5.6s infinite; }
    @keyframes blink { 0%, 46%, 50%, 100% { transform:scaleY(1) } 48% { transform:scaleY(.08) } }
  }
</style>
