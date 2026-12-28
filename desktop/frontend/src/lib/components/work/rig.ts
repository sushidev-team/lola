import type { Pose } from "./lola";

// Angles are in degrees from the downward axis. Elbows and knees rotate
// relative to the upper limb. Keep angles unwrapped through a gesture.
export type Joints = {
  spine:number; neck:number; lift:number;
  shoulder:number; elbow:number; farShoulder:number; farElbow:number;
  hip:number; knee:number; farHip:number; farKnee:number;
};

export function stance(role:number, pose:Pose, seconds:number): Joints {
  const phase = seconds * Math.PI * 2;
  const sway = Math.sin(phase * .45);
  const j = { spine:0, neck:0, lift:0, shoulder:36, elbow:-82,
    farShoulder:-36, farElbow:82, hip:17, knee:3, farHip:-12, farKnee:3 };
  if (role === 3) Object.assign(j,{shoulder:-8,elbow:-32,farShoulder:8,farElbow:32});
  if (pose === "idle") return j;
  if (pose === "thinking") {
    return {...j, spine:-4, neck:-10 + 3*sway, shoulder:-22, elbow:-72,
      farShoulder:-63, farElbow:-158 + 4*sway};
  }
  if (pose === "done") {
    const jump = Math.max(0, Math.sin(Math.min(seconds/.64,1)*Math.PI));
    return {...j, spine:-5, neck:7, lift:jump*21,
      shoulder:(role===1 ? 99 : 119)+6*sway, elbow:role===1 ? 12 : 32, farShoulder:role===1 ? -100 : -121, farElbow:(role===1 ? -12 : -32)+7*sway,
      hip:17+10*jump, knee:3+42*jump, farHip:-12-45*jump, farKnee:3+62*jump};
  }
  switch (role) {
    case 0: { // Opposite arm and leg swing, folding the trailing knee on recovery.
      const stride = phase * 1.48;
      const swing = Math.sin(stride);
      return {...j,spine:14,neck:-10+2*Math.cos(stride*2), lift:3*Math.abs(swing),
        shoulder:15-52*swing, elbow:-81+10*swing, farShoulder:15+52*swing,farElbow:-81-10*swing,
        hip:-20+52*swing,knee:12+80*Math.max(0,Math.cos(stride)),
        farHip:-20-52*swing,farKnee:12+80*Math.max(0,-Math.cos(stride))};
    }
    case 1: return {...j,neck:5*sway,farShoulder:-49,farElbow:-48+14*sway};
    case 2: return {...j,neck:-7+4*sway,farShoulder:-105,farElbow:-111+5*sway};
    case 3: return {...j,spine:22+4*sway,neck:-14,shoulder:22,elbow:-12,farShoulder:2,farElbow:10};
    case 4: return {...j,spine:33+5*sway,neck:-18,shoulder:41,elbow:-34,farShoulder:-9,farElbow:-24,hip:5,knee:72,farHip:-65,farKnee:73};
    default: return {...j,spine:16,neck:-10+4*sway,shoulder:12,elbow:-30,farShoulder:-28,farElbow:-52+24*Math.sin(phase)};
  }
}

// Exact critically damped spring solution. Preserve angular velocity on
// interruption so a quick change of state doesn't restart the movement.
export function step(j:Joints, velocity:Joints, target:Joints, dt:number) {
  let moving = false;
  for (const key of Object.keys(j) as (keyof Joints)[]) {
    const speed = key === "neck" ? 14 : key.toLowerCase().includes("elbow") ? 18 : 23;
    const decay = Math.exp(-speed*dt);
    const delta = j[key] - target[key];
    const c = velocity[key] + speed*delta;
    j[key] = target[key] + (delta+c*dt)*decay;
    velocity[key] = (velocity[key]-speed*c*dt)*decay;
    moving ||= Math.abs(j[key]-target[key]) > .05 || Math.abs(velocity[key]) > .1;
  }
  return moving;
}

export function reach(hip:number,knee:number) {
  return 26*Math.cos(hip*Math.PI/180) + 24*Math.cos((hip+knee)*Math.PI/180);
}
