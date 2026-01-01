import { isEqual } from 'lodash';

import { recordStatus } from '../../components/PipelineGraph/status';
import type { Tone } from '../../components/StatusBadge';
import type { WorkflowStep, WorkflowStepStatus } from '@velaux/data';
import { phaseTone } from '../Operations/model';
import type {
  Blueprint,
  BlueprintPlane,
  BlueprintRef,
  BlueprintRevision,
  BlueprintSpec,
  FleetCluster,
  Kind,
  MemberPhase,
  PlanePhase,
  PlaneWorkflow,
  Pool,
  PoolRun,
  RequirementStatus,
  SourceStatus,
  Stage,
  TriggerFiring,
  RolloutCluster,
  RolloutPhase,
  RolloutPreview,
} from './types';

type State = { tone: Tone; label: string };

export const stageOf = (p?: { stage?: Stage }): Stage => p?.stage || 'deploy';
export const stageLabel: Record<Stage, string> = { provision: 'Provision', deploy: 'Deploy' };

export const planeTone: Record<PlanePhase, Tone> = {
  Waiting: 'neutral',
  Progressing: 'progressing',
  Healthy: 'healthy',
  Degraded: 'unhealthy',
  Failed: 'failed',
  Held: 'suspended',
  Removing: 'neutral',
};

export const healthTone: Record<string, Tone> = {
  Healthy: 'healthy',
  Progressing: 'progressing',
  Degraded: 'unhealthy',
  Disconnected: 'failed',
};

// sourceState is how a source of a plane stands on a cluster.
export function sourceState(s?: SourceStatus): State {
  if (s?.message) {
    return { tone: 'unhealthy', label: 'Not Readable' };
  }
  return s?.updateAvailable
    ? { tone: 'suspended', label: 'Update Available' }
    : { tone: 'healthy', label: 'Up to Date' };
}

// isBeingMade is whether KubeVela makes the cluster and it is not there to be reached yet.
export const isBeingMade = (c: FleetCluster) =>
  c.spec.mode === 'provision' && !['Connected', 'Disconnected'].includes(c.status.connection || '');

// clusterState is how a cluster stands: whether it can be reached first, then how its blueprint is doing there.
export function clusterState(c: FleetCluster): State {
  if (c.unmanaged) {
    return { tone: 'neutral', label: 'Joined' };
  }
  if (c.removal) {
    return c.removal.state === 'Failed'
      ? { tone: 'failed', label: 'Removal Failed' }
      : { tone: c.removal.state === 'Going' ? 'progressing' : 'suspended', label: 'Removing' };
  }
  if (isBeingMade(c)) {
    return { tone: 'progressing', label: 'Provisioning' };
  }
  if (c.status.connection !== 'Connected') {
    return {
      tone: c.status.connection === 'Disconnected' ? 'failed' : 'neutral',
      label: c.status.connection || 'Unknown',
    };
  }
  if (unmet(c).length || unready(c).length) {
    return { tone: 'suspended', label: 'Waiting' };
  }
  const { status: health, planesHealthy, planesTotal } = c.status.health || {};
  if (heldState(c) && health === 'Progressing' && planesHealthy === planesTotal) {
    return { tone: 'healthy', label: 'Healthy' };
  }
  if (!health && c.kind) {
    return { tone: 'neutral', label: 'Pending' };
  }
  return health ? { tone: healthTone[health] || 'neutral', label: health } : { tone: 'healthy', label: 'Connected' };
}

// heldState is how an upgrade that waits stands, or nothing. The cluster works as before meanwhile.
export const heldState = ({ upgrade, removal }: FleetCluster): State | undefined =>
  !upgrade || removal
    ? undefined
    : upgrade.state === 'Failed'
    ? { tone: 'failed', label: 'Upgrade Failed' }
    : { tone: 'suspended', label: 'Upgrading' };

