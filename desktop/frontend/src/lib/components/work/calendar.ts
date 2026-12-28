import type { WorkManager } from "../../work";

export type Schedule = Pick<WorkManager,"interval"|"reportTimes"|"weekdaysOnly"> & {lastRun?:string};

export function dayStart(date:Date, offset=0) {
  return new Date(date.getFullYear(),date.getMonth(),date.getDate()+offset);
}

// Estimates only. A pending event, pause, edit, or budget hold can move a check.
export function checks(schedule:Schedule, now:Date, end:Date) {
  const dates:Date[]=[];
  const last = Date.parse(schedule.lastRun || "");
  if (schedule.interval >= 15) {
    const step = schedule.interval*60000;
    let next = Number.isFinite(last) ? last+step : +now+step;
    next = Math.max(next,+now);
    for (; next < +end; next+=step) dates.push(new Date(next));
  } else if (schedule.reportTimes?.length) {
    for(let d=dayStart(now);d<end;d=dayStart(d,1)){
      if(schedule.weekdaysOnly && [0,6].includes(d.getDay())) continue;
      for(const clock of schedule.reportTimes){
        const [h,m]=clock.split(":").map(Number);
        const t=new Date(d);
        t.setHours(h,m,0,0);
        if(t>=now && t<end && !(+t<=last)) dates.push(t);
      }
    }
  }
  return dates.sort((a,b)=>+a-+b);
}

export const when = (d:Date) => d.toLocaleString(undefined,{weekday:"short",month:"short",day:"numeric",hour:"2-digit",minute:"2-digit"});

export function calendar(managers:WorkManager[],now:Date,end:Date){
  return managers.filter(m=>!m.paused).flatMap(m=>{
    const rows = checks(m,now,end).map(date=>({date,name:m.name,id:m.id}));
    for(const a of m.automations ?? []){
      if(a.disabled || !["daily","weekdays"].includes(a.trigger)) continue;
      for(const date of checks({interval:0,reportTimes:[a.at],weekdaysOnly:a.trigger==="weekdays",lastRun:a.lastRun},now,end))
        rows.push({date,name:m.name+" · "+a.name,id:m.id});
    }
    return rows;
  }).sort((a,b)=>+a.date-+b.date);
}
