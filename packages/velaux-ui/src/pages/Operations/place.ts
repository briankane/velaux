import type { Placed } from '../../api/clusterInfra';
import type { Operation } from './types';

// On is what Operations are run on and shown under: an application, by its name, or a cluster, a pool of them or shared
// infrastructure.
export type On = string | Placed;

const pages = { clusters: '/clusters', pools: '/cluster-pools', shared: '/shared-infrastructure' };

// placeOf is the page of a cluster, a pool or shared infrastructure.
export const placeOf = ({ of, name, namespace }: Placed) =>
  [pages[of], ...(of === 'clusters' ? [] : [namespace]), name].join('/');

export const nameOf = (on: On) => (typeof on === 'string' ? on : on.name);

export const isPlaced = (on?: On): on is Placed => !!on && typeof on !== 'string';

// keyOf tells one from another.
export const keyOf = (on?: On) => (isPlaced(on) ? placeOf(on) : on || '');

// kinds are what the screens call each.
export const kinds = { clusters: 'Cluster', pools: 'Pool', shared: 'Shared Infrastructure' };

const labels = {
  trigger: 'cluster.oam.dev/trigger',
  plane: 'cluster.oam.dev/plane',
  cluster: 'cluster.oam.dev/cluster',
  shared: 'cluster.oam.dev/infrastructure',
  pool: 'cluster.oam.dev/pool',
};

export type StartedBy = { name: string; plane: string; place: string };

// triggerOf is the trigger of a plane that started op, with the page of what the plane is on. A trigger runs as a
// ServiceAccount, so one that a person started is theirs whatever its labels say.
export function triggerOf(op: Operation): StartedBy | undefined {
  const { labels: has = {}, namespace } = op.metadata;
  const name = has[labels.trigger];
  const on = has[labels.cluster] || has[labels.shared];
  if (!name || !on || !op.spec.invoker?.user?.startsWith('system:serviceaccount:')) {
    return undefined;
  }
  const place = placeOf({ of: has[labels.cluster] ? 'clusters' : 'shared', name: on, namespace });
  return { name, plane: has[labels.plane] || '', place };
}

// poolOf is the pool op was run on, if it was run on one.
export const poolOf = (op: Operation) => op.metadata.labels?.[labels.pool];
