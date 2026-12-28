import type { AvatarScene } from "$lib/work";

// Ease through the closing segment too, so idle is the loop's resting pose.
export function sceneFrame(scene: AvatarScene, seconds: number) {
  const frames = scene.frames;
  const phase = (seconds % 2.8) / 2.8 * frames.length;
  const index = Math.floor(phase);
  const next = frames[(index + 1) % frames.length];
  const u = (1 - Math.cos((phase - index) * Math.PI)) / 2;
  return frames[index].map((value, i) => value + (next[i] - value) * u);
}
