import { expect } from 'chai';

import {
  atATime,
  connectionForm,
  copied,
  countOf,
  effectOf,
  evaluated,
  evaluatedSettings,
  example,
  fieldChanges,
  fromForm,
  isDuration,
  keeping,
  labelsError,
  partsForm,
  partsOf,
  same,
  shortDuration,
  shrinks,
  sizeFrom,
  sizeInto,
  templateChanges,
  toForm,
  unset,
} from '../pool-edits';
import { lostWith } from '../data';
import type { Plane, PreviewChange, SpecChange, WrittenPool, WrittenTemplate } from '../types';

const t = (s: string) => s;
const template: WrittenTemplate = {
  labels: { region: 'eu' },
  placementLabels: { pool: 'web' },
  spec: {
    blueprintRef: { name: 'edge' },
    shared: { network: { name: 'vpc-eu' }, dns: { name: 'dns' } },
    properties: { cluster: { nodes: 2, version: '1.33' } },
    credential: {
      type: 'credentialProvider',
      credentialProvider: { name: 'vcluster', config: { name: '$(context.cluster.name)' } },
    },
  },
};
const pool: WrittenPool = { replicas: 3, template };

describe('what becomes of clusters with data', () => {
  it('is written only where it is not what KubeVela does by itself', () => {
    const set = { ...pool, deleteData: true, maxHeldReplicas: 2 };
    expect(keeping(set, false, '')).to.eql(pool);
    expect(keeping(pool, true, ' 0 ')).to.eql({ ...pool, deleteData: true, maxHeldReplicas: 0 });
  });
  it('is said of the clusters that a rollout replaces', () => {
    const change = (
      clusters: number,
      deletesData?: boolean,
      what: PreviewChange['what'] = 'replaced'
    ): PreviewChange => ({
      name: 'web',
      blueprint: 'edge',
      clusters,
      what,
      deletesData,
    });
    expect(lostWith([change(2), change(1, false, 'updated')])).to.equal(undefined);
    expect(lostWith([change(2, true), change(1, false, 'updated')])).to.equal('Data on them will be lost.');
    expect(lostWith([change(2, true), change(1)])).to.equal('Data on those whose pool deletes it will be lost.');
  });
});

describe("what changed in a pool's template", () => {
  it('is nothing where only what KubeVela sets by itself is written out', () => {
    const now = {
      ...template,
      namePrefix: 'web',
      spec: { ...template.spec, deletionPolicy: 'detach' as const, probeIntervalSeconds: 30, probeTimeoutSeconds: 10 },
    };
    expect(templateChanges(template, now, 'web', t)).to.eql([]);
  });
  it('names each property of a plane, and what is shared that is new, gone or another', () => {
    const now = {
      ...template,
      spec: {
        ...template.spec,
        shared: { network: { name: 'vpc-us' }, gateway: { name: 'gateway' } },
        properties: { cluster: { nodes: 2, version: '1.34' }, ingress: { ha: true } },
      },
    };
    expect(templateChanges(template, now, 'web', t)).to.eql([
      {
        section: 'shared',
        name: 'network',
        kind: 'changed',
        fields: [{ path: '', kind: 'changed', from: 'vpc-eu', to: 'vpc-us' }],
      },
      { section: 'shared', name: 'dns', kind: 'removed' },
      { section: 'shared', name: 'gateway', kind: 'added' },
      {
        section: 'properties',
        name: 'cluster',
        kind: 'changed',
        fields: [{ path: 'version', kind: 'changed', from: '1.33', to: '1.34' }],
      },
      {
        section: 'properties',
        name: 'ingress',
        kind: 'changed',
        fields: [{ path: 'ha', kind: 'added', from: undefined, to: true }],
      },
    ]);
  });
  it('keeps the settings apart by what they are for', () => {
    const now = {
      ...template,
      namePrefix: 'web-eu',
      labels: { region: 'us', tier: 'production' },
      spec: {
        ...template.spec,
        blueprintRef: { name: 'edge', revision: 'edge-v1.2.0' },
        deletionPolicy: 'orphan' as const,
      },
    };
    expect(templateChanges(template, now, 'web', t).map((c) => c.section)).to.eql([
      'connection',
      'blueprint',
      'namePrefix',
      'labels',
    ]);
  });
  it('does not hold the order of fields against them', () => {
    expect(same({ a: 1, b: [1, { c: 2, d: undefined }] }, { b: [1, { c: 2 }], a: 1 })).to.equal(true);
    expect(same([1, 2], [2, 1])).to.equal(false);
    expect(fieldChanges({ a: [{ b: 1 }] }, { a: [{ b: 2 }] })).to.eql([
      { path: 'a.0.b', kind: 'changed', from: 1, to: 2 },
    ]);
  });
});

