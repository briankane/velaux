import { expect } from 'chai';

import {
  assigned,
  stepsOf,
  waitingIn,
  workflowOver,
  clusterState,
  firingState,
  lost,
  replacement,
  rolloutState,
  isOver,
  isBeingMade,
  placeLink,
  progress,
  readiness,
  targeting,
  breaksOf,
  lostBy,
  refusedFor,
  planeChanges,
  requirementState,
  revisionOn,
  settingsNamed,
  spreadOf,
  unmet,
  unready,
  versionOf,
} from '../model';
import type { Blueprint, BlueprintPlane, BlueprintRef, FleetCluster, Pool, RequirementStatus } from '../types';

const plane = (name: string, version: string, extra?: Partial<BlueprintPlane>): BlueprintPlane => ({
  name,
  ref: { name, revision: `${name}-v${version}` },
  ...extra,
});
const kinds = (from: BlueprintPlane[] | undefined, to: BlueprintPlane[]) =>
  planeChanges(from && { planes: from }, { planes: to }).map((c) => `${c.name}:${c.kind}`);

describe('planeChanges', () => {
  it('tells a plane that came, went, changed version, changed settings, or stayed', () => {
    expect(
      kinds(
        [plane('net', '1.0.0'), plane('dns', '1.0.0'), plane('old', '1.0.0'), plane('log', '1.0.0')],
        [
          plane('net', '1.1.0'),
          plane('dns', '1.0.0', { settings: { ttl: 2 } }),
          plane('new', '1.0.0'),
          plane('log', '1.0.0'),
        ]
      )
    ).to.eql(['net:version', 'dns:settings', 'new:added', 'log:same', 'old:removed']);
  });

  it('sees a plane swapped for another, or put after another, under one name', () => {
    expect(
      kinds([plane('net', '1.0.0')], [plane('net', '1.0.0', { ref: { name: 'x', revision: 'net-v1.0.0' } })])
    ).to.eql(['net:settings']);
    expect(
      kinds(
        [plane('a', '1.0.0'), plane('b', '1.0.0')],
        [plane('a', '1.0.0'), plane('b', '1.0.0', { dependsOn: ['a'] })]
      )
    ).to.eql(['a:same', 'b:settings']);
  });

  it('does not count the order dependencies are written in', () => {
    const both = [plane('a', '1.0.0'), plane('b', '1.0.0')];
    expect(
      kinds(
        [...both, plane('c', '1.0.0', { dependsOn: ['a', 'b'] })],
        [...both, plane('c', '1.0.0', { dependsOn: ['b', 'a'] })]
      )
    ).to.eql(['a:same', 'b:same', 'c:same']);
  });

  it('has every plane as added where there is nothing before', () => {
    expect(kinds(undefined, [plane('a', '1.0.0')])).to.eql(['a:added']);
  });
});

describe('a rollout being undone', () => {
  it('is on its way, and not over', () => {
    expect(rolloutState('RollingBack').label).to.equal('Rolling Back');
    expect(isOver({ metadata: { name: 'r' }, spec: {}, status: { phase: 'RollingBack' } })).to.equal(false);
  });
});

describe('what a new rollout is for', () => {
  it('is a blueprint of its own, or a list of them', () => {
    const [a, b] = [{ name: 'a', revision: 'a-v1.0.0' }, { name: 'b' }];
    expect(targeting([a])).to.eql({ targetBlueprint: a });
    expect(targeting([a, b])).to.eql({ targetBlueprints: [a, b] });
  });

  it('offers to go on only where KubeVela refused for what would be lost', () => {
    expect(refusedFor({ BusinessCode: 34038, Message: 'eu needs data 1.x' })).to.equal('eu needs data 1.x');
    expect(refusedFor({ BusinessCode: 34003, Message: 'not permitted' })).to.equal(undefined);
    expect(refusedFor(undefined)).to.equal(undefined);
  });

  it('breaks what the versions chosen break, whichever blueprint it is of', () => {
    const b = (name: string, cluster: string) => ({
      metadata: { name },
      clusters: [],
      revisions: ['1', '2'].map((v) => ({
        name: `${name}-v${v}`,
        version: `v${v}`,
        created: '',
        spec: { planes: [] },
        breaks: v === '1' ? [{ cluster, blueprint: 'apps', version: '>=2' }] : undefined,
      })),
    });
    const picked = [
      { b: b('data', 'eu'), revision: 'data-v1' },
      { b: b('llm', 'us'), revision: 'llm-v1' },
      { b: b('edge', 'ap'), revision: 'edge-v2' },
    ];
    expect(breaksOf(picked).map((x) => `${x.cluster}:${x.of}`)).to.eql(['eu:data', 'us:llm']);
    expect(lostBy(undefined, picked), 'until the preview is there').to.eql(breaksOf(picked));
    expect(lostBy({ changes: [] }, picked), 'the preview is newer').to.eql([]);
    const [lost] = lostBy({ changes: [], breaks: [{ cluster: 'eu', requires: 'data', version: '<2' }] }, picked);
    expect(`${lost.cluster}:${lost.of}:${lost.version}`).to.equal('eu:data:<2');
  });
});

