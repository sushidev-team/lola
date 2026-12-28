import { skeleton } from "./rig";

// Desk coordinates are local to the hip. The spine turns independently.
// The hand and its prop share a single timeline so they never drift apart.
export type Point = { x:number; y:number };
const mix = (a:number,b:number,t:number) => a+(b-a)*t;
function ease(t:number) {
  t = Math.max(0,Math.min(1,t));
  return t*t*(3-2*t);
}

// Solve the two bone chain for the grip, keeping the elbow below the hand.
export function grip({x,y}:Point, spine = 0) {
  // Undo the torso rotation before measuring from the shoulder socket.
  const r = spine*Math.PI/180;
  const dx = x*Math.cos(r)+y*Math.sin(r)-skeleton.shoulderX;
  const dy = y*Math.cos(r)-x*Math.sin(r)-skeleton.shoulderY;
  const {upperArm:a,forearm:b} = skeleton;
  const cosine = (dx*dx+dy*dy-a*a-b*b)/(2*a*b);
  const bend = -Math.acos(Math.max(-1,Math.min(1,cosine)));
  const angle = Math.atan2(-dx,dy)-Math.atan2(b*Math.sin(bend),a+b*Math.cos(bend));
  return {angle:angle*180/Math.PI, bend:bend*180/Math.PI};
}

export const trays = [-47,-4];
export function sortTicket(seconds:number) {
  const cycle = seconds/1.48;
  const tray = Math.floor(cycle)%2;
  const t = cycle%1;
  const travel = ease((t-.08)/.46);
  const back = ease((t-.62)/.38);
  const x = mix(33,70,travel);
  const y = mix(-9,trays[tray],travel)-16*Math.sin(Math.PI*travel);
  const hand = {x:mix(x,33,back), y:mix(y,-9,back)-24*Math.sin(Math.PI*back)};
  // Leave the delivered ticket in its tray while the hand returns.
  // Clear that tray only when the next ticket of its color is due.
  const previous = Math.floor(cycle)-1;
  return {hand, tray, x, y, previousOpacity:previous<0 ? 0 : 1-ease((t-.82)/.18)};
}

// Draw the roof, walls, doorway and hatch marks in one continuous stroke.
const plan = [[55,-27],[76,-47],[98,-27],[93,-27],[93,-8],[60,-8],[60,-27],
  [93,-27],[82,-27],[82,-8],[82,-20],[72,-20],[72,-8],[64,-8],[68,-14],[64,-14],[68,-20]];
const lengths = plan.slice(1).map(([x,y],i) => Math.hypot(x-plan[i][0],y-plan[i][1]));
const total = lengths.reduce((n,len) => n+len,0);
export function sketch(seconds:number) {
  const t = seconds%3.4;
  let left = total*ease(t/2.5);
  let d = "M"+plan[0].join(" ");
  let [x,y] = plan[0];
  for (const [i,length] of lengths.entries()) {
    const fraction = Math.min(1,left/length);
    x = mix(x,plan[i+1][0],fraction);
    y = mix(y,plan[i+1][1],fraction);
    d += "L"+x+" "+y;
    if (left<=length) break;
    left -= length;
  }
  const back = ease((t-2.65)/.75);
  const tip = {x:mix(x,55,back),y:mix(y,-27,back)-12*Math.sin(Math.PI*back)};
  return {hand:{x:tip.x-21,y:tip.y-7},d,opacity:1-ease((t-3)/.4)};
}

// Ratchet around a fixed socket. Both the grip and wrench use the same angle.
export function ratchet(seconds:number) {
  const turn = seconds * 2 * Math.PI / 1.4;
  const angle = -12 + 30*Math.cos(turn);
  const radians=angle*Math.PI/180;
  return {angle,hand:{x:94-35*Math.cos(radians),y:-27-35*Math.sin(radians)}};
}
