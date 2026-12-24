import type { Tone } from '../../components/StatusBadge';
import type { FleetCluster, MemberPhase, PlanePhase, Rollout, RolloutCluster, RolloutPhase } from './types';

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
    return { tone: 'healthy', label: 'Connected' };
  }
  if (c.status.connection !== 'Connected') {
    return {
      tone: c.status.connection === 'Disconnected' ? 'failed' : 'neutral',
      label: c.status.connection || 'Unknown',
    };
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