describe('versionOf', () => {
  it('keeps what is after the name, pre-releases too', () => {
    expect(versionOf('production-v2.5.0')).to.equal('v2.5.0');
    expect(versionOf('production-v2.5.0-rc.1')).to.equal('v2.5.0-rc.1');
    expect(versionOf(undefined)).to.equal('');
  });
});

describe('the version a cluster is on', () => {
  const on = (blueprintRef?: BlueprintRef, at?: BlueprintRef, dispatchedRevision?: string) => {
    const c = {
      metadata: { name: 'eu' },
      spec: { blueprintRef },
      status: { assignedBlueprint: at, dispatchedRevision },
    } as FleetCluster;
    return [revisionOn(c), assigned(c)];
  };

  it('is what it was last sent, though it is to go to another', () => {
    expect(on({ name: 'llm' }, { name: 'llm', revision: 'llm-v2.0.0' }, 'llm-v1.0.0')).to.eql([
      'llm-v1.0.0',
      'llm-v2.0.0',
    ]);
    expect(on({ name: 'llm', revision: 'llm-v3.0.0' }, { name: 'llm', revision: 'llm-v2.0.0' }, 'llm-v2.0.0')).to.eql([
      'llm-v2.0.0',
      'llm-v3.0.0',
    ]);
  });

  it('is not one of the blueprint it followed before', () => {
    expect(on({ name: 'llm' }, { name: 'edge', revision: 'edge-v1.0.0' }, 'edge-v1.0.0')).to.eql([
      undefined,
      undefined,
    ]);
    expect(on(undefined, { name: 'edge', revision: 'edge-v1.0.0' }, 'edge-v1.0.0')).to.eql([undefined, undefined]);
  });
});

describe('what a cluster requires', () => {
  const need = (revision: string, met: boolean): RequirementStatus => ({
    name: 'db',
    revision,
    blueprint: 'persistence',
    version: '*',
    met,
  });
  const cluster = (...requirements: RequirementStatus[]): FleetCluster => ({
    metadata: { name: 'eu' },
    spec: { blueprintRef: { name: 'llm' } },
    status: { connection: 'Connected', health: { status: 'Healthy' }, dispatchedRevision: 'llm-v1.0.0', requirements },
  });

  it('holds back the version it goes to, not the one it is on', () => {
    const waiting = cluster(need('llm-v1.0.0', true), need('llm-v2.0.0', false));
    expect(clusterState(waiting).label).to.equal('Waiting');
    expect(unmet(waiting).map((r) => r.revision)).to.eql(['llm-v2.0.0']);
    expect(waiting.status.requirements!.map((r) => requirementState(waiting, r).of)).to.eql(['Current', 'Next']);
    expect(waiting.status.requirements!.map((r) => requirementState(waiting, r).label)).to.eql(['Met', 'Waiting']);
  });

  it('is lost once others no longer meet it, and the cluster runs on', () => {
    const c = cluster(need('llm-v1.0.0', false));
    expect(clusterState(c).label).to.equal('Healthy');
    expect(unmet(c)).to.eql([]);
    expect(lost(c).map((r) => requirementState(c, r).label)).to.eql(['No Longer Met']);
  });
});

