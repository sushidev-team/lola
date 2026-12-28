import { stance } from "./rig";
import { expect, it } from "vitest";
import { grip, sketch, sortTicket, trays } from "./desk";

it("carries each ticket into the matching tray and leaves it there", () => {
  for (const tray of [0,1]) {
    const at = (t:number) => sortTicket(1.48*(t+tray));
    const pickup = at(.05);
    expect(pickup.hand).toEqual({x:33,y:-9});
    const moving = at(.34);
    expect(moving.hand).toEqual({x:moving.x,y:moving.y});
    const placed = at(.78);
    expect(placed.tray).toBe(tray);
    expect(placed.x).toBe(70);
    expect(placed.y).toBeCloseTo(trays[tray]);
    expect(placed.hand.x).toBeLessThan(placed.x);
    expect(at(.999).hand.x).toBeCloseTo(33);
    expect(at(1.01).previousOpacity).toBe(1);
  }
});

it("keeps the wrist reachable and the pencil on the growing stroke", () => {
  for(let i=0;i<340;i++){
    const t=i/100;
    const plan=sketch(t);
    for(const hand of [plan.hand, sortTicket(t).hand]){
      const {angle,bend}=grip(hand);
      const a=angle*Math.PI/180, b=(angle+bend)*Math.PI/180;
      expect(24-28*Math.sin(a)-31*Math.sin(b)).toBeCloseTo(hand.x);
      expect(-38+28*Math.cos(a)+31*Math.cos(b)).toBeCloseTo(hand.y);
    }
    if(t<=2.5){
      const [x,y]=plan.d.split("L").at(-1)!.split(" ").map(Number);
      expect(x).toBeCloseTo(plan.hand.x+21);
      expect(y).toBeCloseTo(plan.hand.y+7);
    }
  }
});

it("keeps the wrist on the desk as the spine leans through a complete cycle", () => {
  for (const role of [1,5]) {
    for (let frame=0;frame<420;frame++) {
      const t=frame/120;
      const {spine}=stance(role,"working",t);
      const hand=(role===1 ? sortTicket(t) : sketch(t)).hand;
      const {angle,bend}=grip(hand,spine);
      const r=spine*Math.PI/180, a=(spine+angle)*Math.PI/180, b=a+bend*Math.PI/180;
      // Forward projection from pelvis to wrist, independent of the solver.
      const x=24*Math.cos(r)+38*Math.sin(r)-28*Math.sin(a)-31*Math.sin(b);
      const y=24*Math.sin(r)-38*Math.cos(r)+28*Math.cos(a)+31*Math.cos(b);
      expect(Math.hypot(x-hand.x,y-hand.y)).toBeLessThan(.001);
    }
  }
});
