import { isEqual } from 'lodash';

import type { Tone } from '../../components/StatusBadge';
import type { WorkflowStep, WorkflowStepStatus } from '@velaux/data';
import type {
  Blueprint,
  BlueprintPlane,
  BlueprintSpec,
  FleetCluster,
  MemberPhase,
  PlanePhase,
  RequirementStatus,
  Rollout,
  RolloutCluster,
  RolloutPhase,
} from './types';

type State = { tone: Tone; label: string };

export const planeTone: Record<PlanePhase, Tone> = {
  Waiting: 'neutral',
  Progressing: 'progressing',
  Healthy: 'healthy',
  Degraded: 'unhealthy',
  Failed: 'failed',
  Held: 'suspended',
  Removing: 'neutral',
};

const healthTone: Record<string, Tone> = { Healthy: 'healthy', Progressing: 'progressing', Degraded: 'unhealthy' };

// clusterState is how a cluster stands: whether it can be reached first, then how its blueprint is doing there.
export function clusterState(c: FleetCluster): State {
  if (c.unmanaged) {
    return { tone: 'neutral', label: 'Joined' };
  }
  if (c.status.connection !== 'Connected') {
    return {
      tone: c.status.connection === 'Disconnected' ? 'failed' : 'neutral',
      label: c.status.connection || 'Unknown',
    };
  }
  if (unmet(c).length) {
    return { tone: 'suspended', label: 'Waiting' };
  }
  const health = c.status.health?.status;
  return health ? { tone: healthTone[health] || 'neutral', label: health } : { tone: 'healthy', label: 'Connected' };
}

export const memberTone: Record<MemberPhase, Tone> = {
  Creating: 'progressing',
  Joining: 'progressing',
  Ready: 'healthy',
  NotReady: 'unhealthy',
  Leaving: 'neutral',
};

export const memberLabel = (p: MemberPhase) => (p === 'NotReady' ? 'Not Ready' : p);

export function rolloutState(phase?: RolloutPhase): State {
  switch (phase) {
    case 'Progressing':
      return { tone: 'progressing', label: 'In Progress' };
    case 'Paused':
      return { tone: 'suspended', label: 'Paused' };
    case 'Succeeded':
      return { tone: 'healthy', label: 'Succeeded' };
    case 'Failed':
      return { tone: 'failed', label: 'Failed' };
    case 'RolledBack':
      return { tone: 'unhealthy', label: 'Rolled Back' };
    default:
      return { tone: 'neutral', label: 'Pending' };
  }
}

// rolloutClusterState is where a cluster is in a rollout: one a finished rollout never reached is not waiting for it.
export function rolloutClusterState(c: RolloutCluster, over: boolean): State {
  if (c.putBack) {
    return { tone: 'unhealthy', label: 'Put Back' };
  }
  switch (c.status) {
    case 'Moving':
      return { tone: 'progressing', label: 'Moving' };
    case 'Moved':
      return { tone: 'healthy', label: 'Moved' };
    case 'Failed':
      return { tone: 'failed', label: 'Failed' };
    case 'PassedOver':
      return { tone: 'neutral', label: 'Skipped' };
    default:
      return { tone: 'neutral', label: over ? 'Not Moved' : 'Waiting' };
  }
}

export const isOver = (r: Rollout) => ['Succeeded', 'Failed', 'RolledBack'].includes(r.status.phase || '');

// versionOf is a revision's version: its name without the blueprint's or plane's in front.
export const versionOf = (revision?: string) => /-(v\d[^/]*)$/.exec(revision || '')?.[1] || revision || '';

const system = 'vela-system';
export const namespaceOf = (m: { namespace?: string }) => m.namespace || system;

export const clusterLink = (name: string) => `/clusters/${name}`;
export const blueprintLink = (name: string, namespace = system) => `/cluster-blueprints/${namespace}/${name}`;
export const planeLink = (name: string, namespace = system) => `/cluster-planes/${namespace}/${name}`;
export const strategyLink = (name: string, namespace = system) => `/cluster-strategies/${namespace}/${name}`;
export const rolloutLink = (name: string, namespace = system) => `/cluster-rollouts/${namespace}/${name}`;

// inOrder sorts planes so that each comes after those it depends on.
export function inOrder<T extends { name: string }>(planes: T[], after: (p: T) => string[]): T[] {
  const byName = new Map(planes.map((p) => [p.name, p]));
  const done = new Set<string>();
  const out: T[] = [];
  const visit = (p: T) => {
    if (done.has(p.name)) {
      return;
    }
    done.add(p.name);
    after(p).forEach((n) => byName.has(n) && visit(byName.get(n)!));
    out.push(p);
  };
  planes.forEach(visit);
  return out;
}

export interface PlaneChange {
  name: string;
  from?: BlueprintPlane;
  to?: BlueprintPlane;
  // what is different: the plane came or went, its revision, or only what the blueprint sets on it.
  kind: 'added' | 'removed' | 'version' | 'settings' | 'same';
}

const settings = (p: BlueprintPlane) => ({
  plane: p.ref.name,
  after: [...(p.dependsOn || [])].sort(),
  values: p.values || {},
});

