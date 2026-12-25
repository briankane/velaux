import { expect } from 'chai';

import type { TreeNode } from '../../../components/TreeGraph/interface';
import { clusterTree, fleetTree, resourceTree } from '../maps';
import { chainOf, clusterState, nested, nestedSpec } from '../model';
import type { Blueprint, ClusterMap, FleetCluster, PlaneResource, RequirementStatus, Rollout } from '../types';

const cluster = (
  name: string,
  planes: Array<[string, string[]]>,
  requirements: RequirementStatus[] = []
): FleetCluster => ({
  metadata: { name, creationTimestamp: '' },
  spec: { blueprintRef: { name: 'b' } },
  status: {
    dispatchedRevision: 'b-v1.0.0',
    connection: 'Connected',
    health: { status: 'Healthy' },
    planes: planes.map(([n]) => ({ name: n, revision: `${n}-v1.0.0`, phase: 'Healthy' })),
    requirements,
  },
  blueprint: { planes: planes.map(([n, dependsOn]) => ({ name: n, ref: { name: n }, dependsOn })) },
});
const met = (name: string, ...clusters: string[]) => ({
  name,
  revision: 'b-v1.0.0',
  blueprint: name,
  version: '>=1.0.0',
  met: true,
  clusters: clusters.map((c) => ({ name: c })),
});

const map: ClusterMap = {
  clusters: [
    cluster('alone', []),
    cluster('data', [
      ['net', []],
      ['postgres', ['net']],
    ]),
    cluster(
      'llm',
      [
        ['net', []],
        ['serve', ['net']],
      ],
      [met('db', 'data')]
    ),
    cluster('apps', [['run', []]], [met('models', 'llm'), met('db', 'data')]),
  ],
  flows: [
    {
      from: { of: 'data', plane: 'postgres' },
      to: { of: 'llm', plane: 'serve' },
      items: [{ read: 'db.planes.postgres.host', property: 'host', value: 'pg' }],
    },
    {
      from: { of: 'llm', plane: 'serve' },
      to: { of: 'apps', plane: 'run' },
      items: [{ read: 'models.planes.serve.url', property: 'url' }],
    },
  ],
};

// lines are what a tree's labels join, as from>to:how many values pass.
const lines = (root: TreeNode) =>
  (root.detached || [])
    .filter((n) => n.flow)
    .map((n) => `${n.flow!.from.name}>${n.flow!.to.name}:${n.flow!.items.length}`)
    .sort();
const names = (nodes?: TreeNode[]) => (nodes || []).filter((n) => !n.flow).map((n) => n.resource.name);

describe('the cluster graph', () => {
  it('puts a cluster after those it requires, and those that others require first under the hub', () => {
    const root = fleetTree(map);
    expect(names(root.leafNodes)).to.eql(['data', 'alone']);
    expect(names(root.detached)).to.eql(['llm', 'apps']);
    expect(lines(root)).to.eql(['data>apps:0', 'data>llm:1', 'llm>apps:1']);
  });

  it('draws one cluster by its planes, between the clusters it requires and those that require it', () => {
    const root = clusterTree(map, 'llm')!;
    expect(names(root.leafNodes)).to.eql(['net']);
    expect(names(root.detached).sort()).to.eql(['apps', 'data', 'serve']);
    expect(lines(root)).to.eql(['data>serve:1', 'net>serve:0', 'serve>apps:1']);
  });

  it('shows a requirement that no cluster meets, and the cluster as waiting for it', () => {
    const waiting = cluster(
      'new',
      [['net', []]],
      ['b-v2.0.0', 'b-v2.1.0'].map((revision) => ({
        name: 'db',
        revision,
        blueprint: 'persistence',
        version: '>=2.0.0',
        met: false,
      }))
    );
    const root = clusterTree({ clusters: [waiting], flows: [] }, 'new')!;
    expect(lines(root)).to.eql(['persistence>new:0']);
    expect(clusterState(waiting).label).to.equal('Waiting');
  });

  it('is nothing for a cluster that is not on it', () => {
    expect(clusterTree(map, 'gone')).to.equal(undefined);
  });
});

describe('the resource graph', () => {
  const made = (plane: string, name: string, more?: Partial<PlaneResource>): PlaneResource => {
    const is = { apiVersion: 'v1', kind: 'ConfigMap', name, cluster: 'data' };
    return { ...is, plane, component: 'c', resourceTree: is, ...more };
  };

  it('keeps each resource under the plane that made it, and a plane that made none', () => {
    const root = resourceTree(map.clusters[1], [made('postgres', 'api')]);
    expect(names(root.leafNodes)).to.eql(['net', 'postgres']);
    expect(names(root.leafNodes![0].leafNodes)).to.eql([]);
    expect(names(root.leafNodes![1].leafNodes)).to.eql(['api']);
  });

  it('says which are gone, and which could not be read', () => {
    const root = resourceTree(map.clusters[1], [
      made('net', 'there'),
      made('net', 'gone', { missing: true }),
      made('net', 'hidden', { unread: true }),
    ]);
    expect(root.leafNodes![0].leafNodes!.map((n) => n.resource.healthStatus?.reason)).to.eql([
      undefined,
      'Missing',
      'Unread',
    ]);
  });
});

describe('a rollout of rollouts', () => {
  const b = (name: string, ...requires: string[]): Blueprint => ({
    metadata: { name, creationTimestamp: '' },
    latest: `${name}-v1.0.0`,
    revisions: [
      {
        name: `${name}-v1.0.0`,
        version: 'v1.0.0',
        created: '',
        spec: { planes: [], requires: requires.map((r) => ({ name: r, blueprint: r, version: '*' })) },
      },
    ],
    clusters: [],
  });

  it('starts each blueprint after those it requires, whatever order they were picked in', () => {
    const steps = chainOf([
      { b: b('apps', 'llm', 'data') },
      { b: b('llm', 'data'), strategy: 'canary' },
      { b: b('data') },
    ]);
    expect(steps.map((s) => s.name)).to.eql(['data', 'llm', 'apps']);
    expect(steps[1].properties).to.eql({ blueprint: 'llm', strategy: 'canary' });
  });

  it('draws the steps of each rollout inside the step that starts it', () => {
    const step = { name: 'all', type: 'roll-clusters' };
    const child = (name: string) =>
      ({
        metadata: { name: `r-${name}` },
        parent: { name: 'r', step: name },
        spec: { targetBlueprint: { name } },
        status: { steps: [step] },
      } as unknown as Rollout);
    const r = {
      metadata: { name: 'r' },
      spec: {},
      status: { steps: ['data', 'llm'].map((name) => ({ name, type: 'start-cluster-rollout' })) },
      rollouts: [child('data'), child('llm')],
    } as unknown as Rollout;
    expect(nested(r).map((s) => [s.type, s.subSteps?.map((x) => x.id)])).to.eql([
      ['step-group', ['r-data/all']],
      ['step-group', ['r-llm/all']],
    ]);
    expect(nestedSpec(r).map((s) => s.subSteps)).to.eql([[step], [step]]);
  });
});