describe('settingsNamed', () => {
  it('names the settings, and says which differ, without the numbers', () => {
    const before = { planes: [plane('db', '1.0.0', { settings: { size: 1, password: 1 } }), plane('net', '1.0.0')] };
    const after = {
      planes: [
        plane('db', '1.0.0', { settings: { size: 1, password: 2, region: 1 } }),
        plane('net', '1.0.0', { settings: { mtu: 1 } }),
      ],
    };
    expect(settingsNamed(after, before).planes.map((p) => p.settings)).to.eql([
      ['password (changed)', 'region', 'size'],
      ['mtu'],
    ]);
    expect(settingsNamed(before).planes.map((p) => p.settings)).to.eql([['password', 'size'], undefined]);
  });
});

describe('firingState', () => {
  const c = {
    metadata: { name: 'a' },
    spec: {},
    status: { operations: { done: 'Succeeded', bad: 'Failed' } },
  } as FleetCluster;
  const at = '2026-12-25T02:00:00Z';
  it('is how the Operation stands, which may have failed after it started', () => {
    expect(firingState(c, { time: at, result: 'Started', operation: 'done' })).to.eql({
      tone: 'healthy',
      label: 'Succeeded',
    });
    expect(firingState(c, { time: at, result: 'Started', operation: 'bad' })).to.eql({
      tone: 'failed',
      label: 'Failed',
    });
  });
  it('is only that it started where the Operation is gone or may not be seen', () => {
    const started = { tone: 'neutral', label: 'Started' };
    expect(firingState(c, { time: at, result: 'Started', operation: 'gone' })).to.eql(started);
    expect(firingState({ ...c, status: {} }, { time: at, result: 'Started', operation: 'done' })).to.eql(started);
  });
  it('tells one that could not start from one that was skipped while the last still ran', () => {
    expect(firingState(c, { time: at, result: 'Failed' }).label).to.equal('Not Started');
    expect(firingState(c, { time: at, result: 'Skipped', operation: 'done' }).label).to.equal('Skipped');
  });
});

describe('spreadOf', () => {
  const revision = (v: string) => ({ name: `b-v${v}`, version: v, created: '', spec: { planes: [] } });
  const on = (clusters: Blueprint['clusters']) =>
    spreadOf({ metadata: { name: 'b' }, latest: 'b-v3', revisions: ['3', '2', '1'].map(revision), clusters }).map(
      (x) => `${x.revision?.version || 'none'}:${x.clusters.map((c) => c.name)}`
    );
  it('has the newest version even with no clusters, and no other that has none', () => {
    expect(on([{ name: 'a', revision: 'b-v1' }])).to.eql(['3:', '1:a']);
  });
  it('does not lose a cluster that is on no version of the blueprint yet', () => {
    expect(on([{ name: 'a', revision: 'b-v3' }, { name: 'new' }, { name: 'odd', revision: 'c-v1' }])).to.eql([
      '3:a',
      'none:new,odd',
    ]);
  });
});

describe('replacement', () => {
  const pool = (updateStrategy: Pool['spec']['updateStrategy'], outdatedReplicas?: number): Pool => ({
    metadata: { name: 'web' },
    spec: { updateStrategy, template: { spec: {} } },
    status: { replicas: 3, readyReplicas: 3, desiredReplicas: 3, outdatedReplicas },
  });
  it('is one extra and none unavailable, unless the pool says', () => {
    const extra = (value: string) => ({ label: 'extra', value });
    const missing = (value: string) => ({ label: 'unavailable', value });
    expect(replacement(pool(undefined))).to.eql({ byHand: false, bounds: [extra('1')], left: undefined });
    const both = replacement(pool({ type: 'RollingUpdate', maxSurge: '100%', maxUnavailable: 2 }));
    expect(both.bounds).to.eql([extra('100%'), missing('2')]);
    expect(replacement(pool({ maxSurge: '0%', maxUnavailable: '25%' })).bounds).to.eql([missing('25%')]);
  });
  it('says what is left to replace, or stays as it is', () => {
    expect(replacement(pool(undefined, 2)).left).to.eql({ tone: 'progressing', label: 'to Replace' });
    expect(replacement(pool({ type: 'OnDelete' }, 2)).left).to.eql({ tone: 'neutral', label: 'Outdated' });
  });
});