// planeChanges is what moving from one version of a blueprint to another does to each plane, in the order of the new one.
export function planeChanges(from: BlueprintSpec | undefined, to: BlueprintSpec | undefined): PlaneChange[] {
  const before = new Map((from?.planes || []).map((p) => [p.name, p]));
  const after = inOrder(to?.planes || [], (p) => p.dependsOn || []);
  const kept = new Set(after.map((p) => p.name));
  return [
    ...after.map((p): PlaneChange => {
      const was = before.get(p.name);
      if (!was) {
        return { name: p.name, to: p, kind: 'added' };
      }
      const kind =
        was.ref.revision !== p.ref.revision ? 'version' : isEqual(settings(was), settings(p)) ? 'same' : 'settings';
      return { name: p.name, from: was, to: p, kind };
    }),
    ...(from?.planes || [])
      .filter((p) => !kept.has(p.name))
      .map((p): PlaneChange => ({ name: p.name, from: p, kind: 'removed' })),
  ];
}

const moves = (type: string) => ['roll-clusters', 'start-cluster-rollout'].includes(type);

// movesClusters is whether any step, in a group or not, is one that moves clusters.
export const movesClusters = (steps: WorkflowStep[]): boolean =>
  steps.some((s) => moves(s.type) || !!s.subSteps?.some((x) => moves(x.type)));

// assigned is the revision a cluster is to be on, once that is settled.
export function assigned(c: FleetCluster): string | undefined {
  const ref = c.spec.blueprintRef;
  const at = c.status.assignedBlueprint;
  return ref?.revision || (ref && at?.name === ref.name ? at.revision : undefined);
}

// revisionOn is the revision of the blueprint it follows that a cluster is on: until it was sent one, the one it is to be on.
export function revisionOn(c: FleetCluster): string | undefined {
  const sent = c.status.dispatchedRevision;
  return sent && sent.startsWith(`${c.spec.blueprintRef?.name}-v`) ? sent : assigned(c);
}

const isCurrent = (c: FleetCluster, r: RequirementStatus) => r.revision === c.status.dispatchedRevision;

// unmet is what a cluster still waits for in others before its blueprint, or a new version of it, is set up.
export const unmet = (c: FleetCluster) => (c.status.requirements || []).filter((r) => !r.met && !isCurrent(c, r));

// lost is what a cluster was set up with and others no longer meet. It keeps running on what they gave it.
export const lost = (c: FleetCluster) => (c.status.requirements || []).filter((r) => !r.met && isCurrent(c, r));

// requirementState is how a requirement stands, and whether it is of the version the cluster is on or the one it goes to.
export const requirementState = (c: FleetCluster, r: RequirementStatus): State & { of: 'Current' | 'Next' } => ({
  of: isCurrent(c, r) ? 'Current' : 'Next',
  ...(r.met
    ? { tone: 'healthy', label: 'Met' }
    : isCurrent(c, r)
    ? { tone: 'unhealthy', label: 'No Longer Met' }
    : { tone: 'suspended', label: 'Waiting' }),
});

// chainOf is the steps that roll out several blueprints, each after those it requires.
export function chainOf(picked: Array<{ b: Blueprint; revision?: string; strategy?: string }>): WorkflowStep[] {
  const requires = (x: { b: Blueprint; revision?: string }) =>
    (x.b.revisions.find((r) => r.name === (x.revision || x.b.latest))?.spec.requires || []).map((r) => r.blueprint);
  return inOrder(
    picked.map((x) => ({ ...x, name: x.b.metadata.name })),
    requires
  ).map(({ name, revision, strategy }) => ({
    name,
    type: 'start-cluster-rollout',
    properties: { blueprint: name, ...(revision && { revision }), ...(strategy && { strategy }) },
  })) as WorkflowStep[];
}

// nested is a rollout's steps as the workflow graph draws them: one that starts a rollout is a group of that one's steps.
// The id of a step inside is prefixed with the rollout it is in, since two may name their steps alike.
export function nested(r: Rollout): WorkflowStepStatus[] {
  const at = new Map((r.status.workflow?.steps || []).map((x) => [x.name, x]));
  return (r.status.steps || []).map((x) => {
    const step = { ...x, id: x.name, alias: x.meta?.alias, ...at.get(x.name) };
    const child = r.rollouts?.find((c) => c.parent?.step === x.name);
    return child
      ? {
          ...step,
          type: 'step-group',
          alias: step.alias || child.spec.targetBlueprint?.name,
          subSteps: nested(child).map((s) => ({ ...s, id: `${child.metadata.name}/${s.name}` })),
        }
      : step;
  }) as unknown as WorkflowStepStatus[];
}

// nestedSpec is the same steps as they are written, which the graph's lines come from.
export const nestedSpec = (r: Rollout): any[] =>
  (r.status.steps || []).map((x) => {
    const child = r.rollouts?.find((c) => c.parent?.step === x.name);
    return child ? { ...x, type: 'step-group', mode: 'StepByStep', subSteps: child.status.steps } : x;
  });
