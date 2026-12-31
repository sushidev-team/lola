// The Work RPC returns a versioned JSON snapshot. Keep the desktop and phone
// projections in sync with internal/work/store.go. The phone omits private
// prompts, standing instructions and memory.
export type ProposalTask = { project:string; title:string; brief:string; criteria:string };
export type WorkProposal = ProposalTask & {
  id:number; replyId?:number; manager:string; source:string; at:string; evidence:string; issueId?:string; publishing?:boolean;
};
export type LinearPreview = { team:string; project:string; title:string; description:string; review:string };
export type Finding = { name:string; url:string; details:string; new?:boolean };
export type ReportOutput = "" | "review" | "lola" | "linear" | "worker" | "pr" | "merge";
export type WorkerPreview = { destination:Destination; repo:string; sandboxed:boolean };
export type Destination = { agent?:string; branch?:string; severity?:string; repository:string; team:string; project:string; token:string };
// Single-repository workers can use an app in a stack. The parent has no
// checkout. Linear routing still requires an independent polling project.
export function isWorkerProject(p:{kind?:string}) {
  return p.kind!=="stack";
}
export function manualRunLabel(output?:ReportOutput) {
  if (output==="worker" || output==="pr" || output==="merge") return "Preview run";
  return output==="linear" || output==="lola" ? "Run once for review" : "Run once";
}
export function reportOutput(output?:ReportOutput) {
  switch (output) {
    case "review": return "Review in Needs you";
    case "lola": return "Add to Lola · To do";
    case "worker": return "Queue Lola workers";
    case "pr": return "Open a dependency fix PR";
    case "merge": return "Merge dependency fixes after checks";
    case "linear": return "Automatic Linear issues";
    default: return "Report only";
  }
}
export type ManagerCapabilities = { web:boolean; dependabot:boolean };
export type AutomationTemplate = "schedule"|"ci"|"linear"|"security"|"competitors"|"updates"|"custom";
export type Automation = {
  web?:boolean;
  pages?:string; // Legacy page watches require an explicit choice.
  output?:ReportOutput;
  ticketLabels?:string[];
  destination?:Destination;
  name:string;
  trigger:"daily"|"weekdays"|"weekly"|"monthly"|"interval"|"ci"|"attention"|"manual";
  alsoOn?:"ci"|"attention";
  reportTimes?:string[];
  reportDays?:number[];
  monthDay?:number;
  interval?:number;
  at:string;
  prompt:string;
  disabled?:boolean;
  dependabot?:boolean;
  pending?:boolean;
  lastRun?:string;
};
export type AvatarGear = {
  head?:"screen"|"hood"|"bubble"|"fins"|"optic";
  body?:"panel"|"plates"|"tunic"|"wisp"|"tail";
  arms?:"jointed"|"plated"|"mittens";
  legs?:"jointed"|"plated";
  back?:"wings";
  form?:"android"|"spirit"|"fae"|"merfolk"|"astronaut";
  effect?:"fire"|"stars"|"bubbles"|"signal"|"leaves"|"wisps";
  motion?:string; neck?:"stethoscope";
  beard?:"long"|"short"|"moustache"; beardColor?:string; hatColor?:string;
  hat?:string; eyes?:string; outfit?:string; prop?:string; cloth:string; trim:string;
};
export type AvatarScene = {
  gear?:AvatarGear;
  layers: {shape?:"polygon"|"oval"|"box"|"curve"|"stroke"; part?: "back"|"shoulder"|"cuff"|"badge"|"hat"|"face"|"torso"|"leftShin"|"rightShin"|"prop"; fill:string; points:number[]}[];
  frames: number[][];
};

// A human-authored rule can bind a single verified repository. Only the
// daemon grants a particular ticket permission to publish or merge.
export type TicketRule = {
  id:string;
  enabled:boolean;
  destination:Destination;
  mode:"worker" | "pr" | "merge";
  labels:string[];
  match?:"all"|"any"|"project";
  files?:string[];
};
export type WorkManager = {
  ticketRules?:TicketRule[];
  capabilities?: ManagerCapabilities;
  routineName?: string;
  routineDisabled?: boolean;
  web?:boolean;
  pages?:string;
  output?:ReportOutput;
  ticketLabels?:string[];
  destination?:Destination;
  avatarBrief?: string;
  avatarVariant?: string;
  scene?: AvatarScene;
  avatarStatus?: "queued" | "running" | "failed";
  automations?:Automation[];
  avatar?: number;
  id: string;
  name: string;
  instructions: string;
  all: boolean;
  projects: string[];
  exclude: string[];
  watch: boolean;
  autoPlan?: boolean;
  onAttention?: boolean;
  dependabot?: boolean;
  onCI?: boolean;
  reportTimes?: string[];
  weekdaysOnly?: boolean;
  reportDays?: number[];
  monthDay?: number;
  dailyRuns?: number;
  workerUSD?: number;
  workerCap?: number;
  runsUsed?: number;
  runDay?: string;
  attentionPending?: boolean;
  paused: boolean;
  memory: string;
  agent: string;
  interval: number; // minutes, 0 when disabled
  routine: string;
  lastRun: string;
  busy: boolean;
  rev: number;
};

