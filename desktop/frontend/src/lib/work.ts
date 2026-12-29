// The Work RPC returns a versioned JSON snapshot. Keep the desktop and phone
// projections in sync with internal/work/store.go. The phone omits private
// prompts, standing instructions and memory.
export type Automation = {
  name:string;
  trigger:"daily"|"weekdays"|"ci"|"attention";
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

export type WorkManager = {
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
  managers: WorkManager[];
  tickets: WorkTicket[];
  events: WorkEvent[];
  version: number;
};

export type WorkChange = {
  createAvatar?: boolean;
  winner?: string;
  recipient?: string;
  recipientRev?: number;
  retryOnce?: boolean;
  op: "revokeRetry" | "handoff" | "split" | "workflow" | "manager" | "pause" | "resume" | "removeManager" | "chat" | "plan" | "run" | "ticket" | "duplicate" |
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

export function reportSchedule(m: Pick<WorkManager,"reportTimes"|"weekdaysOnly"|"interval">) {
  if (m.reportTimes?.length) return (m.weekdaysOnly ? "Weekdays" : "Daily") + " at " + [...m.reportTimes].sort().join(", ") + " local time";
  if (!m.interval) return "";
  return m.interval % 60 ? "Every " + m.interval + " minutes" : m.interval === 60 ? "Hourly" : "Every " + m.interval / 60 + " hours";
}