describe('shared infrastructure', () => {
  it('has a page of its own, by its namespace', () => {
    expect(placeLink({ name: 'web' }, 'platform')).to.equal('/clusters/web');
    expect(placeLink({ name: 'vpc', kind: 'SharedInfrastructure' }, 'platform')).to.equal(
      '/shared-infrastructure/platform/vpc'
    );
  });

  it('holds a cluster back until it is ready', () => {
    const use = (infrastructure: string, ready: boolean) => ({ name: infrastructure, infrastructure, ready });
    const c: FleetCluster = {
      metadata: { name: 'eu' },
      spec: { blueprintRef: { name: 'llm' } },
      status: { connection: 'Connected', shared: [use('dns', true), use('vpc', false)] },
    };
    expect(unready(c).map((s) => s.infrastructure)).to.eql(['vpc']);
    expect(clusterState(c).label).to.equal('Waiting');
  });

  it('is pending until it is first set up, not connected', () => {
    const c: FleetCluster = {
      kind: 'SharedInfrastructure',
      metadata: { name: 'vpc' },
      spec: {},
      status: { connection: 'Connected' },
    };
    expect(clusterState(c).label).to.equal('Pending');
  });
});

describe('a cluster that is being made', () => {
  const c = (connection?: 'Connected' | 'Disconnected' | 'Unknown', mode?: 'connect' | 'provision'): FleetCluster => ({
    metadata: { name: 'eu' },
    spec: { mode },
    status: { connection },
  });
  it('is one that KubeVela provisions and has not reached yet', () => {
    expect([c(undefined, 'provision'), c('Unknown', 'provision')].every(isBeingMade)).to.equal(true);
    expect([c('Connected', 'provision'), c('Disconnected', 'provision'), c('Unknown')].some(isBeingMade)).to.equal(
      false
    );
    expect(clusterState(c(undefined, 'provision')).label).to.equal('Provisioning');
  });
  it('is counted by how far it has come, without those that leave', () => {
    const phases = ['Ready', 'Joining', 'Creating', 'Leaving'] as const;
    const status = (desiredReplicas: number) => ({
      status: { desiredReplicas, members: phases.map((phase) => ({ name: phase, phase })) },
    });
    expect(progress(status(3) as unknown as Pool)).to.eql({ all: 3, made: 2, ready: 1 });
    expect(progress(status(5) as unknown as Pool).all).to.equal(5);
  });
});

describe('the workflow of a plane', () => {
  const step = (name: string, phase: string) => ({ id: `id-${name}`, name, type: 'apply-component', phase } as any);
  const run = (extra: object) => ({ mode: 'DAG', suspend: false, steps: [], spec: [], ...extra });

  it('shows the steps that are still to come after those the run has reached', () => {
    const w = run({
      steps: [step('a', 'succeeded')],
      spec: [
        { name: 'a', type: 'apply-component' },
        { name: 'b', type: 'apply-component' },
      ],
    });
    expect(stepsOf(w).map((s) => [s.id, s.phase])).to.eql([
      ['id-a', 'succeeded'],
      ['b', undefined],
    ]);
  });

  it('finds the step that waits, in a group too', () => {
    const group = { ...step('group', 'running'), subSteps: [step('approve', 'suspending')] };
    expect(waitingIn(run({ steps: [step('a', 'succeeded'), group] }))?.name).to.equal('approve');
    expect(waitingIn(run({ steps: [step('a', 'running')] }))).to.equal(undefined);
  });

  it('is over once it has ended or stopped', () => {
    expect(['executing', 'suspending', 'succeeded', 'terminated'].map((phase) => workflowOver(run({ phase })))).to.eql([
      false,
      false,
      true,
      true,
    ]);
    expect(workflowOver(run({ endTime: '2026-12-25T00:00:00Z' }))).to.equal(true);
  });
});

describe('readiness', () => {
  const pool = (spec: Partial<Pool['spec']>, status: Partial<Pool['status']>) => readiness({ spec, status } as Pool);
  it('is of the size asked for until the pool says how many it is to have', () => {
    expect(pool({ replicas: 2 }, { readyReplicas: 0, desiredReplicas: 0 })).to.eql({ ready: 0, wanted: 2 });
    expect(pool({ autoscaling: { minReplicas: 3, maxReplicas: 9 } }, {})).to.eql({ ready: 0, wanted: 3 });
    expect(pool({ replicas: 2 }, { readyReplicas: 4, desiredReplicas: 5 })).to.eql({ ready: 4, wanted: 5 });
  });
  it('wants none of a pool of no clusters', () => {
    expect(pool({ replicas: 0 }, { readyReplicas: 0, desiredReplicas: 0 }).wanted).to.equal(0);
  });
});
