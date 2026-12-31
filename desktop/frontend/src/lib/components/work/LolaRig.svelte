<script lang="ts">
  import { untrack } from "svelte";
  import { prefersReducedMotion } from "svelte/motion";
  import atlas from "./lola-sprites.webp";
  import type { Pose } from "./lola";
  import Form from "./Form.svelte";
  import Accessories from "./Accessories.svelte";
  import { figure, type Stroke } from "./figure";
  import type { Character } from "./character";
  import { grip, ratchet, sketch, sortTicket, trays } from "./desk";
  import { skeleton, reach, stance, step } from "./rig";

  import type { AvatarScene } from "$lib/work";
  import { propTransform, resolveGear, sceneFrame } from "./scene";
  let { scene, row, pose, paused = false, sample, design, stillId }: { scene?:AvatarScene; design?:Character; row:number; pose:Pose; paused?:boolean; sample?:number; stillId?:string } = $props();
  // Neck anchors in the original atlas. Preserve the hair, hats and faces.
  const heads = [[159,120],[145,371],[148,618],[149,866],[144,1132],[141,1380]];
  // Extend the long hairstyles below the neckline, keeping the original
  // torso and shoulders outside the visible silhouette.
  const clip = $props.id();
  const hair = [
    "0,0 256,0 256,122 124,122 96,148 0,148",
    "0,0 256,0 256,117 0,117",
    "0,0 256,0 256,107 203,107 197,126 182,122 176,107 117,107 106,125 0,125",
    "0,0 256,0 256,101 0,101",
    "0,0 256,0 256,110 110,110 87,154 0,154",
    "0,0 256,0 256,103 117,103 93,115 82,151 92,176 79,187 79,205 0,205",
  ];
  const palette = [
    ["#48c3df","#257292","#303c6a","#fffaff"],
    ["#ed8aa9","#b14a75","#823656","#fffaff"],
    ["#85b679","#467553","#39354b","#ac6934"],
    ["#fff7e2","#c9b797","#b38aca","#fff7e2"],
    ["#565064","#302a42","#383446","#755346"],
    ["#fff9e9","#c2b9ad","#497fb6","#a66838"],
  ];
  const colors = $derived(design?.colors ?? palette[row]);
  const face = $derived(row);
  const gear = $derived(resolveGear(scene));
  // Keep the tip inside the cell through the full jump and breathing cycle.
  const viewBox = $derived(gear?.hat==="pointed" && !gear.head ? "-10 -30 282 282" : "0 0 256 256");
  const legless = $derived(gear?.body==="wisp" || gear?.body==="tail");
  const floating = $derived(legless || gear?.back==="wings");
  let visible = $state(true);
  const animate = $derived(visible && !paused && sample===undefined);
  const seed = $derived(design?.seed ?? 0);
  const art = $derived(gear && design
    ? figure(design.seed,6,[gear.outfit==="coat" ? "#faf8ef" : gear.cloth,"#20132440","#646180",gear.outfit==="robe" || gear.outfit==="cloak" ? "#b28a62" : "#f4dfc5"],gear.trim)
    : design?.body);
  const head = $derived(heads[face]);
  const mechanic = $derived(!scene && !!design?.mechanic);
  const skin = "#ffceb0";
  const ink = "#180f1e";
  function posture(role:number, action:Pose, seconds:number, animation?:AvatarScene) {
    const base=stance(role,action,seconds);
    if (!animation || action==="thinking" || action==="done") return base;
    const [x,y,,,spine,neck]=sceneFrame(animation,action==="working" ? seconds : 0);
    const arm=grip({x,y},spine);
    return {...base, spine, neck, farShoulder:arm.angle, farElbow:arm.bend};
  }
  let joints = $state.raw(untrack(() => posture(row,pose,0,scene)));
  const velocity = stance(0,"idle",0);
  for (const key of Object.keys(velocity) as (keyof typeof velocity)[]) velocity[key] = 0;
  let elapsed = $state(0);
  const parts = $derived(Object.groupBy(scene?.layers ?? [], layer => layer.part || "prop"));
  const frame = $derived(scene && sceneFrame(scene,elapsed));
  const wrench = $derived(ratchet(elapsed));
  const drafting = $derived(row === 5 && !mechanic);
  const atDesk = $derived((drafting || mechanic || row === 1) && joints.desk > .001);
  const drawing = $derived(sketch(elapsed));
  const card = $derived(sortTicket(elapsed));
  const target = $derived(grip(mechanic ? wrench.hand : drafting ? drawing.hand : card.hand,joints.spine));
  let svg = $state<SVGSVGElement>();
  $effect(() => {
    if (!svg || sample !== undefined || typeof IntersectionObserver === "undefined") return;
    const observer = new IntersectionObserver(([entry]) => visible = entry.isIntersecting);
    observer.observe(svg);
    return () => observer.disconnect();
  });
  $effect(() => {
    const role = row, action = pose, animation = scene;
    if (animation) elapsed=0;
    const body = {...untrack(() => joints)};
    if (sample !== undefined) {
      // Fixed seconds for shared list portraits and the baseline gallery.
      elapsed = sample;
      joints = posture(role,action,sample,animation);
      return;
    }
    if (!visible || paused || prefersReducedMotion.current || typeof requestAnimationFrame === "undefined") {
      elapsed = animation ? 0 : role === 5 ? 2.5 : .48;
      joints = posture(role,action,0,animation);
      for (const k of Object.keys(velocity) as (keyof typeof velocity)[]) velocity[k] = 0;
      return;
    }
    let id:number;
    const start = performance.now();
    let last = start;
    function tick(now:number) {
      const dt = Math.max(0,Math.min(.06,(now-last)/1000));
      last = now;
      if (action === "working" && (role === 1 || role === 5)) elapsed = Math.max(0,(now-start)/1000-.18);
      const seconds=(now-start)/1000;
      if (animation && action==="working") elapsed=seconds;
      const moving = step(body,velocity,posture(role,action,seconds,animation),dt);
      joints = {...body};
      if (moving || action !== "idle") id = requestAnimationFrame(tick);
    }
    id = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(id);
  });
  const floor = $derived(skeleton.ankleY-Math.max(reach(joints.hip,joints.knee),reach(joints.farHip,joints.farKnee))-joints.lift);