export type WorkTicket = {
  manualOnly?:boolean;
  delivery?: "worker" | "pr" | "merge";
  retryOnce?: boolean;
  comparison?: boolean;
  winner?: string;
  id: string;
  title: string;
  brief: string;
  criteria: string;
  manager: string;
  projects: string[];
  parent: string;
  after: string[];
  state: "draft" | "ready" | "running" | "review" | "done" | "cancelled" | "failed" | "blocked";
  priority: number;
  labels: string[];
  link: string;
  rev: number;
  sessions: string[];
  reason: string;
  evidence: string;
  agent: string;
  attempts: number;
  created: string;
  updated: string;
  limit: number; // root launch budget, including retries
};

export type WorkEvent = {
  launchMode?:WorkTicket["delivery"];
  findings?:Finding[];
  reportName?:string;
  reportId?:number;
  reportOnly?:boolean;
  proposalId?:number;
  run?:string;
  outcome?:string;
  peer?: string;
  id: number;
  manager: string;
  ticket: string;
  kind: string;
  text: string;
  at: string;
  session: string;
};

export type WorkSnapshot = {
  proposals?:WorkProposal[];
  managers: WorkManager[];
  tickets: WorkTicket[];
  events: WorkEvent[];
  version: number;
};

export type WorkChange = {
  property?:"automation"|"assignee"|"agent"|"status"|"priority"|"project"|"labels";
  tickets?:Pick<WorkTicket,"id"|"rev">[];
  replyId?:number;
  proposalIds?: number[];
  proposalId?:number;
  issue?:string;
  task?:ProposalTask;
  review?:string;
  report?:string;
  createAvatar?: boolean;
  winner?: string;
  recipient?: string;
  recipientRev?: number;
  retryOnce?: boolean;
  op: "setContent" | "setProperty" | "startTickets" | "acceptProposals" | "propose" | "dismissProposal" | "acceptProposal" | "publishProposal" | "revokeRetry" | "handoff" | "split" | "workflow" | "saveManagerRules" | "saveManager" | "pause" | "resume" | "removeManager" | "chat" | "plan" | "run" | "ticket" | "duplicate" |
    "start" | "retry" | "fail" | "cancel" | "review" | "done" | "reopen" | "link" | "releaseGoal";
  request: string;
  manager?: Partial<WorkManager>;
  managerId?: string;
  compareProject?: string;
  compareFiles?: string;
  contextProject?: string;
  files?: string;
  text?: string;
  ticketId?: string;
  ticketRev?: number;
  rev?: number;
  ticket?: Partial<WorkTicket>;
  session?: string;
};

// Older managers have only per-report requests. A missing grant object
// must never let a newly added input through once the manager is edited.
export function managerCapabilities(m?:WorkManager):ManagerCapabilities {
  if (m?.capabilities) return {web:!!m.capabilities.web, dependabot:!!m.capabilities.dependabot};
  return {
    web:!!(m?.web || m?.automations?.some(a=>a.web)),
    dependabot:!!(m?.dependabot || m?.automations?.some(a=>a.dependabot)),
  };
}
export function missingAccess(grants:ManagerCapabilities|undefined, report:Partial<ManagerCapabilities>) {
  if (!grants) return "";
  return [report.web && !grants.web && "Web search",report.dependabot && !grants.dependabot && "Dependency alerts"].filter(Boolean).join(" and ");
}

export function reportSchedule(m: Pick<WorkManager,"reportTimes"|"weekdaysOnly"|"interval"|"reportDays"|"monthDay">) {
  if (m.reportTimes?.length) {
    const days=m.reportDays?.length ? m.reportDays.map(day=>["Sun","Mon","Tue","Wed","Thu","Fri","Sat"][day]).join(", ")
      : m.monthDay ? (m.monthDay===31 ? "Last day of the month" : "Monthly on day "+m.monthDay)
      : m.weekdaysOnly ? "Weekdays" : "Daily";
    return days+" at "+[...m.reportTimes].sort().join(", ")+" local time";
  }
  if (!m.interval) return "";
  if (m.interval%1440===0) return m.interval===1440 ? "Every 24 hours" : "Every "+m.interval/1440+" days";
  return m.interval % 60 ? "Every " + m.interval + " minutes" : m.interval === 60 ? "Hourly" : "Every " + m.interval / 60 + " hours";
}
