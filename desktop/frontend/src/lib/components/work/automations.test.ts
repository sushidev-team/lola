import { describe, expect, it } from "vitest";
import { managerCapabilities, missingAccess, type WorkManager } from "../../work";
import { calendar, dayStart, triggerLabel } from "./calendar";
import { eventFor, newReport, reportResult, reportsFor, serializeReports } from "./automations";

describe("manager automation drafts",()=>{
  const manager = {
    id:"lola", name:"Lola", routine:"Check progress", interval:0, reportTimes:["06:00","16:00"],
    onCI:true, dependabot:true, automations:[
      {name:"Market",trigger:"weekly",reportDays:[3],at:"08:00",prompt:"Find new entrants",web:true,alsoOn:"attention"},
      {name:"Manager report",trigger:"monthly",monthDay:31,at:"09:00",prompt:"Check releases",disabled:true},
    ],
  } as WorkManager;
  it("round-trips an older manager's separate sources, times, alerts and pauses",()=>{
    const drafts=reportsFor(manager);
    expect(drafts.map(a=>a.name)).toEqual(["Manager report 2","Market","Manager report"]);
    expect(managerCapabilities(manager)).toEqual({web:true,dependabot:true});
    expect(drafts.map(eventFor)).toEqual(["ci","attention",undefined]);
    expect(triggerLabel(drafts[0].timing,drafts[0].alsoOn)).toContain("CI failures");
    const saved=serializeReports(drafts);
    expect(saved).toMatchObject({
      routine:"Check progress",web:false,dependabot:true,onCI:true,reportTimes:["06:00","16:00"],
      automations:[
        {name:"Market",web:true,dependabot:false,trigger:"weekly",alsoOn:"attention",reportDays:[3],reportTimes:["08:00"]},
        {name:"Manager report",web:false,dependabot:false,trigger:"monthly",disabled:true,monthDay:31,reportTimes:["09:00"]},
      ],
    });
    expect(reportsFor({...manager,...saved})).toEqual(drafts);
  });

  it("never infers an explicit denial from the list of requested sources",()=>{
    const capabilities={web:false,dependabot:true};
    const m={...manager,capabilities};
    const grants=managerCapabilities(m);
    expect(grants).toEqual(capabilities);
    expect(reportsFor(m).map(a=>missingAccess(grants,a))).toEqual(["","Web search",""]);
    grants.web=true;
    expect(m.capabilities.web).toBe(false);
  });

  it("omits unused schedules, events and direct output labels on manual runs",()=>{
    const drafts=reportsFor(manager);
    for(const a of drafts) a.timing.trigger="manual";
    drafts[1].output="lola";
    expect(reportResult(drafts[1])).toBe("Review in Needs you");
    const saved=serializeReports(drafts);
    expect(saved).toMatchObject({onCI:false,onAttention:false,reportTimes:[],interval:0});
    expect(saved.automations[0]).toMatchObject({trigger:"manual",at:"",reportTimes:[],interval:0});
    expect(saved.automations[0].alsoOn).toBeUndefined();
    expect(saved.automations[0].reportDays).toBeUndefined();
    expect(saved.automations[1].monthDay).toBeUndefined();
    expect(reportsFor({...manager,...saved}).every(a=>a.timing.trigger==="manual")).toBe(true);
  });

  it("does not promote a named report or leak a removed routine's permissions",()=>{
    const saved=serializeReports(reportsFor(manager).slice(1));
    expect(saved).toMatchObject({routine:"",web:false,dependabot:false,onCI:false,reportTimes:[],interval:0});
    expect(saved.automations.map(a=>a.name)).toEqual(["Market","Manager report"]);
  });

  it("skips paused and access-held runs on the calendar without hiding siblings",()=>{
    const now=new Date(2027,0,6,5);
    const end=dayStart(now,1);
    const m={...manager,routineName:"Alerts",capabilities:{web:false,dependabot:true}};
    expect(calendar([m],now,end).map(row=>row.name)).toEqual(["Lola · Alerts","Lola · Alerts"]);
    m.capabilities={web:true,dependabot:false};
    expect(calendar([m],now,end).map(row=>row.name)).toEqual(["Lola · Market"]);
    expect(calendar([{...m,routineDisabled:true,capabilities:{web:false,dependabot:true}}],now,end)).toEqual([]);
  });

  it("keeps the first setup blank and makes each selected template independent",()=>{
    expect(reportsFor()).toEqual([]);
    const first=newReport("competitors",[],true);
    const second=newReport("competitors",[first]);
    second.timing.times[0]="12:00";
    expect(first.name).toBe("Competitor watch");
    expect(second.name).not.toBe(first.name);
    expect(first.timing.times).toEqual(["06:00"]);
    expect(first.web).toBe(true);
    expect(newReport("custom",[])).toMatchObject({name:"",prompt:"",web:false,dependabot:false,output:""});
  });
});