// blockedBy is what else keeps a cluster that was deleted. Its health says that it waits for an Operation for a while after
// that has let it go.
export const blockedBy = (c: FleetCluster) =>
  !c.metadata.deleting ||
  (c.removal && c.removal.state !== 'Going') ||
  (c.status.conditions || []).some((x) => x.type === 'RemovalHeld' && x.status === 'True')
    ? undefined
    : c.status.health?.message;

// heldOperationLink is the page of the Operation that c waits for.
export const heldOperationLink = (c: FleetCluster, operation: string) =>
  `${clusterLink(c.metadata.name)}/operations/${operation}`;

// checksOf are the conditions that are well while they are True. That it waits for an Operation is not one.
export const checksOf = (c: FleetCluster) =>
  (c.status.conditions || []).filter((x) => !['RemovalHeld', 'UpgradeHeld'].includes(x.type));

export const memberTone: Record<MemberPhase, Tone> = {
  Creating: 'progressing',
  Joining: 'progressing',
  Ready: 'healthy',
  NotReady: 'unhealthy',
  Leaving: 'neutral',
};

const memberLabels: Partial<Record<MemberPhase, string>> = { Creating: 'Provisioning', NotReady: 'Not Ready' };
export const memberLabel = (p: MemberPhase) => memberLabels[p] || p;

// waitedFor is the Operation of its pool that a cluster waits for.
export const waitedFor = (runs?: PoolRun[]) => runs?.find((r) => r.waits);

// heldRun is the platform's Operation that the removal or the upgrade of a cluster waits for, as one of its pool's is. It is
// named by itself, as its template is only known once it is read.
export const heldRun = ({ removal, upgrade }: Pick<FleetCluster, 'removal' | 'upgrade'>): PoolRun | undefined => {
  const held = removal || upgrade;
  return held?.operation && removal?.state !== 'Going'
    ? {
        operation: held.operation,
        when: removal ? 'beforeRemove' : 'beforeUpdate',
        template: held.operation,
        result: held.state === 'Failed' ? 'Failed' : 'Running',
        waits: true,
      }
    : undefined;
};

// progress is how many of a pool's clusters there are to be, those that are made, and those with all of their blueprint set up.
export function progress({ status }: Pool): { all: number; made: number; ready: number } {
  const stay = (status.members || []).filter((m) => m.phase !== 'Leaving');
  return {
    all: Math.max(status.desiredReplicas, stay.length),
    made: stay.filter((m) => m.phase !== 'Creating').length,
    ready: stay.filter((m) => m.phase === 'Ready').length,
  };
}

// replacement says how a pool replaces clusters made from another template, and how many it has.
export function replacement(pool: Pool): {
  byHand: boolean;
  bounds: Array<{ label: string; value: string }>;
  left?: State;
} {
  const { type, maxSurge = 1, maxUnavailable = 0 } = pool.spec.updateStrategy || {};
  const byHand = type === 'OnDelete';
  const left = pool.status.outdatedReplicas || 0;
  return {
    byHand,
    bounds: [
      { label: 'extra', value: String(maxSurge) },
      { label: 'unavailable', value: String(maxUnavailable) },
    ].filter((b) => !/^0+%?$/.test(b.value)),
    left: left ? { tone: byHand ? 'neutral' : 'progressing', label: byHand ? 'Outdated' : 'to Replace' } : undefined,
  };
}

export function rolloutState(phase?: RolloutPhase): State {
  switch (phase) {
    case 'Progressing':
      return { tone: 'progressing', label: 'In Progress' };
    case 'Paused':
      return { tone: 'suspended', label: 'Paused' };
    case 'RollingBack':
      return { tone: 'unhealthy', label: 'Rolling Back' };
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
    return { tone: 'unhealthy', label: 'Rolled Back' };
  }
  switch (c.status) {
    case 'Moving':
      return { tone: 'progressing', label: 'Updating' };
    case 'Moved':
      return { tone: 'healthy', label: 'Up to Date' };
    case 'Failed':
      return { tone: 'failed', label: 'Failed' };
    case 'PassedOver':
      return { tone: 'neutral', label: 'Skipped' };
    default:
      return { tone: 'neutral', label: over ? 'Not Updated' : 'Waiting' };
  }
}

