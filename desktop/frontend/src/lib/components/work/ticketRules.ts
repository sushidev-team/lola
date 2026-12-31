import type { ProjectInfo } from "$lib/store.svelte";
import { isWorkerProject } from "$lib/work";
import type { Destination, TicketRule, WorkManager, WorkTicket, WorkerPreview } from "$lib/work";
import { checkedWorker } from "./automations";

export type RuleDraft = {
  id:string;
  enabled:boolean;
  repository:string;
  labels:string[];
  match:NonNullable<TicketRule["match"]>;
  mode:TicketRule["mode"];
  paths:string;
  destination?:Destination;
  worker?:WorkerPreview;
};

export const ruleActions = [
  {mode:"worker", icon:"square-terminal", title:"Start a worker", hint:"Keep changes local for review."},
  {mode:"pr", icon:"git-pull-request", title:"Open a pull request", hint:"Ask the worker to push its branch. You merge."},
  {mode:"merge", icon:"git-merge", title:"Merge after checks", hint:"Allow Lola to merge changes to selected files."},
] as const;

export function ruleAction(mode:TicketRule["mode"]) {
  return ruleActions.find(action=>action.mode===mode)!;
}

export function ruleFilter(rule:Pick<TicketRule,"labels"|"match">) {
  return rule.match==="project" ? "All eligible tickets" : rule.labels.join(rule.match==="any" ? " or " : " + ") || "Choose labels";
}

export function ruleDraft(saved?:TicketRule, project=""):RuleDraft {
  return {
    id:saved?.id ?? crypto.randomUUID(), enabled:!!saved?.enabled,
    repository:saved?.destination.repository ?? project,
    labels:[...(saved?.labels ?? [])], match:saved?.match ?? "all", mode:saved?.mode ?? "worker",
    paths:saved?.files?.join("\n") ?? "",
    destination:saved?.destination.token ? saved.destination : undefined,
  };
}

export function serializeRule(r:RuleDraft):TicketRule {
  return {
    id:r.id, enabled:r.enabled, mode:r.mode, match:r.match,
    destination:r.destination ?? {repository:r.repository,token:"",project:"",team:""},
    labels:r.match==="project" ? [] : [...r.labels],
    files:r.mode==="merge" ? r.paths.split("\n").map(p=>p.trim()).filter(Boolean) : undefined,
  };
}

export function ruleIssue(r:RuleDraft, rules:RuleDraft[], scoped:ProjectInfo[]) {
  const project=scoped.find(p=>p.name===r.repository && isWorkerProject(p));
  if (!r.repository || r.enabled && !project) return "Choose a repository this manager can access.";
  if (r.enabled && r.mode!=="worker" && !project?.repo) return "Connect a GitHub repository to publish pull requests.";
  if (r.match==="project" && r.mode!=="worker") return "Select labels for pull requests.";
  if (r.match!=="project" && (!r.labels.length || r.labels.length>20 || r.labels.some(l=>!l.trim() || l.length>80))) return "Choose 1–20 ticket labels.";
  const { files }=serializeRule(r);
  if (files && (!files.length || files.length>32 || new Set(files).size!==files.length || files.some(p=>
    !/^[a-zA-Z0-9_@+][-A-Za-z0-9_.@+/]{0,255}$/.test(p) || p.includes("/.") || p.includes("//") || p.endsWith("/")))) {
    return "Use 1–32 distinct file paths, without hidden files, folders or wildcards.";
  }
  if (r.enabled && rules.some(other=>other!==r && other.enabled && other.repository===r.repository &&
      (r.match==="project" || other.match==="project" ||
        (r.match===other.match || r.labels.length===1) && r.labels.length===other.labels.length && r.labels.every(l=>other.labels.includes(l))))) {
    return "Another enabled rule uses this filter. Choose different labels or turn one off.";
  }
  return "";
}

export function verifyRuleWorker(r:RuleDraft, raw:string) {
  const worker=checkedWorker(raw,r.repository,r.mode);
  const old=r.destination, next=worker.destination;
  if (old && (old.token!==next.token || old.agent!==next.agent || old.branch!==next.branch || old.repository!==next.repository)) {
    throw new Error("Worker settings changed. Check this project again before saving.");
  }
  return worker;
}

// Preview uses the same exact, case-sensitive label semantics as local ticket
// filtering. The daemon checks the match and revision again before granting it.
export function matchesRule(r:Pick<RuleDraft,"match"|"labels"|"repository">, t:Pick<WorkTicket,"projects"|"labels">) {
  if (t.projects.length!==1 || t.projects[0]!==r.repository) return false;
  if (r.match==="project") return true;
  return !!r.labels.length && (r.match==="any" ? r.labels.some(l=>t.labels.includes(l)) : r.labels.every(l=>t.labels.includes(l)));
}

export function configuredRules(manager:WorkManager|undefined, t:Pick<WorkTicket,"projects"|"labels"|"agent">) {
  return manager?.ticketRules?.filter(r=>r.enabled && matchesRule({
    labels:r.labels,match:r.match ?? "all",repository:r.destination.repository,
  },t)) ?? [];
}

export function ruleHint(manager:WorkManager|undefined, t:Pick<WorkTicket,"projects"|"labels"|"agent">) {
  const match=configuredRules(manager,t);
  if (!match.length) return "";
  if (match.length>1) return "Multiple rules match. This ticket will wait for review.";
  const rule=match[0];
  if (t.agent && rule.destination.agent!==t.agent) return "Worker differs from the rule. Start this ticket manually.";
  const action=rule.mode==="merge" ? "start work and merge after checks" : rule.mode==="pr" ? "start work and open a PR" : "start a local worker";
  return (manager?.paused ? "When resumed, this manager" : "This manager")+" can "+action+" automatically.";
}

export function ruleCandidates(manager:string|undefined, tickets:WorkTicket[]) {
  const parents=new Set(tickets.map(t=>t.parent));
  return tickets.filter(t=>t.manager===manager && t.state==="draft" && !t.manualOnly && !t.delivery && !t.parent && !t.comparison && !t.link &&
    !t.sessions.length && !t.after.length && !t.attempts && t.limit>0 && t.projects.length===1 && t.brief?.trim() && t.criteria?.trim() && !parents.has(t.id));
}

export function ruleMatches(rules:RuleDraft[], tickets:WorkTicket[]) {
  return tickets.flatMap(t=>{
    const matched=rules.filter(r=>r.enabled && matchesRule(r,t));
    if (matched.length!==1 || t.agent && t.agent!==matched[0].destination?.agent) return [];
    return [{ticket:t,rule:matched[0]}];
  });
}
