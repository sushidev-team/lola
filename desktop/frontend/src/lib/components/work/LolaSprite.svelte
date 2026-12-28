<script lang="ts">
  import { fade } from "svelte/transition";
  import { prefersReducedMotion } from "svelte/motion";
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
  let element = $state<HTMLSpanElement>();
  let frame = $state(0);
  const pose = $derived(preview ? poses[frame] : celebrating ? "done" : currentPose);
  // A single greeting on hover or keyboard focus. Stop and settle on exit.
  $effect(() => {
    const button = element?.closest("button");
    if (!button || !preview || prefersReducedMotion.current) return;
    let timers: ReturnType<typeof setTimeout>[] = [];
    function reset() {
      timers.forEach(clearTimeout);
      timers = [];
      frame = 0;
    }
    function greet() {
      reset();
      timers = [100, 1050, 2150, 3500].map((ms,i) => setTimeout(() => frame = (i+1)%4,ms));
    }
    button.addEventListener("pointerenter", greet);
    button.addEventListener("pointerleave", reset);
    button.addEventListener("focus", greet);
    button.addEventListener("blur", reset);
    return () => {
      reset();
      button.removeEventListener("pointerenter", greet);
      button.removeEventListener("pointerleave", reset);
      button.removeEventListener("focus", greet);
      button.removeEventListener("blur", reset);
    };
  });
</script>

<span bind:this={element} class="lola" class:paused={manager?.paused} aria-hidden="true"
  data-outfit={outfits[row]} data-pose={pose}
  style:width={size+"px"} style:height={size+"px"}>
  {#key row + pose}
    <span class="layer" transition:fade={{duration:prefersReducedMotion.current || typeof Element.prototype.animate !== "function" ? 0 : 175}}>
      <span class="sprite" data-action={pose}
        style:--row={row*20+"%"} style:--column={poses.indexOf(pose)*100/3+"%"}></span>
    </span>
  {/key}
</span>

<style>
  .lola { position:relative; flex:none; display:inline-block; vertical-align:middle; pointer-events:none; }
  .layer,.sprite { position:absolute; inset:0; }
  .sprite {
    background: url("./lola-sprites.webp") var(--column) var(--row) / 400% 600% no-repeat;
    transform-origin:50% 95%;
  }
  .paused { opacity:.65; filter:saturate(.6); }
  @media (prefers-reduced-motion:no-preference) {
    .lola:not(.paused) [data-action="idle"] { animation:breathe 3.2s ease-in-out infinite; }
    [data-action="working"] { animation:look 1.8s ease-in-out infinite; }
    [data-outfit="Delivery"] [data-action="working"] { animation:stride .56s ease-in-out infinite; }
    [data-outfit="Debugging"] [data-action="working"] { animation:search 2.4s ease-in-out infinite; }
    [data-action="thinking"] { animation:ponder 2.6s ease-in-out infinite; }
    [data-action="done"] { animation:cheer .96s ease-in-out; }
    [data-pose="done"]::before, [data-pose="done"]::after {
      content:""; position:absolute; top:15%; width:16%; height:18%; background:#ffc34e;
      clip-path:polygon(50% 0,63% 36%,100% 50%,63% 64%,50% 100%,37% 64%,0 50%,37% 36%);
      opacity:0; animation:twinkle .85s .1s ease-out 2;
    }
    [data-pose="done"]::after { right:0; top:35%; animation-delay:.28s; }
    @keyframes breathe {
      0%,100% {transform:none}
      46% {transform:translateY(-1%) scale(0.994,1.022) rotate(-1deg)}
    }
    @keyframes look {
      40% {transform:rotate(3deg) translateY(-2%)}
      75% {transform:rotate(-1.5deg)}
    }
    @keyframes search {
      35% {transform:translateX(4%) rotate(2deg)}
      75% {transform:translateX(-3%) rotate(-1deg)}
    }
    @keyframes stride {
      0%,100% {transform:scale(1.02,.97)}
      42% {transform:translate(2%,-7%) rotate(-3deg)}
      82% {transform:translate(-1%,0) rotate(1deg)}
    }
    @keyframes ponder {
      42%,55% {transform:rotate(-4deg) translateY(-2%)}
      84% {transform:rotate(1deg)}
    }
    @keyframes cheer {
      0%,100% {transform:none}
      12% {transform:scale(1.04,.93)}
      37% {transform:translateY(-13%) rotate(-5deg)}
      61% {transform:scale(1.04,.94)}
      78% {transform:translateY(-4%) rotate(2deg)}
    }
    @keyframes twinkle { 0% {transform:scale(.3)} 35% {opacity:1} 100% {transform:translateY(-110%) scale(.6) rotate(60deg)} }
  }
</style>
