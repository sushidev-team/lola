import { isWorkerProject, reportOutput } from "../../work";
import type { Automation, AutomationTemplate, Destination, ReportOutput, WorkerPreview, WorkManager } from "../../work";
import { calendarTrigger, scheduleFields, timingFor, triggerLabel, type Timing } from "./calendar";
import { monitors, profiles } from "./profiles";

// The first routine still occupies the original manager fields on disk and
// uses an empty report key for Run once. All routines share one UI model.
export type ReportDraft = {
  primary: boolean;
  added?: boolean;
  name: string;
  prompt: string;
  timing: Timing;
  alsoOn?: Automation["alsoOn"];
  web: boolean;
  dependabot: boolean;
  output: ReportOutput;
  ticketLabels: string[];
  destination?: Destination;
  // The token is saved with the destination. The resolved environment and
  // GitHub repository are for the human's review only.
  worker?: WorkerPreview;
  severity?: string;
  repository: string;
  disabled: boolean;
  pending?: boolean;
  pages?: string;
};

function uniqueName(name:string, reports:ReportDraft[]) {
  const names = new Set(reports.map(a=>a.name.trim().toLowerCase()));
  let title = name;
  for (let i=2; names.has(title.toLowerCase()); i++) title = name+" "+i;
  return title;
}

export function reportsFor(m?:WorkManager):ReportDraft[] {
  const reports:ReportDraft[] = (m?.automations ?? []).map(a=>({
    primary:false, name:a.name, prompt:a.prompt, timing:timingFor(a), alsoOn:a.alsoOn,
    disabled:!!a.disabled, pending:a.pending, pages:a.pages, web:!!a.web, dependabot:!!a.dependabot,
    output:a.output ?? "", ticketLabels:[...(a.ticketLabels ?? [])], destination:a.destination, repository:a.destination?.repository ?? "",
    severity:a.destination?.severity || "high",
  }));
  if (m?.routine || m?.pages) {
    const event = m.onCI ? "ci" : m.onAttention ? "attention" : undefined;
    const timed = m.interval || m.reportTimes?.length;
    reports.unshift({
      primary:true, name:m.routineName || uniqueName("Manager report",reports), prompt:m.routine || "",
      timing:timingFor(timed ? m : {trigger:event || "manual"}), alsoOn:timed ? event : undefined,
      disabled:!!m.routineDisabled, pending:m.attentionPending, pages:m.pages, web:!!m.web, dependabot:!!m.dependabot,
      output:m.output ?? "", ticketLabels:[...(m.ticketLabels ?? [])], destination:m.destination, repository:m.destination?.repository ?? "",
      severity:m.destination?.severity || "high",
    });
  }
  return reports;
}

export function profileFor(kind:AutomationTemplate) {
  if (kind==="competitors" || kind==="updates") return monitors[kind];
  return profiles.find(p=>p.name===({ci:"Release watch",security:"Security",schedule:"Delivery",linear:"Triage",custom:"Delivery"})[kind])!;
}

export function newReport(kind:Exclude<AutomationTemplate,"linear">, reports:ReportDraft[], primary=false, selected?:typeof profiles[number]):ReportDraft {
  const profile = kind==="schedule" && selected ? selected : profileFor(kind);
  const web = kind==="competitors" || kind==="updates";
  const dependabot = kind==="security";
  const title = kind==="schedule" ? profile.name+" check" : kind==="ci" ? "CI failures" : profile.name;
  return {
    primary, added:true, name:kind==="custom" ? "" : uniqueName(title,reports), prompt:kind==="custom" ? "" : profile.routine,
    timing:timingFor({trigger:kind==="ci" ? "ci" : dependabot ? "weekdays" : "daily"}),
    web, dependabot, output:web || dependabot ? "review" : "", ticketLabels:[], repository:"", disabled:false,
  };
}

export function reportResult(a:ReportDraft) {
  return reportOutput(a.timing.trigger==="manual" && a.output ? "review" : a.output);
}

export function publishes(mode:ReportOutput) {
  return mode==="pr" || mode==="merge";
}

export function usesWorker(mode:ReportOutput) {
  return mode==="worker" || publishes(mode);
}

export const severities = [
  {value:"critical",label:"Critical only"},
  {value:"high",label:"High and critical"},
  {value:"moderate",label:"Moderate and above"},
  {value:"low",label:"Low and above"},
];

export function checkedWorker(raw:string, project:string, mode:ReportOutput) {
  const preview=JSON.parse(raw) as WorkerPreview;
  const d=preview?.destination;
  if (!d?.token || !d.agent || !d.branch || d.repository!==project || typeof preview.sandboxed!=="boolean") {
    throw new Error("Cannot verify this project’s worker settings.");
  }
  if (publishes(mode) && !preview.repo) throw new Error("Choose a project with a GitHub repository.");
  return preview;
}

