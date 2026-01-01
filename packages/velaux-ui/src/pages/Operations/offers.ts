import type { UIParam } from '@velaux/data';

import type { Failure } from '../../utils/polling';
import type { Offer, OfferedApproval, OfferedCluster, OfferedStep, RunCheck, RunRequest } from './types';

// Choice is one Operation on one target, in each environment it may be run in.
export type Choice = { name: string; component?: string; type?: string; offers: Offer[] };

// choicesOf are what may be run on a component, or on the whole application where none is named.
export function choicesOf(offers: Offer[], component?: string): Choice[] {
  const by = new Map<string, Choice>();
  offers.forEach((o) => {
    const target = o.targets.find((t) => (t.component || undefined) === component);
    if (!target) {
      return;
    }
    const known = by.get(o.name);
    if (known) {
      known.offers.push(o);
    } else {
      by.set(o.name, { name: o.name, component, type: target.type, offers: [o] });
    }
  });
  return Array.from(by.values()).sort((a, b) => a.name.localeCompare(b.name));
}

// groupsOf are the choices query matches: the whole application's, then each component's.
export function groupsOf(offers: Offer[], query = ''): Array<{ component?: string; type?: string; choices: Choice[] }> {
  const components = Array.from(new Set(offers.flatMap((o) => o.targets.map((t) => t.component || ''))));
  const words = query.trim().toLowerCase();
  return components
    .sort()
    .map((name) => {
      const component = name || undefined;
      const choices = choicesOf(offers, component).filter((c) =>
        `${c.name} ${c.offers[0].description || ''} ${component || ''}`.toLowerCase().includes(words)
      );
      return { component, type: choices[0]?.type, choices };
    })
    .filter((g) => g.choices.length > 0);
}

// approvers is how many people a run waits for. Where rules decide, it is the most they may ask for.
export function approvers(a?: OfferedApproval): { people: number; perhaps: boolean } | undefined {
  if (!a) {
    return undefined;
  }
  const rules = a.rules || [];
  const people = Math.max(a.count ?? (rules.length ? 0 : 1), ...rules.map((r) => r.count ?? 1));
  return { people, perhaps: rules.length > 0 };
}

// howLong is a Go duration without the parts that are nothing: 24h for 24h0m0s.
export const howLong = (duration: string) => duration.replace(/([hm])0s$/, '$1').replace(/h0m$/, 'h');

export const titleOf = (s: OfferedStep) => s.alias || s.name;

// PlanRow is a line of what a run does: a step, or the approval it waits for before the next.
export type PlanRow = { gate: true } | { gate?: false; step: OfferedStep; under?: string; after: string[] };

// planOf are the steps in order, a group's under it, with the approval before the step it is for. Steps that run in parallel
// have the titles of those they come after.
export function planOf(steps: OfferedStep[], approval?: OfferedApproval, parallel = false): PlanRow[] {
  const all = steps.flatMap((s) => [s, ...(s.steps || [])]);
  const after = (s: OfferedStep, together?: boolean) =>
    ((together && s.dependsOn) || []).map((name) => {
      const before = all.find((one) => one.name === name);
      return before ? titleOf(before) : name;
    });
  const rows = steps.flatMap<PlanRow>((step) => [
    { step, after: after(step, parallel) },
    ...(step.steps || []).map((sub) => ({ step: sub, under: step.name, after: after(sub, step.parallel) })),
  ]);
  if (approval) {
    const at = rows.findIndex((r) => !r.gate && r.step.name === approval.before);
    rows.splice(Math.max(at, 0), 0, { gate: true });
  }
  return rows;
}

// irreversible are the steps that can't be undone.
export const irreversible = (steps: OfferedStep[]): OfferedStep[] =>
  steps.flatMap((s) => (s.steps?.length ? s.steps : [s])).filter((s) => s.impact === 'Irreversible');

// labelChoices are the labels a cluster may be chosen by, each as key=value. They are only those KubeVela shows, so a
// cluster is only ever chosen for a label it has.
export const labelChoices = (clusters: OfferedCluster[]): string[] =>
  Array.from(new Set(clusters.flatMap((c) => Object.entries(c.labels || {}).map(([k, v]) => `${k}=${v}`)))).sort();

