import { expect,it } from "vitest";
import { checks,dayStart } from "./calendar";

it("skips elapsed checks and weekend slots",()=>{
  const friday = new Date(2026,0,2,9);
  const rows=checks({interval:0,weekdaysOnly:true,reportTimes:["06:00","10:00"]},friday,dayStart(friday,4));
  expect(rows.map(d=>[d.getDay(),d.getHours()])).toEqual([[5,10],[1,6],[1,10]]);
});
it("anchors interval checks to the last run",()=>{
  const start=new Date(2026,0,2,9,10);
  const rows=checks({interval:60,lastRun:new Date(2026,0,2,9).toISOString()},start,new Date(2026,0,2,12));
  expect(rows.map(d=>d.getHours())).toEqual([10,11]);
});

it("previews month end across leap days",()=>{
  const start=new Date(2028,0,15);
  const rows=checks({interval:0,monthDay:31,reportTimes:["06:00"]},start,new Date(2028,3,1));
  expect(rows.map(d=>d.getDate())).toEqual([31,29,31]);
});
it("previews just the selected weekdays and remaining local times",()=>{
  const friday=new Date(2026,0,2,9);
  const rows=checks({interval:0,reportDays:[5,0],reportTimes:["15:30","08:00"]},friday,dayStart(friday,7));
  expect(rows.map(d=>[d.getDay(),d.getHours()])).toEqual([[5,15],[0,8],[0,15]]);
});
