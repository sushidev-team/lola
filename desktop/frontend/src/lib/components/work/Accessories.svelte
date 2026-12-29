<script lang="ts">
  import type { AvatarGear } from "$lib/work";
  let {gear, piece, tilt=0}: {gear:AvatarGear; piece:"hat"|"eyes"|"beard"|"outfit"|"prop"; tilt?:number} = $props();
  const c=$derived(gear.cloth), t=$derived(gear.trim);
  const gold="#ffca55", paper="#fff3d9", dark="#271a32";
</script>

<!-- Local coordinates follow the neck, spine and counter-rotated palm. -->
{#if piece==="hat" && gear.hat}
  <g data-costume={piece} fill={gear.hatColor ?? c} stroke-width="3.6">
    {#if gear.hat==="pointed"}
      <!-- Folded crown, band and a swept brim clear of the eyebrows. -->
      <path d="M-46 -61Q-39 -84 -29 -94L-33 -95Q-22 -107 -22 -113L-42 -113Q-49 -114 -43 -118Q-30 -128 -14 -128Q-4 -128 4 -119L27 -94L22 -93Q39 -80 45 -61Z"/>
      <path d="M-43 -115L-22 -113L-13 -121L-18 -109Z M3 -119L27 -94L22 -93L10 -91Q36 -85 43 -63L12 -66Q18 -76 2 -88L-11 -92L10 -97Z" stroke="none" fill="#231931" opacity=".3"/>
      <path d="M-28 -84L-15 -101M-17 -105L-14 -110" fill="none" stroke="#fff" opacity=".48" stroke-width="5"/>
      <path d="M-42 -74Q-5 -81 39 -75L45 -61L-46 -59Z" fill={t} stroke-width="3"/>
      <path d="M-70 -55Q-53 -70 4 -69Q46 -69 69 -57Q78 -49 63 -48Q8 -57 -52 -45Q-80 -43 -70 -55Z"/>
      <path d="M-58 -54Q-19 -69 49 -59" stroke="#fff" stroke-width="4" fill="none" opacity=".42"/>
      <path d="M23 -71L31 -80L39 -71L31 -63Z" fill={t} stroke-width="3"/>
      <path d="M30 -74L33 -71" stroke="white" stroke-width="3"/>
    {:else if gear.hat==="mitre"}
      <path d="M-36 -60L-30 -94Q-17 -109 0 -115Q20 -109 33 -94L40 -61Q7 -70 -36 -60Z"/>
      <path d="M0 -111L4 -67M-32 -69Q1 -78 37 -69" stroke={t} stroke-width="7" fill="none"/>
      <path d="M-10 -92H14M2 -103V-82" stroke={t} stroke-width="6"/>
    {:else if gear.hat==="tricorn"}
      <path d="M-48 -60Q-35 -102 -3 -101Q38 -105 48 -64Z"/>
      <path d="M-56 -89Q-22 -63 1 -89Q21 -65 56 -89L44 -55Q0 -66 -44 -54Z"/>
      <path d="M-47 -78Q-20 -60 1 -81Q22 -61 48 -78" fill="none" stroke={t} stroke-width="5"/>
      <path d="M-5 -70L1 -76L8 -70L2 -64Z" fill={paper} stroke="none"/>
    {:else if gear.hat==="wig"}
      <path d="M-44 -52Q-58 -97 -14 -97Q2 -106 13 -97Q54 -98 47 -52Q19 -51 3 -65Q-7 -50 -44 -52Z" fill={paper}/>
      {#each [-1,1] as side}
        {#each [0,1,2] as i}
          <ellipse cx={side*47} cy={-55+i*13} rx="10" ry="9" fill={paper} stroke-width="3"/>
        {/each}
      {/each}
      <path d="M2 -92V-68M-21 -87L-24 -66M24 -87L27 -66" stroke="#cfb996" fill="none"/>
    {:else if gear.hat==="toque"}
      <path d="M-34 -58L-37 -77C-62 -85 -41 -114 -21 -101Q0 -125 22 -102C52 -111 57 -81 38 -76L36 -59Z" fill={paper}/>
      <path d="M-35 -70Q0 -78 36 -70V-55Q0 -62 -35 -55Z"/>
      <path d="M-19 -89L-16 -75M18 -89L16 -75" stroke="#cdbdac"/>
    {:else if gear.hat==="crown"}
      <path d="M-36 -58L-47 -96L-19 -77L0 -107L21 -78L47 -96L38 -58Z" fill={gold}/>
      <path d="M-32 -65H34" stroke={t} stroke-width="6"/>
      <path d="M-8 -78L0 -88L8 -78L0 -68Z"/>
    {:else if gear.hat==="brim"}
      <path d="M-38 -65L-28 -99Q-22 -105 1 -98Q27 -107 30 -96L38 -64Z"/>
      <path d="M-33 -75H35" stroke={t} stroke-width="9"/>
      <ellipse cx="0" cy="-64" rx="57" ry="8"/>
    {:else if gear.hat==="beret"}
      <path d="M-41 -61Q-67 -90 -3 -95Q56 -99 38 -65Z"/>
      <path d="M-37 -62L37 -68M-12 -95L-15 -101" stroke={t} stroke-width="7"/>
    {:else}
      <path d="M-44 -59Q-41 -99 0 -99Q42 -99 45 -59Z"/>
      <path d="M-28 -75Q-22 -88 -8 -89" stroke="#fff" opacity=".48" fill="none" stroke-width="5"/>
      {#if gear.hat==="beanie"}
        <circle cy="-102" r="11" fill={t}/>
        <rect x="-45" y="-69" width="92" height="16" rx="7" fill={t}/>
      {:else if gear.hat==="helmet"}
        <path d="M-6 -98H6V-65H-6Z" fill={t}/>
        <rect x="-48" y="-67" width="100" height="11" rx="5"/>
      {:else}
        <path d="M-6 -65Q27 -72 58 -62Q52 -48 4 -57Z" fill={t}/>
      {/if}
    {/if}
  </g>
{:else if piece==="beard" && gear.beard}
  <!-- The face looks right. Its smile is centered at x=16, not the neck origin. -->
  <g data-costume="beard" fill={gear.beardColor ?? "#f5f3ed"} stroke-width="3.3">
    {#if gear.beard==="long"}
      <g transform="rotate({-tilt*.18} 13 -9)">
        <path d="M-24 -23Q-14 -15 -3 -12Q6 -4 17 -5Q32 -6 40 -21Q45 -10 39 1L44 -2Q43 10 34 15L37 18Q27 33 12 38L14 31Q-3 28 -12 12L-17 15Q-23 5 -22 -4L-27 -1Q-30 -12 -24 -23Z"/>
        <path d="M-23 -17Q-18 -5 -12 -4Q-15 11 4 22L2 12Q8 25 19 27L16 32L17 26Q-1 24 -12 8L-16 11Q-21 2 -20 -10L-24 -6Z M39 -7Q39 8 24 16L26 10L18 17Q18 7 28 1Z" stroke="none" fill="#524563" opacity=".25"/>
        <path d="M-5 0Q-1 8 7 9M12 14L17 21" fill="none" stroke="#fff" stroke-width="4" opacity=".75"/>
      </g>
    {:else if gear.beard==="short"}
      <path d="M-23 -23Q-10 -15 1 -12Q17 5 40 -20Q43 -6 36 2L38 4Q29 14 12 15L14 11Q-1 13 -12 1L-14 4Q-24 -5 -23 -23Z"/>
      <path d="M-19 -14Q-14 -1 3 6L1 1L17 9Q-7 11 -19 -14Z" fill={dark} opacity=".27" stroke="none"/>
    {:else}
      <path d="M16 -18Q8 -24 0 -18Q-9 -10 -15 -18Q-16 -2 1 -6L16 -14Q31 -3 39 -8Q44 -11 42 -18Q37 -12 30 -18Q23 -23 16 -18Z" stroke-width="3"/>
    {/if}
  </g>
{:else if piece==="eyes" && gear.eyes}
  <g data-costume="eyes" stroke={dark} stroke-width="3" fill="none">
    {#if gear.eyes==="patch"}
      <path d="M-23 -43L1 -31L37 -52"/>
      <path d="M-11 -39Q0 -44 12 -38Q14 -19 2 -19Q-11 -18 -11 -39Z" fill={dark}/>
      <path d="M-6 -35L2 -37" stroke="#75627e"/>
    {:else if gear.eyes==="glasses"}
      <circle cx="1" cy="-30" r="11"/><circle cx="27" cy="-30" r="11"/>
      <path d="M-22 -34L-10 -31M12 -31Q14 -34 16 -31"/>
    {/if}
  </g>
{:else if piece==="outfit"}
  <g data-costume="outfit" stroke-width="3" fill={c}>
    {#if gear.outfit==="coat"}
      <path d="M-25 -45Q0 -56 25 -45L33 18H6L1 7L-4 18H-33Z" fill="#faf8ef"/>
      <path d="M-15 -46H17L2 -12Z" fill={t}/>
      <path d="M-19 -46L1 -12L21 -46L26 -34L17 -29L21 -23L1 -9L-17 -23L-13 -30L-25 -35Z" fill="#dae5f2" stroke-width="2"/>
      <path d="M1 -10V10M10 -4H25V8H10Z" fill="#edf3fb" stroke-width="2"/>
    {:else if gear.outfit==="cloak"}
      <path d="M-29 -40Q-11 -58 25 -45Q32 4 44 43Q16 54 -44 45Q-32 19 -29 -40Z"/>
      <path d="M-27 -32Q-16 -9 -27 45L-41 44Q-32 19 -27 -32ZM-9 47Q0 21 3 -8L10 48ZM25 -31L41 42L30 45Z" fill={dark} opacity=".24" stroke="none"/>
      <path d="M-37 39Q-8 45 38 38M17 -26L22 40" fill="none" stroke={t} stroke-width="5"/>
      <path d="M-27 -48L-10 -50Q9 -37 25 -48L34 -24Q22 -11 4 -16Q-15 -8 -34 -19Z"/>
      <path d="M-29 -26Q-20 -17 -5 -22M16 -24L27 -29" stroke={t} stroke-width="5" fill="none"/>
      <circle cx="-11" cy="-24" r="6" fill={t}/>
    {:else if gear.outfit==="robe"}
      <path d="M-26 -45Q0 -56 26 -45L36 33Q1 40 -35 33Z"/>
      <path d="M-16 -44L-18 25M17 -44L20 25M-30 27Q0 33 32 27" stroke={t} stroke-width="6" fill="none"/>
      <path d="M-25 -45Q0 -24 25 -45" stroke={t} stroke-width="8" fill="none"/>
    {:else if gear.outfit==="suit" || gear.outfit==="vest"}
      <path d="M-21 -47H21L3 -4Z" fill={paper}/>
      <path d="M-4 -41H9L6 -34L11 -19L3 -9L-4 -20L0 -34Z" fill={t} stroke-width="2"/>
      <path d="M-19 -47L3 -6L21 -47L29 -34L18 -29L24 -24L3 -3L-23 -25L-15 -31L-26 -35Z" fill={gear.outfit==="vest"?t:c}/>
    {:else if gear.outfit==="apron"}
      <path d="M-20 -48L-13 -32H13L19 -48L25 -45L21 -27L30 15H-30L-21 -27L-26 -44Z" fill={t}/>
      <path d="M-13 -9H14Q17 10 0 8Q-15 9 -13 -9Z"/>
    {:else if gear.outfit==="scarf"}
      <path d="M-12 -37L-21 6L-7 11L4 -33Z" fill={t}/>
      <path d="M-26 -47Q0 -37 27 -47L23 -34Q0 -20 -26 -35Z" fill={t}/>
    {:else if gear.outfit==="uniform"}
      <path d="M-26 -45L0 -32L26 -45M0 -32V2M-25 -6H26" fill="none" stroke={t} stroke-width="5"/>
      {#each [-21,-11] as y}<circle cx="-8" cy={y} r="3" fill={gold} stroke="none"/>{/each}
    {/if}
    {#if gear.neck==="stethoscope"}
      <path d="M-26 -34Q-29 -51 0 -49Q23 -50 21 -34L23 -16M-26 -35Q-28 -11 -17 -11Q-6 -11 -8 -33" fill="none" stroke="#20324a" stroke-width="5"/>
      <path d="M-26 -32L-25 -24M-8 -32L-9 -24" stroke="#7ab8ce" stroke-width="3"/>
      <circle cx="23" cy="-14" r="8" fill="#98d4e4" stroke="#20324a" stroke-width="4"/>
      <circle cx="21" cy="-16" r="2" fill="white" stroke="none"/>
    {/if}
  </g>
{:else if piece==="prop" && gear.prop}
  <g data-costume="prop" stroke-width="3.5" fill={t}>
    {#if gear.prop==="walkingStaff"}
      <!-- Unlike the small props, the shaft turns about the actual grip. -->
      <path d="M0 81V-6Q0 -24 11 -42" fill="none" stroke-width="12"/>
      <path d="M0 81V-6Q0 -24 11 -42" fill="none" stroke="#99603d" stroke-width="6"/>
      <g transform="translate(11 0)">
        <path d="M-5 -39Q-1 -49 -12 -56Q-20 -64 -10 -75Q-11 -62 1 -61Q12 -63 13 -75Q21 -61 11 -54L5 -39Z" fill="#b27747"/>
        <path d="M-9 -66L1 -82L11 -66L1 -55Z" fill={t}/>
        <path d="M-3 -67L1 -74" stroke="#fff" stroke-width="3.5"/>
      </g>
      <path d="M5 -42L16 -40M2 -35L11 -33M-4 74H4" stroke={t} stroke-width="5"/>
    {:else if gear.prop==="clipboard"}
      <rect x="-22" y="-28" width="44" height="57" rx="5" fill="#49728b"/>
      <path d="M-16 -21H16V23H-16Z" fill="#fffdf3" stroke="none"/>
      <rect x="-10" y="-31" width="20" height="13" rx="3" fill="#b9d1da" stroke-width="3"/>
      <path d="M-10 -8H9M-10 1H5M-10 10H11" stroke="#49728b" stroke-width="3"/>
    {:else if gear.prop==="book"}
      <path d="M-23 -24L16 -30L25 -22V24L-16 30L-23 23Z" fill={paper}/>
      <path d="M-17 -17L25 -23V24L-17 30Z" fill={c}/>
      <path d="M-10 -16V26M-3 -5L16 -8M-3 3L12 1" stroke={t}/>
    {:else if gear.prop==="scales"}
      <path d="M0 30V-27M-26 -18H26" stroke={dark} stroke-width="8"/>
      <path d="M0 30V-27M-26 -18H26" stroke={gold} stroke-width="4"/>
      {#each [-20,20] as x}
        <path d={`M${x-10} 5l10 -22 10 22`} fill="none" stroke-width="2.5"/>
        <path d={`M${x-12} 5h24q-12 21 -24 0Z`} fill={gold}/>
      {/each}
    {:else if gear.prop==="lens"}
      <path d="M-8 3L1 34" stroke={dark} stroke-width="11"/>
      <path d="M-8 3L1 34" stroke={t} stroke-width="5"/>
      <circle cx="-10" cy="-11" r="18" fill="#abe3f4" stroke-width="6"/>
      <path d="M-21 -13L-14 -21" stroke="white"/>
    {:else if gear.prop==="scroll"}
      <path d="M-19 -25H19V27H-19Z" fill={paper}/>
      <path d="M-20 -25H21M-20 27H21" stroke="#b87749" stroke-width="7"/>
      <path d="M-11 -12H10M-11 -3H6M-11 6H12"/>
      <circle cx="11" cy="16" r="7" fill="#dc5151"/>
    {:else if gear.prop==="sword"}
      <path d="M-6 15V-24L0 -34L7 -24V15Z" fill="#d2e7fa"/>
      <path d="M0 15V32M-14 15H14" stroke={gold} stroke-width="7"/>
    {:else}
      <path d="M0 43V-27" stroke={dark} stroke-width="10"/>
      <path d="M0 43V-27" stroke={gold} stroke-width="5"/>
      {#if gear.prop==="wand"}
        <path d="M0 -38L6 -26L20 -24L10 -14L13 0L0 -7L-13 0L-10 -14L-20 -24L-6 -26Z"/>
      {:else}
        <path d="M-10 -14Q-23 -36 2 -38Q24 -35 9 -16Q-2 -10 -3 -23" stroke={gold} stroke-width="7" fill="none"/>
      {/if}
    {/if}
  </g>
{/if}