export const isOver = (r: { status: { phase?: RolloutPhase } }) =>
  ['Succeeded', 'Failed', 'RolledBack'].includes(r.status.phase || '');

// versionOf is a revision's version: its name without the blueprint's or plane's in front.
export const versionOf = (revision?: string) => /-(v\d[^/]*)$/.exec(revision || '')?.[1] || revision || '';

const system = 'vela-system';
export const namespaceOf = (m: { namespace?: string }) => m.namespace || system;

export const clusterLink = (name: string) => `/clusters/${name}`;
export const sharedLink = (name: string, namespace = system) => `/shared-infrastructure/${namespace}/${name}`;
// placed is where the server has a cluster or shared infrastructure.
export const placed = (c: FleetCluster) => ({
  of: c.kind ? ('shared' as const) : ('clusters' as const),
  name: c.metadata.name,
  namespace: namespaceOf(c.metadata),
});
// placeLink is the page of a cluster, or of shared infrastructure that is listed with clusters.
export const placeLink = (c: { name: string; kind?: Kind }, namespace?: string) =>
  c.kind ? sharedLink(c.name, namespace) : clusterLink(c.name);
export const poolLink = (name: string, namespace = system) => `/cluster-pools/${namespace}/${name}`;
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
  properties: p.settings || {},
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

// settingsNamed is a version with the settings of each plane by name, to compare as text: those that before has, set to
// something else, say so.
export const settingsNamed = (spec: BlueprintSpec, before?: BlueprintSpec) => ({
  ...spec,
  planes: spec.planes.map(({ settings: set, ...p }) => {
    const was = before?.planes.find((x) => x.name === p.name)?.settings || {};
    const named = Object.keys(set || {}).sort();
    return {
      ...p,
      ...(named.length && { settings: named.map((k) => (k in was && was[k] !== set![k] ? `${k} (changed)` : k)) }),
    };
  }),
});

// spreadOf is the clusters on each revision, the newest first. One that is on none is under no revision, at the end.
export function spreadOf(b: Blueprint): Array<{ revision?: BlueprintRevision; clusters: Blueprint['clusters'] }> {
  const known = new Set(b.revisions.map((r) => r.name));
  const none = b.clusters.filter((c) => !c.revision || !known.has(c.revision));
  return [
    ...b.revisions
      .map((r) => ({ revision: r, clusters: b.clusters.filter((c) => c.revision === r.name) }))
      .filter((x) => x.clusters.length || x.revision.name === b.latest),
    ...(none.length ? [{ clusters: none }] : []),
  ];
}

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

// unready is the shared infrastructure that a cluster waits for before its planes are set up.
export const unready = (c: FleetCluster) => (c.status.shared || []).filter((s) => !s.ready);

// lost is what a cluster was set up with and others no longer meet. It keeps running on what they gave it.
export const lost = (c: FleetCluster) => (c.status.requirements || []).filter((r) => !r.met && isCurrent(c, r));

// firingState is how the Operation a trigger started stands, or why there is none. One that is no longer kept reads as started.
export const firingState = (c: FleetCluster, f: TriggerFiring): State => {
  if (f.result !== 'Started') {
    return f.result === 'Failed' ? { tone: 'failed', label: 'Not Started' } : { tone: 'neutral', label: 'Skipped' };
  }
  const phase = f.operation ? c.status.operations?.[f.operation] : undefined;
  return phase ? { tone: phaseTone(phase), label: phase } : { tone: 'neutral', label: 'Started' };
};

