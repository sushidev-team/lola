import type { AvatarScene, AvatarGear } from "$lib/work";

// Ease through the closing segment too, so idle is the loop's resting pose.
export function sceneFrame(scene: AvatarScene, seconds: number) {
  const frames = scene.frames;
  // A frame timestamp can precede the effect's performance.now() by a few ms.
  const phase = (Math.max(0, seconds) % 2.8) / 2.8 * frames.length;
  const index = Math.floor(phase);
  const next = frames[(index + 1) % frames.length];
  const u = (1 - Math.cos((phase - index) * Math.PI)) / 2;
  return frames[index].map((value, i) => value + (next[i] - value) * u);
}

// Long tools pivot at the palm. Lean the tip away from the head as the
// wrist rises, even when the provider supplied a throw or a large rotation.
export function propTransform(prop: string | undefined, [x, y, angle, lift]: number[]) {
  if (prop === "walkingStaff") {
    const lean = (70-x)*.4 + (-y-18)*.7 + angle*.3;
    return `rotate(${Math.min(20, Math.max(4, lean))})`;
  }
  return `translate(0 ${-30-lift}) rotate(${angle})`;
}

// Existing stored scenes use a single form. Expand them only at render time.
const legacy: Record<NonNullable<AvatarGear["form"]>, Partial<AvatarGear>> = {
  android:{head:"screen",body:"panel",arms:"jointed",legs:"jointed"},
  spirit:{head:"hood",body:"wisp",arms:"mittens"},
  fae:{head:"fins",body:"tunic",back:"wings"},
  merfolk:{head:"fins",body:"tail"},
  astronaut:{head:"bubble",body:"panel"},
};

export function resolveGear(scene?: AvatarScene) {
  const initial=scene?.gear;
  if (!initial) return;
  const gear={...(initial.form ? legacy[initial.form] : {}), ...initial};
  // Give an original drawing priority over a stock piece in the same slot.
  for (const layer of scene.layers ?? []) {
    if (!layer.part || layer.part==="prop") gear.prop=undefined;
    if (layer.part==="hat") gear.hat=gear.head=undefined;
    if (layer.part==="back") gear.back=undefined;
  }
  return gear;
}
