import type { Tone } from '../../components/StatusBadge';
import {
  clusterState,
  heldOperationLink,
  lost,
  placeLink,
  poolLink,
  rolloutLink,
  rolloutState,
  unmet,
  unready,
  waitedFor,
} from './model';
import type { FleetCluster, Pool, Rollout } from './types';

export interface Issue {
  tone: Tone;
  label: string;
  type: string;
  name: string;
  to: string;
  message?: string;
}

const ranks: Tone[] = ['failed', 'unhealthy', 'suspended'];

// ofHeld is a removal or an upgrade that somebody has to do something about: its Operation failed, or can't start.
const ofHeld = (c: FleetCluster, at: Pick<Issue, 'type' | 'name' | 'to'>): Issue[] => {
  const held = c.removal || c.upgrade;
  if (held?.state !== 'Failed' && held?.state !== 'Waiting') {
    return [];
  }
  const failed = held.state === 'Failed';
  return [
    {
      ...at,
      tone: failed ? 'failed' : 'suspended',
      label: `${c.removal ? 'Removal' : 'Upgrade'} ${held.state}`,
      to: held.operation ? heldOperationLink(c, held.operation) : at.to,
      message: held.reason || (!c.removal && c.upgrade ? `${c.upgrade.from} → ${c.upgrade.to}` : undefined),
    },
  ];
};

const ofCluster = (c: FleetCluster): Issue[] => {
  if (c.unmanaged) {
    return [];
  }
  const { name, namespace } = c.metadata;
  const at = {
    type: c.kind ? 'Shared Infrastructure' : 'Cluster',
    name,
    to: placeLink({ name, kind: c.kind }, namespace),
  };
  const state = clusterState(c);
  const connected = (c.status.conditions || []).find((x) => x.type === 'Connected');
  const out = ofHeld(c, at);
  if (c.removal && c.removal.state !== 'Going') {
    return out;
  }
  if (state.tone === 'failed') {
    out.push({ ...at, ...state, message: connected?.message });
  } else if (state.tone === 'unhealthy') {
    out.push({ ...at, ...state, message: c.status.health?.message });
  }
  lost(c).forEach((r) =>
    out.push({
      ...at,
      tone: 'unhealthy',
      label: 'Requirement Not Met',
      message: r.message || `${r.blueprint} ${r.version}`,
    })
  );
  unmet(c).forEach((r) =>
    out.push({ ...at, tone: 'suspended', label: 'Waiting', message: r.message || `${r.blueprint} ${r.version}` })
  );
  unready(c).forEach((s) =>
    out.push({ ...at, tone: 'suspended', label: 'Waiting', message: s.message || s.infrastructure })
  );
  // A pool replaces its own.
  if (c.status.needsReplacement && !c.pool) {
    out.push({ ...at, tone: 'suspended', label: 'Needs Replacement', message: c.status.needsReplacement });
  }
  (c.status.planes || []).forEach((p) =>
    (p.sources || [])
      .filter((s) => s.message)
      .forEach((s) =>
        out.push({
          ...at,
          tone: 'unhealthy',
          label: 'Source Not Readable',
          message: `${p.name}/${s.name}: ${s.message}`,
        })
      )
  );
  (c.status.triggers || []).forEach((x) => {
    const last = x.history?.[0];
    const why = x.message || (last?.result === 'Failed' ? last.message : undefined);
    if (why) {
      out.push({
        ...at,
        to: `${at.to}/triggers`,
        tone: 'unhealthy',
        label: 'Trigger Failed',
        message: `${x.plane}/${x.name}: ${why}`,
      });
    }
  });
  return out;
};

const ofPool = (p: Pool): Issue[] =>
  (p.status.members || []).flatMap((m) => {
    const at = { type: 'Pool', name: p.metadata.name, to: poolLink(p.metadata.name, p.metadata.namespace) };
    const run = waitedFor(m.operations);
    const out: Issue[] = [];
    if (m.phase === 'NotReady') {
      out.push({ ...at, tone: 'unhealthy', label: 'Not Ready', message: `${m.name}: ${m.message || ''}` });
    }
    if (run?.result === 'Failed' || run?.result === 'Refused') {
      out.push({
        ...at,
        tone: 'failed',
        label: 'Operation Failed',
        message: `${m.name}: ${[run.template, run.message].filter(Boolean).join(': ')}`,
      });
    }
    return out;
  });

const ofRollout = (r: Rollout): Issue[] => {
  const state = rolloutState(r.status.phase);
  return r.status.phase === 'Paused' || r.status.phase === 'RollingBack'
    ? [
        {
          ...state,
          type: 'Rollout',
          name: r.metadata.name,
          to: rolloutLink(r.metadata.name, r.metadata.namespace),
          message: r.status.message,
        },
      ]
    : [];
};

// attention is what somebody should look at, the worst first.
export const attention = (all: {
  clusters: FleetCluster[];
  shared: FleetCluster[];
  pools: Pool[];
  rollouts: Rollout[];
}) =>
  [
    ...[...all.clusters, ...all.shared].flatMap(ofCluster),
    ...all.pools.flatMap(ofPool),
    ...all.rollouts.flatMap(ofRollout),
  ]
    .map((x, i) => ({ x, i }))
    .sort((a, b) => ranks.indexOf(a.x.tone) - ranks.indexOf(b.x.tone) || a.i - b.i)
    .map(({ x }) => x);
