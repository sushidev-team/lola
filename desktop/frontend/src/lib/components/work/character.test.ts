import {expect, it} from "vitest";
import { customKey, generateCharacter } from "./character";
import { createCharacter } from "./characterCache";
import { grip, ratchet } from "./desk";
import { stance } from "./rig";

it("keeps stock and pinned avatars and generates stable local designs",async()=>{
  for(const name of ["","Security","Lola","Release watch"]) expect(customKey(name,"",0)).toBe("");
  expect(customKey("Updater","",2)).toBe("");
  const key=customKey("Pip","Review dependency upgrades",0);
  expect(key).toMatch(/^\d+\/5\/1$/);
  expect(customKey(" pip ","Maintain repo updates",0)).toBe(key);
  const job=createCharacter(key);
  expect(createCharacter(key)).toBe(job);
  expect(await job).toEqual(generateCharacter(key));
  // Hold the job fixed and compare geometry alone across names.
  const bodies=Array.from({length:12},(_,i)=>generateCharacter(customKey("Updater "+i,"",0)).body);
  for(const part of ["back","face","top","torso","upper","lower","hand","upperLeg","lowerLeg","foot"] as const) {
    const paths=bodies.map(body=>[body[part]].flat().map(p=>p.d).join(" "));
    expect(new Set(paths).size,part).toBeGreaterThan(1);
  }
  const plain=generateCharacter(customKey("Pip","",0));
  const mechanic=generateCharacter(key);
  expect(plain.colors.slice(0,3)).toEqual(mechanic.colors.slice(0,3));
  expect(plain.colors[3]).not.toBe(mechanic.colors[3]); // work boots
});

it("keeps the mechanic's wrist on the handle and the socket on the bolt",()=>{
  for(let i=0;i<168;i++){
    const t=i/120;
    const {hand,angle}=ratchet(t);
    const {spine}=stance(5,"working",t);
    const arm=grip(hand,spine);
    const r=Math.PI/180;
    const a=spine+arm.angle,b=a+arm.bend;
    const x=24*Math.cos(spine*r)+38*Math.sin(spine*r)-28*Math.sin(a*r)-31*Math.sin(b*r);
    const y=24*Math.sin(spine*r)-38*Math.cos(spine*r)+28*Math.cos(a*r)+31*Math.cos(b*r);
    expect(x+35*Math.cos(angle*r)).toBeCloseTo(94,4);
    expect(y+35*Math.sin(angle*r)).toBeCloseTo(-27,4);
  }
});

import { sceneFrame } from "./scene";

it("keeps unfamiliar roles neutral and loops a custom gesture through its resting pose",()=>{
  for (const name of ["Orchard","Kite maker","Moon gardener"]) {
    expect(generateCharacter(customKey(name,"",0)).row).toBe(6);
  }
  const scene={layers:[],frames:[[60,-20,0,0,0,0],[70,-40,30,18,4,10],[66,-35,-5,2,1,-2]]};
  expect(sceneFrame(scene,-.004)).toEqual(scene.frames[0]);
  expect(sceneFrame(scene,0)).toEqual(scene.frames[0]);
  expect(sceneFrame(scene,2.8)).toEqual(scene.frames[0]);
  expect(sceneFrame(scene,2.8/6)[0]).toBeCloseTo(65);
});

import { resolveGear } from "./scene";

it("mixes independent parts and gives custom drawings priority without mutating saved art",()=>{
  const gear={form:"android",body:"tail",back:"wings",hat:"cap",prop:"book",cloth:"#ffeeff",trim:"#525793"} as const;
  const scene={gear,frames:[],layers:[{part:"prop" as const,shape:"oval" as const,fill:"#ffaabb",points:[0,0,24,24]}]};
  expect(resolveGear(scene)).toMatchObject({head:"screen",body:"tail",arms:"jointed",back:"wings",prop:undefined});
  expect(scene.gear.prop).toBe("book");
});