</script>

{#snippet costume(part:keyof typeof parts, transform:string)}
  {#if parts[part]}
    <g data-costume={part} {transform}>
      {#each parts[part] ?? [] as layer,i}
        {@const p=layer.points}
        {@const outline=i===0 ? ink : "none"}
        {#if layer.shape==="oval"}
          <ellipse cx={p[0]} cy={p[1]} rx={p[2]} ry={p[3]} fill={layer.fill} stroke={outline}/>
        {:else if layer.shape==="box"}
          <rect x={p[0]-p[2]} y={p[1]-p[3]} width={2*p[2]} height={2*p[3]} rx="4" fill={layer.fill} stroke={outline}/>
        {:else if layer.shape==="stroke"}
          <polyline points={p.slice(1).join(" ")} stroke={layer.fill} stroke-width={p[0]}/>
        {:else if layer.shape==="curve"}
          <path d={`M${p[1]} ${p[2]}Q${p[3]} ${p[4]} ${p[5]} ${p[6]}`} stroke={layer.fill} stroke-width={p[0]}/>
        {:else}
          <polygon points={p.join(" ")} fill={layer.fill} stroke={outline}/>
        {/if}
      {/each}
    </g>
  {/if}
{/snippet}

{#snippet paint(paths:Stroke[])}
  {#each paths as path}
    <path d={path.d} fill={path.fill} stroke={path.stroke} stroke-width={path.width}/>
  {/each}
{/snippet}

{#snippet tool()}
  {#if row === 2}
    <path d="M0 10V-60" stroke-width="8"/>
    <path d="M0 10V-60" stroke="#f8d689" stroke-width="3"/>
    <path d="M2 -58Q12 -64 23 -57T45 -55L39 -28Q27 -25 19 -31T2 -30Z" fill="#50dc9a"/>
    <path d="M10 -47L16 -40L26 -50" stroke="white" stroke-width="5"/>
  {:else if row === 3}
    <rect x="-12" y="-40" width="40" height="52" rx="5" fill="#fff9dc"/>
    <rect x="0" y="-44" width="16" height="9" rx="2" fill="#8bbaf0"/>
    <path d="M1 0H19" stroke="#a29caa" stroke-width="3"/>
    <path class="check" d="M-3 -17L5 -9L19 -26" stroke="#208058" stroke-width="6" pathLength="1"/>
  {:else if row === 4}
    <path d="M0 0L17 -19" stroke-width="11"/>
    <path d="M0 0L17 -19" stroke="#f8c575" stroke-width="5"/>
    <circle cx="27" cy="-29" r="20" fill="#94e0f6" fill-opacity=".85" stroke-width="6"/>
    <path d="M15 -29Q16 -39 26 -41" stroke="white"/>
  {/if}
{/snippet}

{#snippet ticket(x:number,y:number,index:number)}
  <g transform="translate({x} {y})">
    <rect x="-4" y="-13" width="38" height="25" rx="4" fill="#fff8e6"/>
    <path d="M3 -6H26" stroke={index ? "#2685bd" : "#dc534b"} stroke-width="6"/>
    <path d="M9 4H23" stroke="#675f77" stroke-width="3"/>
  </g>
{/snippet}

{#snippet desk()}
  <g opacity={Math.min(1,joints.desk*1.25)}>
    {#if drafting}
      <path d="M63 63L76 -68L106 63" stroke-width="10"/>
      <path d="M63 63L76 -68L106 63" stroke="#d99045" stroke-width="5"/>
      <rect x="36" y="-64" width="84" height="72" rx="4" fill="#d9934b"/>
      <rect x="42" y="-58" width="72" height="60" rx="2" fill="#265b95" stroke-width="2"/>
      <path d="M46 -28H110M76 -55V-1M46 -14H110M46 -42H110M59 -55V-1M93 -55V-1" stroke="#5487bc" stroke-width="1.5"/>
      <path d={drawing.d} stroke="#fffde3" stroke-width="4" opacity={drawing.opacity}/>
      <rect x="65" y="-66" width="23" height="10" rx="3" fill="#eee7da"/>
    {:else}
      <path d="M66 -32V9M109 -32V9" stroke="#8c93af" stroke-width="5"/>
      <rect x="27" y="5" width="90" height="9" rx="3" fill="#bb8156"/>
      <path d="M65 14V63M108 14V63" stroke-width="9"/>
      <path d="M65 14V63M108 14V63" stroke="#bb8156" stroke-width="5"/>
      {@render ticket(33,-5,1-card.tray)}
      {@render ticket(card.x,card.y,card.tray)}
      {#each trays as y,i}
        {#if i !== card.tray}
          <g opacity={card.previousOpacity}>{@render ticket(70,y,i)}</g>
        {/if}
        <path d="M64 {y+3}v12h47v-12Z" fill={i ? "#67bfe7" : "#fc8876"}/>
      {/each}
    {/if}
  </g>
{/snippet}

{#snippet arm(angle:number, bend:number, side:number)}
  <g data-joint={side===1 ? "farShoulder" : "shoulder"} transform="translate({side*skeleton.shoulderX} {skeleton.shoulderY}) rotate({angle})">
    {#if gear?.arms==="plated"}
      <path d="M-6 0V28M6 0V28" stroke="#aabbcb" stroke-width="6"/>
      <path d="M-17 8Q-15 -17 0 -16Q17 -17 18 9L0 15Z" fill="#687689"/>
      <path d="M-9 -6L1 -10L12 -4" stroke="#e1edfa" stroke-width="3"/>
    {:else if gear?.arms==="jointed"}
      <rect x="-12" y="-10" width="24" height="42" rx="10" fill={gear.cloth}/>
      <circle r="8" fill={gear.trim}/>
    {:else if art}{@render paint(art.upper)}{:else}
      <path d="M0 0V28" stroke={ink} stroke-width="29"/>
      <path d="M0 0V28" stroke={colors[0]} stroke-width="21"/>
      <path d="M-5 0V22" stroke={row===0 ? "white" : colors[1]} stroke-width="4"/>
    {/if}
    {@render costume("shoulder","scale(.5)")}
    <g transform="translate(0 {skeleton.upperArm}) rotate({bend})">
      {#if gear?.arms==="plated"}
        <path d="M-13 0L-8 26H9L14 0Z" fill="#94a7ba"/>
        <path d="M-4 4L-2 17" stroke="#f6fbff"/>
        <circle r="8" fill="#424e64"/>
      {:else if art}{@render paint(art.lower)}{:else}
        <path d="M0 0V23" stroke={ink} stroke-width="26"/>
        <path d="M0 0V23" stroke={row===5 ? skin : colors[0]} stroke-width="18"/>
        <path d="M-5 0V17" stroke={row===0 ? "white" : colors[1]} stroke-width="3"/>
        <path d="M-8 20H8" stroke={colors[1]} stroke-width="5"/>
      {/if}
      {@render costume("cuff","translate(0 16) scale(.4 .25)")}
      {#if side === 1 && row !== 0 && row !== 1 && row !== 5}
        <g transform="translate(0 {skeleton.forearm}) rotate({-angle-bend-joints.spine})">
          {#if scene && frame}
            <g transform={propTransform(gear?.prop,frame)} opacity={pose==="idle" || pose==="working" ? 1 : 0}>
              {#if gear?.prop}
                <Accessories {gear} piece="prop"/>
              {:else}
                {@render costume("prop","translate(0 0)")}
              {/if}
            </g>
          {:else}
            <g class="prop" class:working={pose === "working"}>{@render tool()}</g>
          {/if}
        </g>
      {/if}
      {#if side === 1 && drafting && atDesk}
        <g transform="translate(0 {skeleton.forearm}) rotate({-angle-bend-joints.spine})" opacity={joints.desk}>
          <path d="M-14 -10L12 -1L21 7L9 8L-18 0Z" fill="#ffce55" stroke-width="3"/>
          <path d="M11 0L21 7L9 7Z" fill="#fff4dd" stroke-width="2"/>
          <path d="M-13 -8L-16 -2" stroke="#ff8988" stroke-width="6"/>
        </g>
      {/if}
      {#if gear?.arms==="plated"}
        <rect x="-10" y="23" width="21" height="18" rx="6" fill="#485166"/>
        <path d="M-3 27V33M4 27V33" stroke="#c1ccdc" stroke-width="3"/>
      {:else if gear?.arms==="jointed" || gear?.arms==="mittens"}
        <circle cy="31" r="11" fill={gear.cloth}/>
        {#if gear.arms==="jointed"}<path d="M-1 35L7 39" stroke-width="4"/>{/if}
      {:else if art}{@render paint(art.hand)}{:else}
        <path d="M-8 24Q-12 33 -5 38Q5 43 10 34L10 28L6 24Z" fill={skin}/>
        <path d="M-6 28L-1 29" stroke="#dc906f" stroke-width="3"/>
      {/if}
    </g>
  </g>
{/snippet}

{#snippet leg(angle:number,bend:number,side:number)}
  {@const shin = side===1 ? "rightShin" : "leftShin"}
  <g data-joint={side===1 ? "farHip" : "hip"} transform="translate({side*skeleton.hipX} 0) rotate({angle})">
    {#if art}{@render paint([art.upperLeg])}{:else}
      <path d="M0 0V26" stroke-width="31"/>
      <path d="M0 0V26" stroke={row===0 ? skin : colors[2]} stroke-width="23"/>
    {/if}
    <g transform="translate(0 {skeleton.thigh}) rotate({bend})">
      {#if parts[shin]}
        {@render costume(shin,"translate(0 21) scale(.8 .65625)")}
      {:else if gear?.legs==="plated"}
        <path d="M-12 0H12L9 25H-9Z" fill="#8694a7"/>
        <circle r="9" fill="#3b455b"/>
        <path d="M-5 10V20" stroke="#eff8ff"/>
        <path transform="translate(0 24) rotate({-(angle+bend)*.84})" d="M-12 -4H10L24 8V17H-14Z" fill="#485267"/>
      {:else if gear?.legs==="jointed"}
        <rect x="-13" y="-6" width="26" height="34" rx="8" fill={gear.cloth}/>
        <circle r="8" fill={gear.trim}/>
        <g transform="translate(0 24) rotate({-(angle+bend)*.84})">
          <path d="M-14 -3H13Q27 0 26 16H-15Z" fill={gear.cloth}/>
          <path d="M-11 10H22" stroke={gear.trim}/>
        </g>
      {:else}
      {#if art}{@render paint(art.lowerLeg)}{:else}
        <path d="M0 0V24" stroke-width="29"/>
        <path d="M0 0V24" stroke={row===0 ? skin : colors[2]} stroke-width="21"/>
        <path d="M-8 1V18" stroke="#170e32" opacity=".22" stroke-width="5"/>
      {/if}
      <g transform="translate(0 {skeleton.shin}) rotate({-(angle+bend)*.84})">
        {#if art}{@render paint(art.foot)}{:else}
          <path d="M-14 -6H12L14 3Q30 3 30 18H-15Z" fill={colors[3]}/>
          <path d="M-13 12H27M3 0H13M4 5H15" stroke-width="3" opacity=".5"/>
        {/if}
      </g>
      {/if}
    </g>
    {#if !art && row===0}<path d="M-15 -6H14V17H-15Z" fill={colors[2]}/>{/if}
  </g>
{/snippet}

<svg id={stillId} data-form={gear?.form} bind:this={svg} {viewBox} width="100%" height="100%" fill="none" stroke={ink} stroke-width="4" stroke-linejoin="round" stroke-linecap="round">
  <g class:sampled={sample!==undefined} data-joint="pelvis" transform="translate({scene ? 114 : row===0 ? 145 : 128-28*joints.desk} {floor})">
    {#if row === 0 && pose === "working"}
      <g stroke="#90dff7" stroke-width="5" opacity=".8">
        <path class="trail" d="M-104 -45H-72M-116 -26H-84M-94 -7H-68"/>
      </g>
    {/if}
    {#if atDesk && mechanic}
      <g transform="translate(94 -27)" opacity={joints.desk}>
        <rect x="-19" y="-19" width="38" height="81" rx="8" fill={colors[2]}/>
        <path d="M-25 64H25" stroke-width="9"/>
        <path d="M-25 64H25" stroke="#92a8bd" stroke-width="4"/>
        <g transform="rotate({wrench.angle})">
          <path d="M-42 -6H-15A16 16 0 1 1 -15 6H-42Z" fill="#d9e7f2"/>
          <path d="M-9 0L-5 -8H5L9 0L5 8H-5Z" fill="#899cb3" stroke-width="3"/>
        </g>
      </g>
    {:else if atDesk}{@render desk()}{/if}
    <g class:float={floating && animate}>
    {#if gear}
      <Form {gear} {seed} {animate} part="back"/>
      <Form {gear} {seed} {animate} part="effect"/>
    {/if}
    {#if legless}
      <g data-joint="hip" transform="translate(-15 0)"/>
      <g data-joint="farHip" transform="translate(15 0)"/>
    {:else}
    {@render leg(joints.farHip,joints.farKnee,1)}
    {@render leg(joints.hip,joints.knee,-1)}
    {#if art}{@render paint([art.hips])}{:else}
      <path d="M-28 -10H28V8Q0 15 -28 8Z" fill={colors[2]}/>
    {/if}
    {/if}
    <g data-joint="spine" transform="rotate({joints.spine})">
      <g class:breathing={pose==="idle" && !paused && sample===undefined}>
        {@render costume("back","translate(-42 -38) scale(1.7 2)")}
        {#if row !== 2 && !atDesk}{@render arm(joints.farShoulder,joints.farElbow,1)}{/if}
        {#if gear?.body}
          <Form {gear} {seed} part="body"/>
          {@render costume("badge","translate(15 -21) scale(.26)")}
        {:else}
        {#if art}{@render paint(art.torso)}{:else}
          <path d="M-32 0L-29 -40Q-22 -56 0 -56Q26 -56 31 -39L35 0Z" fill={colors[0]}/>
          <path d="M-26 -34L-20 -9L32 -5H-29Z" fill={colors[1]} stroke="none"/>
          {#if row===5}
            <path d="M-24 -47L-16 -23H18L24 -47L31 -41L26 -19L33 0H-30L-25 -21L-31 -40Z" fill={colors[2]}/>
            <path d="M-9 -16H11V-6H-9Z" stroke-width="2"/>
          {:else if row===1}
            <path d="M-18 -9L-12 -22H14L21 -9Z" stroke={colors[1]}/>
            <path d="M-10 -45V-29M11 -45V-29" stroke-width="3"/>
          {:else if row===3 || row===4}
            <path d="M-34 19L-29 -32L-9 -48L0 -7L-4 23ZM34 14L30 -35L17 -48L8 -8L12 19Z" fill={colors[0]}/>
            <path d="M-8 -47H16L9 -6H0Z" fill={row===3 ? "#518cb3" : "#282338"}/>
            <path d="M-14 -44L-21 -31L-8 -24L-16 -19L0 -7" stroke={colors[1]} stroke-width="3"/>
          {:else}
            <path d="M0 -47L8 -35V-3" stroke={row===0 ? "white" : ink} stroke-width="4"/>
            <path d="M-18 -18L-12 -11M21 -18L27 -11" stroke={colors[1]}/>
          {/if}
        {/if}
        {#if gear}
          <Accessories {gear} piece="outfit"/>
          {@render costume("badge","translate(15 -21) scale(.26)")}
        {:else if parts.torso}
          {@render costume("torso","translate(0 -23) scale(1 .8)")}
        {:else if design}
          <g transform="translate(-10 -28)">
            <rect x="-3" y="-3" width="21" height="21" rx="5" fill={colors[2]} stroke-width="2"/>
            <path d={design.emblem} fill={design.accent} stroke="none"/>
          </g>
          <path d="M-21 -48Q0 -35 24 -48L20 -38Q0 -27 -20 -39Z" fill={design.accent} stroke-width="3"/>
        {/if}
        {/if}
        <g data-joint="neck" transform="translate(0 {skeleton.neckY}) rotate({joints.neck})">
          {#if art}
            {@render paint(art.back)}
            {#if gear?.head==="screen" || gear?.head==="hood"}
              <Form {gear} {seed} part="head" happy={pose==="done"}/>
            {:else}
            {@render paint([art.neck])}
            {@render paint(art.face)}
            {@render paint(pose==="done" ? art.joy : art.eyes)}
            {#if gear?.beard && !gear.head}
              <Accessories {gear} piece="beard" tilt={joints.neck+joints.spine}/>
            {/if}
            {@render paint([pose==="done" ? art.cheering : art.mouth])}
            {@render paint(art.top)}
            {#if gear && !gear.head}<Accessories {gear} piece="eyes"/>{/if}
            {#if gear?.head}
              <Form {gear} {seed} part="head" {animate}/>
            {:else if gear?.hat}
              <Accessories {gear} piece="hat"/>
            {:else}
              {@render costume("hat","translate(0 -80) scale(1.65 .82)")}
            {/if}
            {/if}
          {:else}
            <path d="M-10 -8V5L6 11L13 -8" fill={skin}/>
            <g transform="translate({-head[0]} {face*256-head[1]})">
              <clipPath id={clip}><polygon points={hair[face]}/></clipPath>
              <g clip-path={"url(#"+clip+")"}>
                <image href={atlas} width="1024" height="1536" y={-face*256}/>
              </g>
            </g>
          {/if}
        </g>
        {#if atDesk}
          {@render arm(joints.farShoulder+(target.angle-joints.farShoulder)*joints.desk, joints.farElbow+(target.bend-joints.farElbow)*joints.desk,1)}
        {:else if row === 2}{@render arm(joints.farShoulder,joints.farElbow,1)}{/if}
        {@render arm(joints.shoulder,joints.elbow,-1)}
      </g>
    </g>
    </g>
  </g>
</svg>

<style>
  svg { display:block; }
  .sampled :global(*) { animation:none !important; transition:none !important; }
  .prop { opacity:0; transform:scale(.3); }
  .prop.working { opacity:1; transform:none; }
  @media (prefers-reduced-motion:no-preference) {
    .float { animation: hover 1.8s ease-in-out infinite alternate; }
    @keyframes hover { from { transform:translateY(4px) } to { transform:translateY(-8px) } }
    .prop { transition:opacity .1s, transform .15s ease-out; }
    .prop.working { transition-delay:.12s; }
    .working .check { stroke-dasharray:1; animation:tick 1.5s infinite; }
    .trail { animation:dash .68s linear infinite; }
    @keyframes tick { 0%,12% { stroke-dashoffset:1 } 50%,90% { stroke-dashoffset:0 } 100% { stroke-dashoffset:-1 } }
    @keyframes dash { from { transform:translateX(10px); opacity:0 } 25% { opacity:1 } to { transform:translateX(-22px); opacity:0 } }
    .breathing { transform-origin:0 0; animation:inhale 3.2s ease-in-out infinite; }
    @keyframes inhale { 50% { transform:scaleY(1.035) rotate(-1deg); } }
  }
</style>
