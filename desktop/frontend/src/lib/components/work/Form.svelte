<script lang="ts">
  import type { AvatarGear } from "$lib/work";
  let {gear, part, seed, happy=false, animate=false}: {
    gear:AvatarGear; part:"head"|"body"|"back"|"effect"; seed:number; happy?:boolean; animate?:boolean
  }=$props();
  const c=$derived(gear.cloth), head=$derived(gear.head), body=$derived(gear.body);
  // A dark trim on a dark display makes the eyes disappear, including on saved designs.
  const rgb=$derived(parseInt(gear.trim.slice(1),16));
  const dim=$derived((rgb>>16)*.21+((rgb>>8)&255)*.72+(rgb&255)*.07<110);
  const t=$derived(dim && (head==="screen" || head==="hood") ? "#83f5ff" : gear.trim);
  const light="#fff7de", night="#20203b";
  const spread=$derived(43+seed%9);
</script>

{#if part==="head"}
  {#if head==="screen"}
    <path d="M-25 -75l-8 -24" stroke={c} stroke-width="5"/>
    <circle cx="-33" cy="-101" r="8" fill={t}/>
    <rect x="-52" y="-58" width="104" height="37" rx="12" fill={t}/>
    <rect x={-spread} y="-81" width={2*spread} height="82" rx={20+seed%12} fill={c}/>
    <path d="M-28 -65q14 -13 45 -7" stroke={light} stroke-width="5"/>
    <rect x="-32" y="-59" width="72" height="50" rx="18" fill={night}/>
    {#each [-9,19] as x}
      {#if happy}<path d={`M${x-6} -32q6 -13 12 0`} stroke={t} stroke-width="5"/>
      {:else}<rect x={x-4} y="-47" width="9" height="18" rx="4" fill={t} stroke="none"/>{/if}
    {/each}
    <path d="M0 -24q6 7 12 0" stroke={light} stroke-width="3"/>
    <path d="M-24 -25h7m41 0h7" stroke="#fd8995"/>
  {:else if head==="optic"}
    <!-- The cheek plate follows the neck while the fringe and smile stay exposed. -->
    <path d="M-32 -41L-17 -49L10 -43L17 -34L11 -19L0 -16L-4 -5L-22 -13L-29 -24Z" fill="#7788a0" stroke-width="3"/>
    <path d="M-26 -34L-19 -43L7 -40L-5 -32L-9 -16L-18 -20Z" fill="#dceaf1" stroke="none"/>
    <path d="M-18 -12L-17 -24L-7 -18M-26 -32L-17 -31" stroke-width="3"/>
    <rect x="-38" y="-40" width="14" height="22" rx="5" fill={c} stroke-width="3"/>
    <circle cx="0" cy="-31" r="13" fill="#3c1528" stroke="#1b1626" stroke-width="3"/>
    <g class:scanner={animate}>
      <circle cy="-31" r="9" fill={dim ? "#ff5647" : t} stroke="none"/>
      <circle cy="-31" r="5" fill="#ffefaf" stroke="none"/>
      <path d="M-16 -31H17" stroke={dim ? "#ff8274" : t} stroke-width="2"/>
    </g>
    <path d="M-6 -46L13 -42L17 -36" stroke="#edf9ff" stroke-width="3"/>
  {:else if head==="hood"}
    <path d="M-44 -5Q-63 -86 -4 -89Q47 -93 48 -37L52 -7Q37 11 22 5Q10 19 -4 9Q-25 16 -44 -5Z" fill={c}/>
    <path d="M-34 -33Q-28 -72 5 -67Q42 -65 41 -31Q41 2 5 0Q-30 2 -34 -33Z" fill={night}/>
    <path d="M-32 -62Q-19 -85 4 -80" stroke={light} opacity=".82" stroke-width="6"/>
    {#each [-9,21] as x}
      {#if happy}<path d={`M${x-6} -27q6 -13 12 0`} stroke={t} stroke-width="5"/>
      {:else}<ellipse cx={x} cy="-34" rx="5.5" ry="10" stroke="none" fill={light}/>{/if}
    {/each}
    <path d="M-1 -21q7 9 14 0" stroke={t}/><path d="M-22 -22h6m43 0h6" stroke="#ff9bad"/>
    <path d="M-15 -85Q-21 -102 4 -109Q-2 -99 11 -92Q23 -79 0 -74Q8 -87 -4 -89Q-10 -87 -9 -80Z" fill={t} stroke-width="3"/>
  {:else if head==="bubble"}
    <circle cx="2" cy="-42" r="57" fill="none" stroke={night} stroke-width="16"/>
    <circle cx="2" cy="-42" r="57" fill="none" stroke={c} stroke-width="9"/>
    <path d="M-39 -58Q-30 -81 -3 -83" stroke="white" opacity=".8" stroke-width="6"/>
    <rect x="-64" y="-57" width="20" height="36" rx="8" fill={t}/>
  {:else if head==="fins"}
    <path d="M-26 -34Q-49 -38 -57 -52Q-56 -17 -28 -19Z" fill={c} stroke-width="3"/>
    <path d="M-36 -60Q-55 -76 -44 -90Q-26 -83 -28 -64Q-19 -85 -6 -79Q-9 -56 -36 -60Z" fill={t}/>
    <circle cx="-31" cy="-59" r="7" fill={light}/>
  {/if}
{:else if part==="back" && gear.back==="wings"}
  <g class:flap={animate} fill={t} stroke={light} stroke-width="3">
    <path d="M-10 -25Q-89 -2 -92 -80Q-29 -77 -10 -25ZM-18 -18Q-79 -39 -77 14Q-41 22 -18 -18Z"/>
    <path d="M-25 -30L-71 -63M-24 -15L-61 1" stroke={c}/>
  </g>
{:else if part==="body"}
  {#if body==="wisp"}
    <path d="M-31 -58Q-42 -45 -40 -11Q-41 29 -77 33Q-40 65 -9 36Q5 55 18 32Q39 49 48 24Q33 12 34 -43L25 -58Z" fill={c}/>
    <path d="M-53 34Q-23 27 -31 -24Q-20 1 -12 23Q-32 44 -53 34Z" fill={t} stroke="none" opacity=".65"/>
    <path d="M-17 -36L-1 -18L14 -36" stroke={t} stroke-width="7"/>
  {:else if body==="tail"}
    <path d="M-30 -50H27Q42 36 -29 35Q-38 61 -74 50L-56 34L-78 13Q-40 6 -29 21Q-9 10 -30 -50Z" fill={c}/>
    <path d="M-24 -19q9 15 18 0q9 15 18 0M-17 -3q9 15 18 0q9 15 18 0M-53 25l19 5 -20 11" stroke={t} stroke-width="5"/>
  {:else if body==="plates"}
    <path d="M-22 -48H23L32 -27L23 5H-21L-32 -27Z" fill="#353c53"/>
    <path d="M-30 -44L-15 -51L1 -40L18 -51L30 -42L24 -24L0 -17L-26 -26Z" fill="#a2afbf"/>
    <path d="M-26 -42L-16 -46L-2 -37L16 -46L24 -41" stroke="white" stroke-width="3"/>
    <path d="M-16 -14L0 -9L16 -14M-15 -4L0 0L15 -4" stroke="#8395aa"/>
    <path d="M-12 -34L0 -29L12 -34L0 -21Z" fill={t} stroke-width="2"/>
  {:else if body==="panel"}
    <rect x="-30" y="-50" width="60" height="58" rx="15" fill={c}/>
    <rect x="-19" y="-37" width="38" height="27" rx="6" fill={night}/>
    <path d="M-12 -22h6l4 -8 6 14 4 -8h5" stroke={t} stroke-width="3"/>
    <path d="M-12 -2h24" stroke={t}/>
  {:else}
    <path d="M-26 -48L26 -48Q12 -27 39 9L17 6L2 20L-12 5L-34 10Q-16 -23 -26 -48Z" fill={c}/>
    <path d="M-23 -37Q0 -12 22 -37M-21 -12H23" stroke={t} stroke-width="6"/>
  {/if}
{:else if part==="effect" && gear.effect}
  <g class:drift={animate} fill={t} stroke-width="2.5">
    {#each [0,1,2] as i}
      <g transform="translate({i===1?76+seed%8:-72-i*8} {[-83,-112,-27][i]}) scale({i===0?1:.72})">
        {#if gear.effect==="fire" || gear.effect==="wisps"}
          <path d="M-1 -17Q-1 -8 7 -2Q17 12 0 15Q-14 14 -11 1L-6 4Q-9 -8 -1 -17Z"/>
          <path d="M0 -2Q10 10 0 11Q-7 11 0 -2Z" fill={light} stroke="none"/>
        {:else if gear.effect==="signal"}
          <path d="M-7 5V-2M0 5V-12M7 5V-5" stroke={t} stroke-width="4"/>
        {:else if gear.effect==="bubbles"}
          <circle r="10" fill={c} stroke={t}/><circle cx="-3" cy="-4" r="3" fill="white" stroke="none"/>
        {:else if gear.effect==="leaves"}
          <path d="M-8 9Q-15 -7 10 -13Q13 10 -8 9Z"/>
        {:else}
          <path d="M0 -15L4 -4L13 0L4 4L0 15L-4 4L-13 0L-4 -4Z"/>
        {/if}
      </g>
    {/each}
  </g>
{/if}
<style>
  @media (prefers-reduced-motion:no-preference) {
    .scanner { animation: scan 2.8s ease-in-out infinite }
    @keyframes scan { 0%,100% { transform:translateX(-2px) } 45%,65% { transform:translateX(3px) } 55% { opacity:.72 } }
    .drift { animation: drift 2.4s ease-in-out infinite alternate }
    .flap { animation: flap .66s ease-in-out infinite alternate; transform-origin:-15px -24px }
    @keyframes drift { to { transform:translateY(-9px); opacity:.6 } }
    @keyframes flap { to { transform:scaleX(.65) rotate(-8deg) } }
  }
</style>
