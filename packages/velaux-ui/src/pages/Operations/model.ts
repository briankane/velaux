import moment from 'moment';

import type { WorkflowStepStatus } from '@velaux/data';

import { groupMode, stepEdges } from '../../components/PipelineGraph/dependencies';
import { loopLanes, withLoops } from '../../components/PipelineGraph/loop';
import type { Lane } from '../../components/PipelineGraph/loop';
import { stepStatus } from '../../components/PipelineGraph/status';
import type { Tone } from '../../components/StatusBadge';
import { placeOf } from './place';
import { noEnvironment } from './types';
import type {
  Impact,
  Loop,
  Operation,
  OperationPhase,
  OperationWorkflow,
  Point,
  StepMode,
  StepRef,
  StepStatus,
  TemplateStep,
} from './types';

// cutOff are the steps KubeVela stopped during, so nobody knows whether they finished. While the run goes on, those it has
// started are only running.
export const cutOff = (op: Operation): StepRef[] => (op.status.phase === 'Suspended' && op.status.starting) || [];

// state is how an Operation stands in the words the screens use: its phase, or what a held one waits for.
export function state(op: Operation): { tone: Tone; label: string } {
  const s = op.status;
  switch (s.phase) {
    case 'Suspended':
      if (cutOff(op).length) {
        return { tone: 'failed', label: 'Needs Checking' };
      }
      if (s.startsAt) {
        return { tone: 'suspended', label: 'Starting Soon' };
      }
      if (s.approval?.waitingFor?.length) {
        return { tone: 'suspended', label: 'Waiting for Approval' };
      }
      if (!begun(op)) {
        return { tone: 'suspended', label: 'Ready to Start' };
      }
      return { tone: 'suspended', label: 'Suspended' };
    case 'Pending':
      return { tone: 'neutral', label: 'Pending' };
    default:
      return { tone: phaseTone(s.phase), label: s.phase || 'Pending' };
  }
}

export function phaseTone(phase?: OperationPhase): Tone {
  switch (phase) {
    case 'Succeeded':
      return 'healthy';
    case 'Failed':
      return 'failed';
    case 'Running':
      return 'progressing';
    case 'Suspended':
      return 'suspended';
    default:
      return 'neutral';
  }
}

export const impactTone = (i?: Impact): Tone =>
  i === 'Irreversible' ? 'failed' : i === 'Disruptive' ? 'suspended' : 'healthy';

const ranks: Impact[] = ['Safe', 'Disruptive', 'Irreversible'];

// worstImpact is the strongest impact of steps; a step that names none is Safe.
export const worstImpact = (steps: TemplateStep[]): Impact =>
  steps.reduce<Impact>((worst, s) => {
    const i = s.meta?.impact || 'Safe';
    return ranks.indexOf(i) > ranks.indexOf(worst) ? i : worst;
  }, 'Safe');

export const templateSteps = (op: Operation) => op.status.template?.spec.workflow.steps || [];

export const stepTitle = (op: Operation, name: string) =>
  templateSteps(op).find((s) => s.name === name)?.meta?.alias || name;

export const workflowMode = (op: Operation): StepMode => op.status.template?.spec.workflow.mode?.steps || 'StepByStep';

// subStepMode is how a group's steps run: as the group says, else as the workflow does.
export const subStepMode = (op: Operation, group?: TemplateStep): StepMode =>
  groupMode(group?.mode, undefined, op.status.template?.spec.workflow.mode?.subSteps);

// specOf is steps as PipelineGraph and its loops read them.
export const specOf = (steps: TemplateStep[]): any[] =>
  steps.map((s) => ({ ...s, alias: s.meta?.alias, subSteps: s.subSteps && specOf(s.subSteps) }));

// drawnStep is a step as it was written, with what came of it.
export const drawnStep = (step: TemplateStep, status?: StepStatus & { loop?: Loop }): WorkflowStepStatus =>
  ({
    ...status,
    id: step.name,
    name: step.name,
    alias: step.meta?.alias,
    type: step.type,
    loop: step.forEach && { mode: step.forEach.mode || 'StepByStep', ...status?.loop },
    subSteps: step.forEach
      ? (status?.subSteps || []).map((p) => ({ ...p, id: p.name }))
      : step.subSteps?.map((sub) =>
          drawnStep(
            sub,
            status?.subSteps?.find((s) => s.name === sub.name)
          )
        ),
  } as WorkflowStepStatus);