// requirementState is how a requirement stands, and whether it is of the version the cluster is on or the one it goes to.
export const requirementState = (c: FleetCluster, r: RequirementStatus): State & { of: 'Current' | 'Next' } => ({
  of: isCurrent(c, r) ? 'Current' : 'Next',
  ...(r.met
    ? { tone: 'healthy', label: 'Met' }
    : isCurrent(c, r)
    ? { tone: 'unhealthy', label: 'No Longer Met' }
    : { tone: 'suspended', label: 'Waiting' }),
});

// readiness is how many of a pool's clusters are ready, of how many it is to have. It says so itself once it has started.
export const readiness = ({ spec, status }: Pool) => ({
  ready: status.readyReplicas || 0,
  wanted: status.desiredReplicas || spec.autoscaling?.minReplicas || spec.replicas || 0,
});

// breaksOf are the clusters that would lose what they require if the clusters of each of these moved to that version.
export const breaksOf = (picked: Array<{ b: Blueprint; revision?: string }>) =>
  picked.flatMap(({ b, revision }) =>
    (b.revisions.find((r) => r.name === revision)?.breaks || []).map((x) => ({ ...x, of: b.metadata.name }))
  );

// lostBy are the clusters that a rollout would leave without what they require: as its preview has it or, until that is there,
// as the versions chosen do.
export const lostBy = (
  preview: Partial<RolloutPreview> | undefined,
  picked: Array<{ b: Blueprint; revision?: string }>
) => (preview?.changes ? (preview.breaks || []).map((x) => ({ ...x, of: x.requires })) : breaksOf(picked));

// refusedFor is who would lose what, where that is why KubeVela would not start a rollout, or nothing. It starts one that may
// break requirements.
export const refusedFor = (e?: { BusinessCode?: number; Message?: string }) =>
  (e?.BusinessCode === 34038 && e.Message) || undefined;

// targeting is what a rollout is for, as KubeVela has it: one blueprint, whose clusters it moves itself, or several, which
// the rollouts that its steps start move.
export const targeting = (targets: BlueprintRef[]) =>
  targets.length === 1 ? { targetBlueprint: targets[0] } : { targetBlueprints: targets };

// chainOf is steps that roll out several blueprints, each after those it requires.
export function chainOf(picked: Array<{ b: Blueprint; revision?: string }>): WorkflowStep[] {
  const requires = (x: { b: Blueprint; revision?: string }) =>
    (x.b.revisions.find((r) => r.name === (x.revision || x.b.latest))?.spec.requires || []).map((r) => r.blueprint);
  return inOrder(
    picked.map((x) => ({ ...x, name: x.b.metadata.name })),
    requires
  ).map(({ name }) => ({ name, type: 'start-cluster-rollout', properties: { blueprint: name } })) as WorkflowStep[];
}

// stepsOf is every step of a workflow as it is written, with how each went where the run has reached it.
export function stepsOf(w: PlaneWorkflow): WorkflowStepStatus[] {
  const written = w.spec || [];
  const ran = w.steps || [];
  return [
    ...written.map((s) => {
      const at = ran.find((x) => x.name === s.name);
      return { ...s, ...at, id: at?.id || s.name, alias: s.meta?.alias || '' } as WorkflowStepStatus;
    }),
    ...ran.filter((x) => !written.some((s) => s.name === x.name)),
  ];
}

// waitingIn is the step, or the step of a group, that waits for approval.
export const waitingIn = (w: PlaneWorkflow): WorkflowStepStatus | undefined =>
  stepsOf(w)
    .flatMap((s) => [...(s.subSteps || []), s])
    .find((s) => s.phase === 'suspending');

export const workflowOver = (w: PlaneWorkflow) =>
  !!w.endTime || ['succeeded', 'failed', 'terminated', 'skipped'].includes(w.phase || '');

export const planeWorkflowState = (w: PlaneWorkflow): State =>
  w.startTime ? recordStatus(w.phase) : { tone: 'neutral', label: 'Not started' };