// clustersWith are the clusters that have the picked labels: one of the values picked for each key.
export function clustersWith(clusters: OfferedCluster[], picked: string[]): string[] {
  const values = new Map<string, string[]>();
  picked.forEach((l) => {
    const at = l.indexOf('=');
    values.set(l.slice(0, at), [...(values.get(l.slice(0, at)) || []), l.slice(at + 1)]);
  });
  return clusters
    .filter((c) => Array.from(values).every(([k, vs]) => c.labels?.[k] !== undefined && vs.includes(c.labels[k])))
    .map((c) => c.name);
}

// Keeping is how long the record of a run is kept.
export const keeping: Array<{ label: string; seconds?: number }> = [
  { label: "The Hub's Default" },
  { label: '1 Day', seconds: 24 * 3600 },
  { label: '7 Days', seconds: 7 * 24 * 3600 },
  { label: '30 Days', seconds: 30 * 24 * 3600 },
  { label: 'Always', seconds: 0 },
];

// Filled is the form as it is filled in.
export type Filled = {
  env: string;
  // clusters are those ticked, or nothing until somebody changes them.
  clusters?: string[];
  parameters: Record<string, unknown>;
  // keep is one of keeping, by its label.
  keep: string;
  deleteFailed: boolean;
};

// defaultsOf are the values a form opens with.
export function defaultsOf(uiSchema: UIParam[] = []): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  uiSchema.forEach((p) => {
    if (p.validate?.defaultValue !== undefined && p.validate.defaultValue !== null) {
      out[p.jsonKey] = p.validate.defaultValue;
    }
  });
  return out;
}

// unfilled is whether a parameter that is needed has no value yet.
export const unfilled = (uiSchema: UIParam[] = [], parameters: Record<string, unknown>) =>
  uiSchema.some((p) => p.validate?.required && [undefined, null, ''].includes(parameters[p.jsonKey] as any));

// requestOf is the run the form asks for.
export function requestOf(choice: Pick<Choice, 'name' | 'component'>, filled: Filled): RunRequest {
  const parameters = Object.fromEntries(
    Object.entries(filled.parameters).filter(([, v]) => v !== undefined && v !== null)
  );
  return {
    env: filled.env,
    template: choice.name,
    component: choice.component,
    clusters: filled.clusters?.length ? filled.clusters : undefined,
    parameters: Object.keys(parameters).length ? parameters : undefined,
    ttlSeconds: keeping.find((k) => k.label === filled.keep)?.seconds,
    deleteFailed: filled.deleteFailed || undefined,
  };
}

// clustersShown are the clusters to choose from: those the target is known to be in, and any KubeVela would run in.
export const clustersShown = (known: OfferedCluster[], check?: RunCheck): OfferedCluster[] => [
  ...known,
  ...(check?.clusters || []).filter((c) => !known.some((k) => k.name === c)).map((name) => ({ name })),
];

// ticked are the clusters shown as chosen: until somebody changes them, those KubeVela would run in.
export const ticked = (filled: Filled, known: OfferedCluster[], check?: RunCheck): string[] =>
  filled.clusters || check?.clusters || known.map((c) => c.name);

const sameTarget = /^this Operation will wait for (.+), which has the same target$/;

// aheadIn are the Operations a warning says the run will wait for, if that is what it says.
export const aheadIn = (warning: string): string[] | undefined => sameTarget.exec(warning)?.[1].split(', ');

const approvalWait = /^this Operation (will|may) wait before /;

// toldOf are the warnings the form doesn't say already: the plan shows the template's own approval.
export const toldOf = (warnings: string[] = [], approval?: OfferedApproval): string[] =>
  warnings.filter((w) => !approval || !approvalWait.test(w));

// account is a ServiceAccount as <namespace>/<name>, and anybody else as they are.
export const account = (user: string) => user.replace(/^system:serviceaccount:([^:]+):(.+)$/, '$1/$2');

// unsaid is why running it was refused, unless the check says the same already.
export const unsaid = (failure?: Failure, check?: RunCheck) =>
  failure?.message && failure.message === check?.refused ? undefined : failure;

// mayRun is whether there is any use in asking KubeVela for the run. One with every cluster unticked isn't asked for:
// KubeVela would take it to mean all of them.
export const mayRun = (filled: Filled, check?: RunCheck) =>
  filled.clusters?.length !== 0 && (!check?.refused || !!check.onlyParameters);