// Pair each trigger with its own inputs and outcome before approving a
// manager update. Never combine publication targets from separate reports.
export type RunSummary = {
  title: string;
  trigger: string;
  output: ReportOutput | "plan";
  ticketLabels?: string[];
  result: string;
  target?: string;
  worker?: {project:string; repo:string; agent:string; branch:string; sandboxed:boolean; severity?:string};
  web?: boolean;
  dependabot?: boolean;
};

export function automationSummary(scheduled:ReportDraft[], autoPlan:boolean, displayName=(id:string)=>id) {
  const runs:RunSummary[] = scheduled.map(a=>{
    const target=a.output==="linear" ? a.destination : undefined;
    const worker=usesWorker(a.output) ? a.worker : undefined;
    return {
      title:a.name.trim(), trigger:triggerLabel(a.timing,a.alsoOn),
      output:a.output, result:reportResult(a),
      ticketLabels:a.output==="lola" ? a.ticketLabels : undefined,
      target:target && target.team+" · "+(target.project || "No project"),
      worker:worker && {
        project:displayName(a.repository), repo:worker.repo, sandboxed:worker.sandboxed,
        agent:worker.destination.agent!, branch:worker.destination.branch!,
        severity:publishes(a.output) ? severities.find(s=>s.value===(a.severity || "high"))?.label : undefined,
      },
      web:a.web, dependabot:a.dependabot,
    };
  });
  if (autoPlan) runs.push({title:"Linear planning", trigger:"New routed issues", result:"Draft subtasks", output:"plan"});
  return runs;
}

export function eventFor(a:ReportDraft) {
  const trigger = a.timing.trigger;
  return trigger==="ci" || trigger==="attention" ? trigger : trigger==="manual" ? undefined : a.alsoOn;
}

function reportFields(a:ReportDraft) {
  const destination=publishes(a.output) && a.destination ? {...a.destination,severity:a.severity || "high"}
    : a.output==="linear" || a.output==="worker" ? a.destination : undefined;
  return {
    web:a.web, dependabot:a.dependabot, pages:a.pages,
    output:a.output, destination,
    ticketLabels:a.output==="lola" && a.ticketLabels.length ? [...a.ticketLabels] : undefined,
  };
}

export function serializeReports(reports:ReportDraft[]) {
  const primary = reports.find(a=>a.primary);
  const event = primary && eventFor(primary);
  const automations:Automation[] = reports.filter(a=>!a.primary).map(a=>{
    const {weekdaysOnly:_, ...schedule} = scheduleFields(a.timing);
    return {
      ...reportFields(a), ...schedule, name:a.name.trim(), prompt:a.prompt.trim(), disabled:a.disabled,
      trigger:a.timing.trigger, alsoOn:calendarTrigger(a.timing) ? a.alsoOn : undefined,
      at:schedule.reportTimes?.[0] ?? "",
    };
  });
  return {
    automations, routine:primary?.prompt.trim() || "", routineName:primary?.name.trim(),
    routineDisabled:!!primary?.disabled, onCI:event==="ci", onAttention:event==="attention",
    ...(primary ? reportFields(primary) : {web:false,dependabot:false,output:"" as const}),
    ...(primary ? scheduleFields(primary.timing) : {interval:0,weekdaysOnly:false,reportTimes:[]}),
  };
}

export function placeholderIn(prompt:string) {
  return prompt.match(/\[(your product and audience|software and installed versions)\]/)?.[0];
}

export function workerCheckError(error:unknown, project?:{stack?:string;defaultBranch?:string}) {
  const message=String(error).replace(/^Error: /,"");
  if (project?.stack && project.defaultBranch && message.includes("Choose a standalone repository with a default branch")) {
    return "Restart the updated Lola daemon to run workers on a single app in a stack.";
  }
  return message;
}

export function needsDestination(a:ReportDraft, scope:{name:string; kind?:string; stack?:string; repo?:string; agent?:string; defaultBranch?:string; sandboxed?:boolean}[]) {
  if (a.output!=="linear" && !usesWorker(a.output)) return false;
  const p=scope.find(p=>p.name===a.repository && isWorkerProject(p));
  const d=a.destination;
  if (!p || !d?.token || d.repository!==a.repository) return true;
  if (a.output==="linear") return !!p.stack;
  if (publishes(a.output) && (!p.repo || !a.dependabot || !severities.some(s=>s.value===(a.severity || "high")))) return true;
  if (!d.agent || !d.branch || (p.agent && p.agent!==d.agent) || (p.defaultBranch && p.defaultBranch!==d.branch)) return true;
  return !!a.worker && ((p.sandboxed!==undefined && p.sandboxed!==a.worker.sandboxed) ||
    (!!p.repo && !!a.worker.repo && a.worker.repo!==p.repo));
}

export function nameIssue(a:ReportDraft, reports:ReportDraft[]) {
  if (!a.name.trim()) return "Name this automation.";
  if (reports.some(other=>other!==a && other.name.trim().toLowerCase()===a.name.trim().toLowerCase())) return "Choose a unique automation name.";
  return "";
}