// stepsOf are a cluster's steps as the template has them, with what came of those the run has reached.
export const stepsOf = (op: Operation, w: OperationWorkflow): WorkflowStepStatus[] => {
  const steps = withLoops(w.steps, op.loops?.[w.cluster]);
  return templateSteps(op).map((step) =>
    drawnStep(
      step,
      steps.find((s) => s.name === step.name)
    )
  );
};

export type Item = Lane<WorkflowStepStatus>;

export const itemsOf = (step: WorkflowStepStatus, template?: TemplateStep): Item[] =>
  loopLanes(step, template && specOf([template])[0]) as Item[];

const longest = <T extends { name: string }>(steps: T[]) =>
  steps.reduce<T | undefined>((best, s) => (!best || s.name.length > best.name.length ? s : best), undefined);

// templateOf is the template's step behind name, whether that is a step, a group's sub-step or a loop's pass. Passes are
// named <loop>-<item>[-<sub-step>], and one loop's name may begin another's, so the loop that has run the pass is
// preferred, then the longer name.
export function templateOf(op: Operation, w: OperationWorkflow, name: string): TemplateStep | undefined {
  const steps = templateSteps(op);
  const own = steps.concat(...steps.map((s) => (s.forEach ? [] : s.subSteps || []))).find((s) => s.name === name);
  if (own) {
    return own;
  }
  const ran = w.steps.find((s) => s.subSteps?.some((p) => p.name === name))?.name;
  const loop =
    steps.find((s) => s.forEach && s.name === ran) ||
    longest(steps.filter((s) => s.forEach && name.startsWith(`${s.name}-`)));
  return loop?.subSteps ? longest(loop.subSteps.filter((s) => name.endsWith(`-${s.name}`))) : loop;
}

// stepNamed is a step of a cluster, a group's sub-step or a loop's pass, as it stands now.
export function stepNamed(op: Operation, w: OperationWorkflow, name: string): WorkflowStepStatus | undefined {
  const within = (s: WorkflowStepStatus) =>
    s.loop
      ? itemsOf(
          s,
          templateSteps(op).find((t) => t.name === s.name)
        ).flatMap((i) => i.passes)
      : ((s.subSteps || []) as WorkflowStepStatus[]);
  return stepsOf(op, w)
    .flatMap((s) => [s, ...within(s)])
    .find((s) => s.name === name);
}

const over = (s: { phase?: string }) => ['succeeded', 'skipped', 'failed'].includes(s.phase || '');

// waitingOn names what each step not yet started waits for. Steps in order wait for the one before, which needs no saying.
export function waitingOn(
  steps: WorkflowStepStatus[],
  template: TemplateStep[],
  mode: StepMode
): Map<string, string[]> {
  const waits = new Map<string, string[]>();
  if (mode !== 'DAG') {
    return waits;
  }
  const byName = new Map(steps.map((s) => [s.name, s]));
  stepEdges(steps, template, mode).forEach(({ from, to }) => {
    const before = byName.get(from);
    const step = byName.get(to);
    if (before && step && !over(before) && (!step.phase || step.phase === 'pending')) {
      waits.set(to, [...(waits.get(to) || []), before.alias || before.name]);
    }
  });
  return waits;
}

// titleAt is the title of a step in a cluster. A loop's pass keeps its own name, which says which item it is for.
export function titleAt(op: Operation, ref: StepRef): string {
  const w = op.status.workflows?.find((one) => one.cluster === ref.cluster);
  const loop = w?.steps.find((s) => s.subSteps?.some((p) => p.name === ref.step));
  const step =
    (w && templateOf(op, w, ref.step)) ||
    templateSteps(op)
      .flatMap((s) => s.subSteps || [])
      .find((s) => s.name === ref.step);
  return loop && step?.name !== ref.step ? ref.step : step?.meta?.alias || ref.step;
}

// attemptTitle is the step an action was for: a loop's pass by its item, and its step where the loop has several.
export function attemptTitle(op: Operation, name: string): string {
  for (const w of op.status.workflows || []) {
    for (const loop of stepsOf(op, w).filter((s) => s.loop)) {
      const template = templateSteps(op).find((s) => s.name === loop.name);
      const item = itemsOf(loop, template).find((i) => i.passes.some((p) => p.name === name));
      if (item) {
        const sub = template?.subSteps && templateOf(op, w, name);
        return `${loop.alias || loop.name}: ${item.label}${sub ? `, ${sub.meta?.alias || sub.name}` : ''}`;
      }
    }
  }
  const step = templateSteps(op)
    .flatMap((s) => [s, ...(s.subSteps || [])])
    .find((s) => s.name === name);
  return step?.meta?.alias || name;
}

