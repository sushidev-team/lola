import { figure } from "./figure";
import { role, outfits } from "./lola";

export type Character = {
  seed:number;
  row:number;
  body:ReturnType<typeof figure>;
  colors:string[];
  emblem:string;
  accent:string;
  mechanic:boolean;
};

const originals = new Set([...outfits,"Lola","Security"].map(s=>s.toLowerCase()));

export function customKey(name:string, instructions:string, avatar:number, variant="") {
  name=name.trim().toLowerCase();
  if (avatar || !name || (!variant && originals.has(name))) return "";
  const brief=instructions.toLowerCase();
  let seed=2166136261;
  for (const c of name+variant) seed=Math.imul(seed^c.codePointAt(0)!,16777619)>>>0;
  if (variant) return [seed,6,0].join("/");
  const maintenance=/\b(updater|updates?|upgrades?|maintenance|maintainer|renovate|dependabot|patching|mechanic)\b/;
  const mechanic=maintenance.test(name) || (!/security|audit|vulnerabilit|cve/.test(name+" "+brief) && maintenance.test(brief));
  const row=mechanic ? 5 : /security|audit|vulnerabilit|cve/.test(name) ? 4 :
    /documentation|writer|docs|report|metrics|analytics/.test(name) ? 3 :
    /support|inbox|intake/.test(name) ? 1 : role(name) ?? role(brief) ?? 6;
  // Keep the draft and instructions out of the worker and the shared cache.
  return [seed,row,Number(mechanic)].join("/");
}

// Produce a compact costume and motion recipe using only local assets.
export function generateCharacter(key:string):Character {
  const [seed,row,tool]=key.split("/").map(Number);
  const mechanic=tool===1;
  const hue=seed%360;
  const accent = (hue+145+((seed>>>12)%65))%360;
  const colors=[`hsl(${hue} 63% 73%)`,`hsl(${hue} 42% 42%)`,`hsl(${(hue+205)%360} 38% 38%)`,mechanic ? "#ab6941" : "#fff3de"];
  // A small sewn patch made of mirrored pixels, reproducible across clients.
  let emblem="";
  for(let y=0;y<5;y++) for(let x=0;x<5;x++) {
    if(seed & (1<<(y*3+Math.min(x,4-x)))) emblem+="M"+(x*3)+" "+(y*3)+"h3v3h-3Z";
  }
  const trim=`hsl(${accent} 85% 72%)`;
  return {seed,row,body:figure(seed,row,colors,trim),colors,accent:trim,emblem,mechanic};
}