describe('what applying a template does to the clusters there are', () => {
  const planes = [
    { name: 'cluster', stage: 'provision' as const, inPlace: { parameters: ['nodes'] } },
    { name: 'ingress', stage: 'deploy' as const },
  ];
  const set = (name: string, path: string): SpecChange => ({
    section: 'properties',
    name,
    kind: 'changed',
    fields: [{ path, kind: 'changed' }],
  });
  const of = (...changes: SpecChange[]) => effectOf(changes, planes);
  it('replaces them where a Provision plane cannot take the change in place', () => {
    expect(of(set('cluster', 'version'))).to.equal('replaced');
    expect(of(set('cluster', 'nodes'), set('cluster', 'version'))).to.equal('replaced');
    expect(of({ section: 'blueprint', kind: 'changed' })).to.equal('replaced');
    expect(of({ section: 'labels', kind: 'changed' }, set('ingress', 'ha'))).to.equal('replaced');
  });
  it('updates them for a Deploy plane, or what is marked as in place', () => {
    expect(of(set('ingress', 'ha'))).to.equal('updated');
    expect(of(set('cluster', 'nodes'))).to.equal('updated');
    expect(of(set('cluster', 'nodes.max'))).to.equal('updated');
    expect(of({ section: 'shared', name: 'dns', kind: 'added' })).to.equal('updated');
  });
  it('does not say which where that is not known', () => {
    expect(of({ section: 'shared', name: 'dns', kind: 'removed' })).to.equal('either');
    expect(effectOf([set('ingress', 'ha')], undefined)).to.equal('either');
  });
  it('leaves them where only the names of new ones change', () => {
    expect(of({ section: 'namePrefix', kind: 'changed' })).to.equal('none');
    expect(of()).to.equal('none');
  });
});

describe('what can be set on the planes of a blueprint', () => {
  const plane = (name: string, ...parameters: Array<[string, boolean]>) =>
    ({
      metadata: { name },
      revisions: ['2.0.0', '1.0.0'].map((v) => ({
        name: `${name}-v${v}`,
        spec: {
          components: [],
          parameters: parameters.map(([n, required]) => ({ name: n, type: 'string', required })),
        },
      })),
    } as unknown as Plane);
  const parts = partsOf(
    {
      planes: [
        { name: 'cluster', stage: 'provision', ref: { name: 'k3s', revision: 'k3s-v1.0.0' }, settings: { region: 1 } },
        { name: 'ingress', ref: { name: 'ingress' }, dependsOn: ['cluster'] },
        { name: 'gone', ref: { name: 'gone' } },
      ],
    },
    [plane('k3s', ['region', true], ['version', true]), plane('ingress', ['host', true], ['class', false])]
  );
  it('goes by the version the blueprint has, or the newest', () => {
    expect(parts.map((p) => [p.name, p.stage, p.revision])).to.eql([
      ['cluster', 'provision', 'k3s-v1.0.0'],
      ['ingress', 'deploy', 'ingress-v2.0.0'],
      ['gone', 'deploy', undefined],
    ]);
  });
  it('says what is needed and not set, but for what the blueprint sets', () => {
    expect(unset(parts)).to.eql(['cluster: version', 'ingress: host']);
    expect(unset(parts, { cluster: { version: '1.33' }, ingress: { host: '' } })).to.eql(['ingress: host']);
  });
  it('is one form, which reads back as properties by plane', () => {
    expect(partsForm(parts).map((f) => f.jsonKey)).to.eql(['cluster/version', 'ingress/host', 'ingress/class']);
    const properties = { cluster: { version: '1.33' }, ingress: { host: 'a', class: 'b' } };
    expect(fromForm(toForm(properties))).to.eql(properties);
    expect(fromForm({ 'cluster/version': '', 'ingress/host': 'a' })).to.eql({ ingress: { host: 'a' } });
    expect(fromForm({ 'cluster/version': undefined })).to.equal(undefined);
  });
});

