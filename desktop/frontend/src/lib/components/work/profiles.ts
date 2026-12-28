export const profiles = [
  {
    name: "Release watch", hint: "Track failing checks and release blockers", suggestion: "Watch sessions and choose CI failures only.",
    purpose: "Track release readiness across projects. Group failing checks by likely cause, highlight conflicts and pending reviews, and distinguish confirmed blockers from missing evidence.",
    routine: "Which tracked PRs put the next release at risk? Group related failures and suggest the next decision.",
  },
  {
    name: "Security", hint: "Track reported CVEs and remediation", suggestion: "Enable Dependabot under Reports to include open GitHub alerts. Choose a weekday schedule for recurring reviews.",
    purpose: "Track reported security findings across projects. Use supplied advisories, dependency versions and scan reports. Distinguish confirmed exposure from unknowns. Never infer that a project is safe from missing findings.",
    routine: "Group reported CVEs by dependency and affected project. Cite the available evidence, identify missing or stale scans and prioritize outstanding upgrades and verification.",
  },
  {
    name: "Delivery", hint: "Find stalled work across projects", suggestion: "Schedule a weekday morning review.",
    purpose: "Track progress across projects. Surface blocked tickets, stalled handoffs and dependencies between teams. Recommend the smallest decision that would unblock each group.",
    routine: "Which deliveries are at risk? Group blocked work by dependency and identify decisions I can make today.",
  },
  {
    name: "Triage", hint: "Keep the incoming backlog organized", suggestion: "Enable planning for incoming Linear issues after routing projects.",
    purpose: "Group related issues across projects, flag duplicates and missing details, and suggest priorities. Check for work already in progress before proposing new tasks.",
    routine: "Which incoming issues need decisions, clarification or coordination across projects?",
  },
  {
    name: "Quality", hint: "Follow recurring regressions and review gaps", suggestion: "Schedule a daily review.",
    purpose: "Track recurring review findings and regression risks across releases. Separate verified gaps from missing test evidence. Recommend shared preventive checks.",
    routine: "Which quality risks recur across projects? List open review blockers and missing verification.",
  },
  {
    name: "Architecture", hint: "Coordinate API and dependency changes", suggestion: "Schedule a weekly interval or run on demand.",
    purpose: "Monitor compatibility risks across projects. Track shared interfaces, dependency changes and migration plans. Call out missing evidence before recommending a rollout order.",
    routine: "Which changes may affect other projects? Identify consumers, migration dependencies and unresolved compatibility questions.",
  },
];
