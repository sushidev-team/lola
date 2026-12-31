import { missingAccess, reportSchedule, type Automation, type WorkManager } from "../../work";

export type Schedule = Pick<WorkManager,"interval"|"reportTimes"|"weekdaysOnly"|"reportDays"|"monthDay"> & {lastRun?:string};

export function dayStart(date:Date, offset=0) {
  return new Date(date.getFullYear(),date.getMonth(),date.getDate()+offset);
}

// Estimates only. A pending event, pause, edit, or budget hold can move a check.
export function checks(schedule:Schedule, now:Date, end:Date, limit=Infinity) {
  const dates:Date[]=[];
  const last = Date.parse(schedule.lastRun || "");
  if (schedule.interval >= 15) {
    const step = schedule.interval*60000;
    let next = Number.isFinite(last) ? last+step : +now+step;
    next = Math.max(next,+now);
    for (; next < +end && dates.length < limit; next+=step) dates.push(new Date(next));
  } else if (schedule.reportTimes?.length) {
    for(let d=dayStart(now);d<end && dates.length < limit;d=dayStart(d,1)){
      if(schedule.weekdaysOnly && [0,6].includes(d.getDay())) continue;
      if(schedule.reportDays?.length && !schedule.reportDays.includes(d.getDay())) continue;
      if(schedule.monthDay && d.getDate()!==Math.min(schedule.monthDay,new Date(d.getFullYear(),d.getMonth()+1,0).getDate())) continue;
      for(const clock of schedule.reportTimes){
        const [h,m]=clock.split(":").map(Number);
        const t=new Date(d);
        t.setHours(h,m,0,0);
        if(t>=now && t<end && !(+t<=last)) dates.push(t);
      }
    }
  }
  return dates.sort((a,b)=>+a-+b).slice(0,limit);
}

export const when = (d:Date) => d.toLocaleString(undefined,{weekday:"short",month:"short",day:"numeric",hour:"2-digit",minute:"2-digit"});

export function calendar(managers:WorkManager[],now:Date,end:Date,limit=Infinity){
  return managers.filter(m=>!m.paused).flatMap(m=>{
    const rows = (m.routineDisabled || m.pages || missingAccess(m.capabilities,m) ? [] : checks(m,now,end,limit))
      .map(date=>({date,name:m.routineName ? m.name+" · "+m.routineName : m.name,id:m.id}));
    for(const a of m.automations ?? []){
      if(a.disabled || a.pages || missingAccess(m.capabilities,a)) continue;
      for(const date of checks({...scheduleFields(timingFor(a)),lastRun:a.lastRun},now,end,limit))
        rows.push({date,name:m.name+" · "+a.name,id:m.id});
    }
    return rows;
  }).sort((a,b)=>+a.date-+b.date);
}

// Keep unsaved values when switching triggers. Serialize only the active one.
export type Timing = {
  trigger: Automation["trigger"];
  days:number[];
  monthDay:number;
  times:string[];
  unit:number;
  every:number;
};
export function timingFor(source:Partial<Automation> & {weekdaysOnly?:boolean}):Timing {
  const interval=source.interval || 1440;
  const unit=interval%1440===0 ? 1440 : interval%60===0 ? 60 : 1;
  return {
    trigger: source.trigger ?? (source.interval ? "interval" : source.monthDay ? "monthly"
      : source.reportDays?.length ? "weekly" : source.weekdaysOnly ? "weekdays" : "daily"),
    days:source.reportDays?.length ? [...source.reportDays] : [1],
    monthDay:source.monthDay || 1,
    times:source.reportTimes?.length ? [...source.reportTimes] : [source.at || "06:00"],
    unit,every:interval/unit,
  };
}
export function eventTrigger(t:Timing) { return t.trigger==="ci" || t.trigger==="attention"; }
export function calendarTrigger(t:Timing) { return !eventTrigger(t) && t.trigger!=="manual"; }
export function scheduleFields(t:Timing):Schedule {
  const timed=calendarTrigger(t) && t.trigger!=="interval";
  return {
    interval:t.trigger==="interval" ? (t.every||0)*t.unit : 0,
    reportTimes:timed ? [...t.times].sort() : [],
    weekdaysOnly:timed && t.trigger==="weekdays",
    reportDays:timed && t.trigger==="weekly" ? [...t.days].sort((a,b)=>(a+6)%7-(b+6)%7) : undefined,
    monthDay:timed && t.trigger==="monthly" ? t.monthDay : undefined,
  };
}
export function timingIssue(t:Timing) {
  if(eventTrigger(t) || t.trigger==="manual") return "";
  if(t.trigger==="interval") return !Number.isInteger(t.every) || t.every*t.unit<15 || t.every*t.unit>10080 ? "Choose an interval from 15 minutes to 7 days." : "";
  if(t.trigger==="weekly" && !t.days.length) return "Choose at least one day.";
  if(t.times.some(v=>!v)) return "Enter a time.";
  return new Set(t.times).size!==t.times.length ? "Choose distinct times." : "";
}
function eventLabel(event:"ci"|"attention") {
  return event==="ci" ? "CI failures" : "Session needs attention";
}
export function triggerLabel(t:Timing, alsoOn?:Automation["alsoOn"]) {
  if(t.trigger==="manual") return "Manual";
  if(t.trigger==="ci" || t.trigger==="attention") return eventLabel(t.trigger);
  return [reportSchedule(scheduleFields(t)),alsoOn && eventLabel(alsoOn)].filter(Boolean).join(" · ");
}
