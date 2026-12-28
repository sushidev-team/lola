<script lang="ts">
  import { customKey, type Character } from "./character";
  import { cachedCharacter, createCharacter } from "./characterCache";
  import LolaRig from "./LolaRig.svelte";
  import { prefersReducedMotion } from "svelte/motion";
  import { work } from "$lib/work.svelte";
  import type { AvatarScene, WorkManager } from "$lib/work";
  import { activity, completion, outfit, outfits, poses } from "./lola";

  let { name, instructions = "", avatar = 0, size = 40, manager, source, variant, draftScene, pending=false, preview = false, loading = $bindable(false) }:
    {name:string; instructions?:string; avatar?:number; size?:number; manager?: WorkManager; source?: WorkManager; variant?:string; draftScene?:AvatarScene; pending?:boolean; preview?:boolean; loading?:boolean} = $props();
  const origin = $derived(source ?? manager);
  const recipe = $derived(variant ?? origin?.avatarVariant ?? "");
  const key = $derived(customKey(name,instructions,avatar,recipe));
  let ready = $state.raw<{key:string; design:Character}>();
  const design = $derived(key ? ready?.key===key ? ready.design : cachedCharacter(key) : undefined);
  const saved = $derived(key && recipe===(origin?.avatarVariant ?? "") && origin?.name===name.trim() && (origin.instructions || "")===instructions ? origin : undefined);
  const scene = $derived(design && (draftScene ?? saved?.scene));
  const generating = $derived(!!key && (pending || !design || saved?.avatarStatus==="running" || (saved?.avatarStatus==="queued" && !saved.paused)));
  $effect(()=>{ loading=generating; });
  const row = $derived(scene ? 6 : design?.row ?? (key ? 0 : outfit(name,instructions,avatar)));
  $effect(()=>{
    const request=key;
    if (!request || cachedCharacter(request)) return;
    let cancelled=false;
    const timer=setTimeout(async()=>{
      const result=await createCharacter(request);
      if (!cancelled) ready={key:request,design:result};
    },preview ? 450 : 0);
    return ()=>{cancelled=true; clearTimeout(timer);};
  });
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
      const end = row === 1 || row === 5 || scene ? 3250 : 1050;
      timers = [100, end, end+1100, end+2450].map((ms,i) => setTimeout(() => frame = (i+1)%4,ms));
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
  data-outfit={row===6 ? "Custom" : design?.mechanic ? "Mechanic" : outfits[row]} data-generated={!!design} data-pose={pose}
  style:width={size+"px"} style:height={size+"px"}>
  <LolaRig {scene} {row} {pose} {design} paused={manager?.paused}/>
  {#if generating}<span class="loading"></span>{/if}
</span>


<style>
  .loading { position:absolute; right:0; bottom:0; width:32%; aspect-ratio:1; border-radius:50%; background:var(--color-panel,#222334); border:2px solid #78cdda; border-top-color:#fff; box-shadow:0 0 0 2px #191925; }
  @media (prefers-reduced-motion:no-preference) {
    .loading { animation:spin .72s linear infinite; }
    @keyframes spin { to {transform:rotate(360deg)} }
  }
  .lola { position:relative; flex:none; display:inline-block; vertical-align:middle; pointer-events:none; }
  .paused { opacity:.65; filter:saturate(.6); }
  @media (prefers-reduced-motion:no-preference) {
    [data-pose="done"]::before, [data-pose="done"]::after {
      content:""; position:absolute; left:0; top:15%; width:16%; height:18%; background:#ffc34e;
      clip-path:polygon(50% 0,63% 36%,100% 50%,63% 64%,50% 100%,37% 64%,0 50%,37% 36%);
      opacity:0; animation:twinkle .85s .1s ease-out 2;
    }
    [data-pose="done"]::after { left:auto; right:0; top:35%; animation-delay:.28s; }
    @keyframes twinkle { 0% {transform:scale(.3)} 35% {opacity:1} 100% {transform:translateY(-110%) scale(.6) rotate(60deg)} }
  }
</style>
