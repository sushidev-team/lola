import type { Pose } from "./lola";

// Shared by the renderer, inverse kinematics and the alignment preview.
export const skeleton = {
  shoulderX:24, shoulderY:-38, neckY:-53, hipX:15,
  upperArm:28, forearm:31, thigh:26, shin:24, ankleY:224,
} as const;

// Angles are in degrees from the downward axis. Elbows and knees rotate
// relative to the upper limb. Keep angles unwrapped through a gesture.
export type Joints = {
  desk:number; spine:number; neck:number; lift:number;
  shoulder:number; elbow:number; farShoulder:number; farElbow:number;
  hip:number; knee:number; farHip:number; farKnee:number;
};

export function stance(role:number, pose:Pose, seconds:number): Joints {
  const phase = seconds * Math.PI * 2;
  const sway = Math.sin(phase * .45);
  const j = { desk:0, spine:0, neck:0, lift:0, shoulder:36, elbow:-82,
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
      // Facing right, the planted foot travels left as the hip angle
      // increases. Only bend the knee on the forward recovery stroke.
      const recovery = -Math.cos(stride);
      return {...j,spine:14,neck:-10+2*Math.cos(stride*2), lift:3*Math.abs(swing),
        shoulder:15-52*swing, elbow:-81+10*swing, farShoulder:15+52*swing,farElbow:-81-10*swing,
        hip:-20+52*swing,knee:12+80*Math.max(0,recovery),
        farHip:-20-52*swing,farKnee:12+80*Math.max(0,-recovery)};
    }
    case 1: // Sort the incoming queue into two trays.
      return {...j, desk:1, spine:4+2*sway, neck:3+5*Math.cos(phase/2.96), shoulder:15, elbow:-66};
    case 2: // Raise the release flag.
      return {...j, neck:-6+4*sway, farShoulder:-55-12*sway, farElbow:-60-8*sway};
    case 3: // Read the checklist and nod.
      return {...j, spine:8, neck:5+6*Math.cos(phase), shoulder:-16, elbow:-70, farShoulder:-27, farElbow:-73};
    case 4: // Sweep a magnifier over the ground.
      return {...j, spine:25+5*sway, neck:-11, shoulder:36, elbow:-43,
        farShoulder:-42, farElbow:-31+21*sway, hip:5, knee:62, farHip:-58, farKnee:65};
    case 5: // Draft a house on the easel.
      return {...j, desk:1, spine:3+1.5*sway, neck:5+4*sway, shoulder:18, elbow:-58};
    case 6: return {...j, neck:4*sway, farShoulder:-60, farElbow:-78+14*sway};
    default: return j;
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
  return skeleton.thigh*Math.cos(hip*Math.PI/180) + skeleton.shin*Math.cos((hip+knee)*Math.PI/180);
}
