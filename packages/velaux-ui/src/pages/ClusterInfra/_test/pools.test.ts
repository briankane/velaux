import { expect } from 'chai';

import {
  atATime,
  connectionForm,
  copied,
  countOf,
  evaluated,
  evaluatedSettings,
  example,
  fieldChanges,
  isDuration,
  labelsError,
  missing,
  same,
  shortDuration,
  shrinks,
  templateChanges,
} from '../pool-edits';
import type { WrittenPool, WrittenTemplate } from '../types';

const t = (s: string) => s;
const template: WrittenTemplate = {
  labels: { region: 'eu' },
  placementLabels: { pool: 'web' },
  components: [
    { name: 'access', type: 'k8s-objects' },
    {
      name: 'cluster',
      type: 'helmchart',
      dependsOn: ['access'],
      properties: { chart: { version: '0.37.0' }, values: { nodes: 2 } },
    },
  ],
  spec: {
    blueprintRef: { name: 'edge' },
    credential: {
      type: 'credentialProvider',
      credentialProvider: { name: 'vcluster', config: { name: '$(context.cluster.name)' } },
    },
  },
};
const pool: WrittenPool = { replicas: 3, template };

describe("what changed in a pool's template", () => {
  it('is nothing where only what KubeVela sets by itself is written out', () => {
    const now = {
      ...template,
      namePrefix: 'web',
      spec: { ...template.spec, deletionPolicy: 'detach' as const, probeIntervalSeconds: 30, probeTimeoutSeconds: 10 },
    };
    expect(templateChanges(template, now, 'web', t)).to.eql([]);
  });
  it('names each value of a component, and what is new and gone', () => {
    const now = {
      ...template,
      components: [
        { ...template.components[1], properties: { chart: { version: '0.38.1' }, values: { nodes: 2, ha: true } } },
        { name: 'dns', type: 'k8s-objects' },
      ],
    };
    expect(templateChanges(template, now, 'web', t)).to.eql([
      { section: 'components', name: 'access', kind: 'removed' },
      {
        section: 'components',
        name: 'cluster',
        kind: 'changed',
        fields: [
          { path: 'properties.chart.version', kind: 'changed', from: '0.37.0', to: '0.38.1' },
          { path: 'properties.values.ha', kind: 'added', from: undefined, to: true },
        ],
      },
      { section: 'components', name: 'dns', kind: 'added' },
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

describe('the size of a pool', () => {
  const auto = (minReplicas: number, maxReplicas: number): WrittenPool => ({
    template,
    autoscaling: { minReplicas, maxReplicas, metrics: [] },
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
  it('needs a component and a way in', () => {
    expect(missing(template)).to.eql([]);
    expect(missing({ components: [], spec: {} })).to.have.length(2);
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
