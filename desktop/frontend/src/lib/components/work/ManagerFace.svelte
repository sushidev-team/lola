<script lang="ts">
  import { work } from "$lib/work.svelte";
  import type { WorkManager } from "$lib/work";
  import { activity, completion, outfit, outfits, poses } from "./lola";

  let { name, instructions = "", avatar = 0, size = 40, manager, preview = false }:
    {name:string; instructions?:string; avatar?:number; size?:number; manager?: WorkManager; preview?:boolean} = $props();
  const row = $derived(outfit(name,instructions,avatar));
  const currentPose = $derived(manager ? activity(manager,work.data) : "idle");
  const finished = $derived(manager && !manager.paused && !manager.busy ? completion(manager.id,work.data) : 0);
  let celebrating = $state(false);
  $effect(() => {
    const ms = finished + 2400 - Date.now();
    celebrating = ms > 0 && ms <= 2400;
    if (ms > 0 && ms <= 2400) {
      const timer = setTimeout(() => celebrating = false,ms);
      return () => clearTimeout(timer);
    }
  });
  const pose = $derived(celebrating ? "done" : currentPose);
</script>

<span class="lola" class:preview class:paused={manager?.paused} aria-hidden="true"
  data-outfit={outfits[row]} data-pose={pose}
  style:width={size+"px"} style:height={size+"px"}
  style:--row={row*20+"%"} style:--column={poses.indexOf(pose)*100/3+"%"}>
  <span class="sprite"></span>
</span>

<style>
  .lola { position:relative; flex:none; display:inline-block; vertical-align:middle; pointer-events:none; }
  .sprite {
    position:absolute; inset:0;
    background: url("./lola-sprites.webp") var(--column) var(--row) / 400% 600% no-repeat;
    transform-origin:50% 95%;
  }
  .paused { opacity:.65; filter:saturate(.6); }
  @media (prefers-reduced-motion:no-preference) {
    .preview .sprite, [data-pose="idle"]:not(.paused) .sprite { animation:breathe 4s ease-in-out infinite; }
    :global(button:is(:hover,:focus-visible)) .preview .sprite { animation:greet 2.8s steps(1) infinite; }
    [data-pose="working"] .sprite { animation:look 1.8s ease-in-out infinite; }
    [data-outfit="Delivery"][data-pose="working"] .sprite { animation:stride .48s ease-in-out infinite; }
    [data-pose="thinking"] .sprite { animation:ponder 2.6s ease-in-out infinite; }
    [data-pose="done"] .sprite { animation:cheer .82s ease-out; }
    [data-pose="done"]::before, [data-pose="done"]::after {
      content:""; position:absolute; top:15%; width:16%; height:18%; background:#ffc34e;
      clip-path:polygon(50% 0,63% 36%,100% 50%,63% 64%,50% 100%,37% 64%,0 50%,37% 36%);
      opacity:0; animation:twinkle .85s .1s ease-out 2;
    }
    [data-pose="done"]::after { right:0; top:35%; animation-delay:.28s; }
    @keyframes breathe { 0%,65%,100% {transform:none} 82% {transform:translateY(-2%)} }
    @keyframes look { 50% {transform:rotate(3deg) translateY(-2%)} }
    @keyframes stride { 50% {transform:translate(2%,-6%) rotate(-3deg)} }
    @keyframes ponder { 45%,60% {transform:rotate(-4deg)} }
    @keyframes greet {
      0%,90% {background-position-x:0%}
      12% {background-position-x:33.3333%}
      40% {background-position-x:66.6667%}
      65% {background-position-x:100%}
    }
    @keyframes cheer {
      0%,50%,80%,100% {transform:none}
      24% {transform:translateY(-13%) rotate(-6deg)}
      66% {transform:translateY(-5%) rotate(3deg)}
    }
    @keyframes twinkle { 0% {transform:scale(.3)} 35% {opacity:1} 100% {transform:translateY(-110%) scale(.6) rotate(60deg)} }
  }
</style>
