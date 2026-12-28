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
