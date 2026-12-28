import { describe, expect, it } from "vitest";
import { poses, outfits } from "./lola";
import { stance, step, type Joints } from "./rig";

describe("Lola rig", () => {
  it("preserves motion through interruptions and settles at different refresh rates", () => {
    for (const hz of [30,60,120]) {
      const current = stance(0,"idle",0);
      const velocity = {...current};
      for (const k of Object.keys(velocity) as (keyof Joints)[]) velocity[k] = 0;
      const goal = stance(0,"done",0);
      step(current,velocity,goal,1/hz);
      expect(current.shoulder).toBeGreaterThan(36);
      expect(current.shoulder).toBeLessThan(goal.shoulder);
      const before = current.shoulder;
      const idle = stance(0,"idle",0);
      step(current,velocity,idle,1/hz);
      expect(current.shoulder).toBeGreaterThan(before);
      for(let i=0;i<hz;i++) step(current,velocity,idle,1/hz);
      expect(current.shoulder).toBeCloseTo(idle.shoulder);
    }
  });
  it("keeps every outfit and pose finite across the motion cycle", () => {
    for (const row of outfits.keys()) for (const pose of poses) {
      for(let i=0;i<120;i++) {
        const j = stance(row,pose,i/60);
        expect(Object.values(j).every(Number.isFinite)).toBe(true);
      }
    }
  });
});
