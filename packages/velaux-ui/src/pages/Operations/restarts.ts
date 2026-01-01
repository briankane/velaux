import { isOver, itemsOf, stepsOf, stepTitle, templateOf, templateSteps, titleAt } from './model';
import type { ActionRequest, Operation, OperationCause, OperationWorkflow } from './types';

export type Scope = 'failed' | 'step' | 'only' | 'all';

// Choice is what somebody has picked in the restart dialog.
export interface Choice {
  scope: Scope;
  // cluster is the only one to restart, or empty for all of them.
  cluster: string;
  step: string;
  // part is the loop's pass or the group's step to restart from, or empty for the whole of step.
  part: string;
  refresh: boolean;
  // sure is whether they agreed to run again what KubeVela warns of.
  sure: boolean;
}

export interface Option {
  value: string;
  label: string;
}

// requestOf is what c asks KubeVela for.
export function requestOf(c: Choice): ActionRequest {
  const named = c.scope === 'step' || c.scope === 'only';
  return {
    ...(c.cluster && { cluster: c.cluster }),
    ...(named && { step: c.part || c.step }),
    ...(c.scope === 'only' && { only: true }),
    ...(c.scope === 'failed' && { failedOnly: true }),
    ...(c.refresh && { refreshInputs: true }),
    ...(c.sure && { force: true }),
  };
}

const workflowsIn = (op: Operation, cluster: string): OperationWorkflow[] =>
  (op.status.workflows || []).filter((w) => !cluster || w.cluster === cluster);

export const failedChildren = (op: Operation) =>
  !!op.status.workflows?.some((w) => w.children?.some((c) => c.phase === 'Failed'));

// firstChoice is the least that is likely to put op right.
export function firstChoice(op: Operation): Choice {
  const workflows = op.status.workflows || [];
  const failed = workflows.filter((w) => w.status === 'failed');
  const step = failed[0]?.steps.find((s) => s.phase === 'failed');
  return {
    scope: failedChildren(op) ? 'failed' : step ? 'step' : 'all',
    cluster: failed.length === 1 && clusterChoices(op).length > 0 ? failed[0].cluster : '',
    step: step?.name || workflows[0]?.steps[0]?.name || '',
    part: step?.subSteps?.find((s) => s.phase === 'failed')?.name || '',
    refresh: false,
    sure: false,
  };
}

// needsApproval is whether a restart may have to be approved again. status.approval also records who restarted a run that
// needs none.
export const needsApproval = (op: Operation) => !!op.status.template?.spec.approval || !!op.status.approval?.needed;

// clusterChoices are the clusters op may be restarted in one at a time: KubeVela takes that only once the run is over.
export const clusterChoices = (op: Operation): string[] =>
  op.spec.clusters.length > 1 && isOver(op) ? workflowsIn(op, '').map((w) => w.cluster) : [];

// stepsToRestart are the steps reached in cluster, or in any.
export function stepsToRestart(op: Operation, cluster: string): Option[] {
  const reached = new Set(workflowsIn(op, cluster).flatMap((w) => w.steps.map((s) => s.name)));
  return templateSteps(op)
    .filter((s) => reached.has(s.name))
    .map((s) => ({ value: s.name, label: stepTitle(op, s.name) }));
}

const noted = (label: string, phase?: string) =>
  phase === 'failed' || phase === 'skipped' ? `${label}, ${phase}` : label;

// partsOf are the parts of step that may be restarted by themselves, for a loop or a group.
export function partsOf(
  op: Operation,
  cluster: string,
  step: string
): { label: string; every: string; parts: Option[] } | undefined {
  const template = templateSteps(op).find((s) => s.name === step);
  if (!template?.forEach && !template?.subSteps?.length) {
    return undefined;
  }
  const parts = new Map<string, string>();
  const add = (name: string, label: string) => !parts.has(name) && parts.set(name, label);
  workflowsIn(op, cluster).forEach((w) => {
    const reached = new Set(w.steps.find((s) => s.name === step)?.subSteps?.map((s) => s.name));
    const now = stepsOf(op, w).find((s) => s.name === step);
    if (!now) {
      return;
    }
    if (!template.forEach) {
      now.subSteps?.forEach((s) => reached.has(s.name) && add(s.name, noted(s.alias || s.name, s.phase)));
      return;
    }
    itemsOf(now, template).forEach((item) =>
      item.passes.forEach((p) => {
        if (reached.has(p.name)) {
          const of = template.subSteps ? templateOf(op, w, p.name) : undefined;
          add(
            p.name,
            noted(`${item.label} (item ${item.index})${of ? `: ${of.meta?.alias || of.name}` : ''}`, p.phase)
          );
        }
      })
    );
  });
  return {
    label: template.forEach ? 'Item' : 'Step in the Group',
    every: template.forEach ? 'Every Item' : 'All of Them',
    parts: Array.from(parts).map(([value, label]) => ({ value, label })),
  };
}

// Obstacles are what is in the way of a restart: the clusters it has succeeded in, the steps nothing says are safe to run
// twice, and why a step can't run alone.
export interface Obstacles {
  done: string[];
  unsafe: string[];
  alone: string[];
}

// obstaclesOf is what KubeVela's causes come to, or nothing where it gives none or one that isn't known here: its sentence
// has it all then.
export function obstaclesOf(op: Operation, causes: OperationCause[] = []): Obstacles | undefined {
  const out: Obstacles = { done: [], unsafe: [], alone: [] };
  const unsafe = new Map<string, string[]>();
  for (const { type, cluster = '', step, message = '' } of causes) {
    const title = step && titleAt(op, { cluster, step });
    if (type === 'OperationSucceeded') {
      out.done.push(cluster);
    } else if (type === 'OperationStepNotRepeatable' && title) {
      unsafe.set(title, [...(unsafe.get(title) || []), cluster]);
    } else if (type === 'OperationStepNotAlone') {
      // KubeVela begins it with the step's name.
      out.alone.push(title && message.startsWith(`${step} `) ? title + message.slice(step.length) : sentence(message));
    } else {
      return undefined;
    }
  }
  unsafe.forEach((clusters, title) =>
    out.unsafe.push(clusters.length < op.spec.clusters.length ? `${title} (${clusters.join(', ')})` : title)
  );
  return causes.length ? out : undefined;
}

export const sentence = (words: string) => words.charAt(0).toUpperCase() + words.slice(1);

// messageOf is KubeVela's word on op as a sentence. One that begins with the name of what it runs on keeps that as it is.
export function messageOf(op: Operation): string {
  const { target } = op.spec;
  const message = op.status.message || '';
  return [target?.name, target?.application].some((n) => n && message.startsWith(`${n} `))
    ? message
    : sentence(message);
}

// clusterMessage is KubeVela's word on one cluster's run, empty where the Operation's own message already says it.
export const clusterMessage = (op: Operation, w: OperationWorkflow): string =>
  w.message && !op.status.message?.includes(w.message) ? sentence(w.message) : '';