export type ItemState = 'failed' | 'running' | 'waiting' | 'skipped' | 'succeeded';

// itemState is how an item's passes stand as one. A step its condition left out does not keep an item from succeeding.
export function itemState(item: Item): ItemState {
  const phases = item.passes.map((p) => p.phase || 'pending');
  if (phases.includes('failed')) {
    return 'failed';
  }
  if (phases.every((p) => p === 'skipped')) {
    return 'skipped';
  }
  if (phases.every((p) => p === 'succeeded' || p === 'skipped')) {
    return 'succeeded';
  }
  return phases.every((p) => p === 'pending') ? 'waiting' : 'running';
}

export const isHeld = (op: Operation, cluster: string, step: string) =>
  isIn(op.status.approval?.waitingFor, cluster, step);
const isIn = (refs: StepRef[] | undefined, cluster: string, step: string) =>
  !!refs?.some((w) => w.cluster === cluster && w.step === step);

// badgeOf is a step's status, in the list and on the graph alike.
export function badgeOf(op: Operation, cluster: string, step: { name: string; phase?: string }) {
  if (isHeld(op, cluster, step.name)) {
    return { tone: 'suspended' as Tone, label: 'Waiting for Approval' };
  }
  if (isIn(cutOff(op), cluster, step.name)) {
    return { tone: 'failed' as Tone, label: 'Needs Checking' };
  }
  if (isIn(op.status.starting, cluster, step.name)) {
    return stepStatus({ ...step, phase: 'running' });
  }
  if (step.phase === 'suspending') {
    return { tone: 'suspended' as Tone, label: 'Suspended' };
  }
  return !step.phase || step.phase === 'pending' ? { tone: 'neutral' as Tone, label: 'Not Started' } : stepStatus(step);
}

// duration is a stretch of time in its two largest units.
export function duration(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000));
  const units: Array<[number, string]> = [
    [86400, 'd'],
    [3600, 'h'],
    [60, 'm'],
    [1, 's'],
  ];
  const at = units.findIndex(([n]) => s >= n);
  if (at < 0) {
    return '0s';
  }
  const [n, u] = units[at];
  const next = units[at + 1];
  const rest = next ? Math.floor((s % n) / next[0]) : 0;
  return `${Math.floor(s / n)}${u}${rest ? ` ${rest}${next[1]}` : ''}`;
}

// begun is whether any step has run.
export const begun = (op: Operation) => !!op.status.workflows?.some((w) => w.steps.some((s) => s.phase));

export const isOver = (op: Operation) => ['Succeeded', 'Failed', 'Cancelled'].includes(op.status.phase || '');

// going is whether op may still change by itself, or is about to do what somebody asked.
export const going = (op: Operation) => !isOver(op) || !!op.status.request;

export const ago = (t?: string, now = Date.now()) => (t ? `${duration(now - Date.parse(t)).split(' ')[0]} ago` : '-');

export const took = (from?: string, to?: string, now = Date.now()) =>
  from ? duration((to ? Date.parse(to) : now) - Date.parse(from)) : '-';

export const clock = (t?: string) => (t ? moment(t).format('HH:mm') : '-');

// when is a time of day, with the date where it is not today.
export const when = (t?: string, now = Date.now()) =>
  t && !moment(t).isSame(now, 'day') ? moment(t).format('D MMM HH:mm') : clock(t);

// person is a user as people know them: KubeVela's own account reads as KubeVela.
export const person = (user?: string) =>
  !user ? '-' : user.startsWith('system:serviceaccount:vela-system:') ? 'KubeVela' : user;

// asker is who asked for something: where they were in a role, whose account asks for them, the person and the role.
export const asker = (who?: { user?: string; person?: string }) => {
  const role = who?.user?.match(/^system:serviceaccount:[^:]+:vela-role-(.+)$/)?.[1];
  return role ? `${who?.person ? `${who.person} in ` : ''}role ${role}` : person(who?.user);
};

// removerOf is who removed what op removes, where that is known.
export const removerOf = (op: Operation) => op.status.removedBy || op.spec.removal?.removedBy;

