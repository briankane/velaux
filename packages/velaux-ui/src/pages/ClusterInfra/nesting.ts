// Which rollouts a rollout started, by what KubeVela records on both: status.children on the one that starts others, and
// status.parent on each it started. The type of a step says nothing about it.

import { withLoops } from '../../components/PipelineGraph/loop';
import type { StepStatus, TemplateStep } from '../Operations/types';
import { drawnStep, specOf } from '../Operations/model';
import type { WorkflowStepStatus } from '@velaux/data';
import type { BlueprintRef, Rollout, RolloutChild, RolloutPhase } from './types';

export const parentOf = (r: Rollout) => r.status.parent;
export const childrenOf = (r: Rollout): RolloutChild[] => r.status.children || [];

// targetsOf are the blueprints a rollout of others is for, with the versions settled as it started. A rollout need not say.
export const targetsOf = (r: Rollout): BlueprintRef[] => r.status.targetBlueprints || r.spec.targetBlueprints || [];

// toCome are those of them that no step has started a rollout of.
export const toCome = (r: Rollout) => targetsOf(r).filter((b) => !childrenOf(r).some((c) => c.blueprint === b.name));

// rolloutOf is a child in full, with its steps and clusters.
export const rolloutOf = (r: Rollout, c: RolloutChild) => r.childRollouts?.find((x) => x.metadata.name === c.name);

// childAt is the child that a step of the graph stands for, or is in.
export const childAt = (r: Rollout, id = '') =>
  childrenOf(r).find((c) => c.name === id) || childrenOf(r).find((c) => id.startsWith(`${c.name}/`));

type Step = WorkflowStepStatus & { written?: unknown };

const stepPhase = (p?: RolloutPhase): StepStatus['phase'] =>
  p &&
  ({ Succeeded: 'succeeded', Failed: 'failed', RolledBack: 'failed', Pending: 'pending' }[p as string] || 'running');

// inside draws a child in place of step: its own steps, where they are known.
const inside = (r: Rollout, c: RolloutChild, step: Partial<Step>): Step => {
  const child = rolloutOf(r, c);
  const steps = child ? nested(child) : [];
  return {
    ...step,
    id: c.name,
    ...(steps.length && {
      type: 'step-group',
      subSteps: steps.map((s) => ({ ...s, id: `${c.name}/${s.id}` })),
      written: { name: step.name, mode: 'StepByStep', subSteps: nestedSpec(child!) },
    }),
  } as Step;
};

const withChildren = (r: Rollout, s: Step): Step => {
  const step = { ...s, subSteps: s.subSteps?.map((x) => withChildren(r, x)) };
  const started = s.loop ? [] : childrenOf(r).filter((c) => c.step === s.name);
  if (started.length < 2) {
    return started.length ? inside(r, started[0], step) : step;
  }
  const subSteps = started.map((c) =>
    inside(r, c, {
      name: c.name,
      type: c.blueprint,
      phase: stepPhase(c.phase) as Step['phase'],
      firstExecuteTime: c.startTime,
      lastExecuteTime: c.completionTime,
    })
  );
  return { ...step, type: 'step-group', subSteps, written: { name: s.name, mode: 'DAG', subSteps: [] } };
};

// nested is a rollout's steps as the workflow graph draws them: one that started a rollout is a group of that one's steps,
// and one that started several a group of those. Children are told apart by the id, which is the child's name, or begins
// with it for a step inside, since one step may start several and two may name their steps alike.
export function nested(r: Rollout): Step[] {
  const ran = withLoops(r.status.workflow?.steps || [], r.loops);
  return (r.status.steps || []).map((x) =>
    withChildren(
      r,
      drawnStep(
        x,
        ran.find((s) => s.name === x.name)
      )
    )
  );
}

// nestedSpec is the same steps as they are written, which the graph's lines come from.
export const nestedSpec = (r: Rollout) => specOf(r.status.steps || []);

const all = <T extends { subSteps?: T[] }>(steps: T[]): T[] => steps.flatMap((s) => [s, ...all(s.subSteps || [])]);

// passedOver are the steps of a rollout with targets that are over, started nothing, and say why.
export const passedOver = (r: Rollout): StepStatus[] =>
  targetsOf(r).length
    ? all(r.status.workflow?.steps || []).filter(
        (s) =>
          ['succeeded', 'skipped'].includes(s.phase || '') &&
          s.message &&
          !s.subSteps?.length &&
          !childrenOf(r).some((c) => c.step === s.name)
      )
    : [];

// writtenStep is the step behind name as it was written, which for a pass of a loop is the loop's.
export const writtenStep = (r: Rollout, name: string): TemplateStep | undefined => {
  const steps = all(r.status.steps || []);
  return (
    steps.find((s) => s.name === name) || steps.filter((s) => s.forEach).find((s) => name.startsWith(`${s.name}-`))
  );
};
