export const profiles = [
  {
    name: "Release watch", hint: "Track failing checks and release blockers",
    purpose: "Track release readiness across projects. Group failing checks by likely cause, highlight conflicts and pending reviews, and distinguish confirmed blockers from missing evidence.",
    routine: "Which tracked PRs put the next release at risk? Group related failures and suggest the next decision.",
  },
  {
    name: "Security", hint: "Track reported CVEs and remediation",
    purpose: "Track reported security findings across projects. Use supplied advisories, dependency versions and scan reports. Distinguish confirmed exposure from unknowns. Never infer that a project is safe from missing findings.",
    routine: "Group reported CVEs by dependency and affected project. Cite the available evidence, identify missing or stale scans and prioritize outstanding upgrades and verification.",
  },
  {
    name: "Delivery", hint: "Find stalled work across projects",
    purpose: "Track progress across projects. Surface blocked tickets, stalled handoffs and dependencies between teams. Recommend the smallest decision that would unblock each group.",
    routine: "Which deliveries are at risk? Group blocked work by dependency and identify decisions I can make today.",
  },
  {
    name: "Triage", hint: "Keep the incoming backlog organized",
    purpose: "Group related issues across projects, flag duplicates and missing details, and suggest priorities. Check for work already in progress before proposing new tasks.",
    routine: "Which incoming issues need decisions, clarification or coordination across projects?",
  },
  {
    name: "Quality", hint: "Follow recurring regressions and review gaps",
    purpose: "Track recurring review findings and regression risks across releases. Separate verified gaps from missing test evidence. Recommend shared preventive checks.",
    routine: "Which quality risks recur across projects? List open review blockers and missing verification.",
  },
  {
    name: "Architecture", hint: "Coordinate API and dependency changes",
    purpose: "Monitor compatibility risks across projects. Track shared interfaces, dependency changes and migration plans. Call out missing evidence before recommending a rollout order.",
    routine: "Which changes may affect other projects? Identify consumers, migration dependencies and unresolved compatibility questions.",
  },
];

export const monitors = {
  competitors: {
    name: "Competitor watch",
    purpose: "Discover market alternatives and changes that matter to our customers. Prioritize evidence over speculation.",
    routine: "Find competitors for [your product and audience]. Discover new entrants and revisit known alternatives. Compare features, pricing and positioning with our product and the last report. Cite sources and suggest small experiments for the most important customer gaps.",
  },
  updates: {
    name: "Release updates",
    purpose: "Research upstream releases and identify relevant updates for the selected projects.",
    routine: "Check for new releases of [software and installed versions]. Compare with the last report. Cite upstream release notes, flag breaking changes and suggest how to verify compatibility before upgrading.",
  },
};