// operationLink is an Operation's page, under its application where it has one, or what else it is on.
export const operationLink = (op: Pick<Operation, 'appName' | 'env' | 'on'>, name: string) =>
  op.on
    ? `${placeOf(op.on)}/operations/${name}`
    : `${op.appName ? `/applications/${op.appName}` : ''}/operations/${op.env || noEnvironment}/${name}`;

// points are what the screens call each point in a cluster's life.
export const points: Record<Point, string> = {
  join: 'When It Joins',
  beforeUpdate: 'Before an Update',
  afterUpdate: 'After an Update',
  beforeRemove: 'Before Removal',
};

// skippedLabel is what marks a run that was skipped.
export const skippedLabel = (op: Operation) => (op.spec.pool ? 'Skipped' : 'Hook Skipped');

// parentOf is the Operation a step of which started op, if one did.
export const parentOf = (op: Operation) =>
  op.metadata.ownerReferences?.find((o) => o.controller && o.kind === 'Operation');

// inNoEnvironment is whether op removes or upgrades what is in none: only an application is in one, with its components.
export const inNoEnvironment = ({ spec }: Pick<Operation, 'spec'>) =>
  !!spec.upgrade || (!!spec.removal && !['Application', 'Component'].includes(spec.target?.kind || ''));

// environmentOf is the environment an Operation is for, where that is known.
export const environmentOf = (op: Operation) => (op.sharedNamespace || !op.env ? '-' : op.env);

// workflowState is how one cluster's workflow stands, in the words state uses.
export function workflowState(op: Operation, w: OperationWorkflow): { tone: Tone; label: string } {
  if (['succeeded', 'failed', 'terminated'].includes(w.status)) {
    return w.status === 'terminated' ? { tone: 'neutral', label: 'Cancelled' } : stepStatus({ phase: w.status });
  }
  if (op.status.phase === 'Suspended') {
    return state(op);
  }
  if (w.suspend || w.status === 'suspending') {
    return { tone: 'suspended', label: 'Suspended' };
  }
  const started = w.status || (op.status.starting?.some((s) => s.cluster === w.cluster) && 'running');
  return started ? stepStatus({ phase: started }) : { tone: 'neutral', label: 'Not Started' };
}

// removeStep is the type of the step in which a removal lets its target go.
const removeStep = 'remove-target';

// upgradeStep is the type of the step in which an addon, or a Tenant's blueprint, moves to its new version.
const upgradeStep = 'upgrade-target';

// moveStep is the type of the step in which a migration applies the new type.
const moveStep = 'migrate-component';

// changeSteps are the types of the steps that make the change a hook is for, which goes ahead when the run is skipped.
const changeSteps = [removeStep, upgradeStep, moveStep];

// targetName is what people call what op runs on, or the part of it that op migrates or removes.
export const targetName = (op: Operation) =>
  op.spec.migration?.part || op.spec.removal?.component?.part || op.targetAlias || op.spec.target?.name || '';

const reached = (phase?: string) => !!phase && phase !== 'pending' && phase !== 'skipped';

// targetWent is whether a removal or an upgrade has let its target go, whatever came after. A step held for approval says it is
// running, and hasn't.
export const targetWent = (op: Operation) =>
  !!op.status.workflows?.some((w) =>
    w.steps.some(
      (s) => [removeStep, upgradeStep].includes(s.type) && reached(s.phase) && !isHeld(op, w.cluster, s.name)
    )
  );

// hasMoved is whether a migration has put its target on the new type, whatever came after.
export const hasMoved = (op: Operation) =>
  !!op.status.workflows?.some((w) => w.steps.some((s) => s.type === moveStep && s.phase === 'succeeded'));

// notDone are the titles of the steps that have not succeeded, with the clusters where that is only some of them. A step that
// its own condition left out is not among them, unless the run had failed or stopped by then.
export function notDone(op: Operation): string[] {
  const clusters = op.spec.clusters;
  return templateSteps(op)
    .filter((step) => !changeSteps.includes(step.type))
    .flatMap((step) => {
      const without = clusters.filter((cluster) => {
        const steps = op.status.workflows?.find((w) => w.cluster === cluster)?.steps || [];
        const at = steps.findIndex((s) => s.name === step.name);
        const phase = steps[at]?.phase;
        const leftOut = phase === 'skipped' && !!step.if && !steps.slice(0, at).some((s) => s.phase === 'failed');
        return phase !== 'succeeded' && !leftOut;
      });
      const title = step.meta?.alias || step.name;
      return without.length === 0
        ? []
        : [without.length < clusters.length ? `${title} (${without.join(', ')})` : title];
    });
}