describe('the size of a pool', () => {
  const auto = (minReplicas: number, maxReplicas: number): WrittenPool => ({
    template,
    autoscaling: { minReplicas, maxReplicas, metrics: [] },
  });
  it('keeps how long autoscaling waits where a size does not say', () => {
    const was: WrittenPool = {
      ...pool,
      replicas: undefined,
      autoscaling: { minReplicas: 1, maxReplicas: 3, metrics: [], scaleUpAfter: '1m0s', scaleDownAfter: '5m0s' },
    };
    const size = { ...sizeFrom(was), max: 4 };
    expect(sizeInto(was, size).autoscaling).to.eql({ ...was.autoscaling, maxReplicas: 4 });
    const after = { scaleUpAfter: '0s', scaleDownAfter: '10m' };
    expect(sizeInto(was, size, after).autoscaling).to.eql({ ...was.autoscaling, maxReplicas: 4, ...after });
  });
  it('shrinks where it can come to have fewer clusters', () => {
    expect(shrinks(pool, { ...pool, replicas: 2 }, 3)).to.equal(true);
    expect(shrinks(pool, { ...pool, replicas: 4 }, 3)).to.equal(false);
    expect(shrinks(pool, auto(2, 6), 3)).to.equal(true);
    expect(shrinks(pool, auto(3, 6), 3)).to.equal(false);
    expect(shrinks(auto(2, 6), auto(2, 5), 3)).to.equal(true);
    expect(shrinks(auto(2, 6), { ...pool, replicas: 4 }, 5)).to.equal(true);
    expect(shrinks(auto(2, 6), { ...pool, replicas: 5 }, 5)).to.equal(false);
  });
  it('is replaced as many at a time as its limits come to', () => {
    expect(atATime({})).to.equal(1);
    expect(atATime({ updateStrategy: { maxSurge: 2, maxUnavailable: 1 } })).to.equal(3);
    expect(atATime({ updateStrategy: { maxSurge: 0, maxUnavailable: 0 } })).to.equal(1);
    expect(atATime({ updateStrategy: { maxSurge: '25%' } })).to.equal(undefined);
  });
});

describe('what is typed for a pool', () => {
  it('reads durations and counts', () => {
    expect(['10m0s', '1h0m0s', '1h30m0s', '45s'].map(shortDuration)).to.eql(['10m', '1h', '1h30m', '45s']);
    expect(['10m', '1h30m', '90s'].every(isDuration)).to.equal(true);
    expect(['', '10', '5 minutes'].some(isDuration)).to.equal(false);
    expect([countOf('2'), countOf(' 25% '), countOf('a few'), countOf('-1')]).to.eql([2, '25%', undefined, undefined]);
  });
  it('checks labels', () => {
    expect(
      labelsError([
        ['region', 'eu'],
        ['example.com/tier', ''],
      ])
    ).to.equal(undefined);
    expect(
      labelsError([
        ['region', 'eu'],
        ['region', 'us'],
      ])
    ).to.equal('A label can only be set once');
    ['a b', '-a', 'a/b/c', ''].forEach((k) => expect(labelsError([[k, 'x']]), k).to.be.a('string'));
    expect(labelsError([['region', '$(context.pool.name)']])).to.be.a('string');
  });
  it('shows a value as one cluster has it, where all that it reads is known', () => {
    const known = example('web', 'web-7f3ka', { region: 'eu' });
    expect(evaluated('vcluster-$(context.cluster.name)', known)).to.equal('vcluster-web-7f3ka');
    expect(evaluated('$( context.cluster.labels.region )-$(context.pool.name)', known)).to.equal('eu-web');
    expect(evaluated('$(component.cluster.endpoint)', known)).to.equal(undefined);
  });
});

describe('a new pool', () => {
  it('copies all but the name of the first', () => {
    const from = { ...pool, drainTimeout: '2m', template: { ...template, namePrefix: 'web-eu' } };
    const now = copied(from, 'web', 'web-us');
    expect(now.template.placementLabels).to.eql({ pool: 'web-us' });
    expect(now.template.labels).to.eql({ region: 'eu' });
    expect(now.template).to.not.have.property('namePrefix');
    expect(now.drainTimeout).to.equal('2m');
    expect(from.template.placementLabels).to.eql({ pool: 'web' });
  });
  it('has a form for what a credential provider registered', () => {
    const field = (jsonKey: string, required: boolean) =>
      ({ jsonKey, label: jsonKey, sort: 100, uiType: 'Input', validate: { required } } as any);
    const vcluster = { name: 'vcluster', settings: [field('name', true), field('server', false)] };
    expect(connectionForm(vcluster, { name: 'a' })).to.equal(vcluster.settings);
    expect(connectionForm(vcluster, { name: 'a' }, true)?.map((p) => p.validate?.required)).to.deep.equal([
      false,
      false,
    ]);
    expect(connectionForm(vcluster, { region: 'eu' })).to.equal(undefined);
    expect(connectionForm({ name: 'any', settings: null })).to.equal(undefined);
    expect(connectionForm(undefined, { name: 'a' })).to.equal(undefined);
    expect(connectionForm({ name: 'none', settings: [] })).to.deep.equal([]);
  });

  it('says what settings are for one cluster', () => {
    const known = example('web', 'web-1');
    expect(
      evaluatedSettings(
        {
          name: '$(context.cluster.name)',
          plain: 'x',
          port: 1,
          ca: '$(component.a.ca)',
          proxy: { hosts: ['$(context.pool.name).io'] },
        },
        known
      )
    ).to.deep.equal([
      ['name', 'web-1'],
      ['proxy.hosts.0', 'web.io'],
    ]);
  });
});
