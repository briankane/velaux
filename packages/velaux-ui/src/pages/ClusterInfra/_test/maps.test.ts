import { expect } from 'chai';

import type { TreeNode } from '../../../components/TreeGraph/interface';
import { blueprintTree, clusterTree, fleetTree, planeTree, poolTree, resourceTree } from '../maps';
import { clusterState } from '../model';
import type { ClusterMap, FleetCluster, PlaneResource, Pool, RequirementStatus } from '../types';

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

  it('draws shared infrastructure as itself, before the clusters that use it', () => {
    const vpc: FleetCluster = { ...cluster('vpc', []), spec: {}, blueprint: undefined, kind: 'SharedInfrastructure' };
    vpc.metadata.namespace = 'platform';
    const user = cluster('web', [['net', []]]);
    user.status.shared = [{ name: 'network', infrastructure: 'vpc', ready: true }];
    const read = { read: 'shared.network.vpcId', property: 'vpcId' };
    const all = {
      clusters: [user, vpc],
      flows: [{ from: { of: 'vpc', plane: 'plane' }, to: { of: 'web', plane: 'net' }, items: [read] }],
    };
    const root = fleetTree(all);
    expect(names(root.leafNodes)).to.eql(['vpc']);
    expect(lines(root)).to.eql(['vpc>web:1']);
    expect(root.leafNodes![0].spoke).to.include({ shared: true, to: '/shared-infrastructure/platform/vpc/graph' });
    const own = clusterTree(all, 'vpc')!;
    expect(own.resource.kind).to.equal('SharedInfrastructure');
    expect(lines(own)).to.eql(['vpc>web:1']);
    expect(lines(clusterTree(all, 'web')!)).to.eql(['vpc>net:1']);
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

describe('blueprintTree', () => {
  it('draws a blueprint once, with every range it is required in', () => {
    const requires = ['>=1.0.0', '>=1.2.0'].map((version, i) => ({ name: `db${i}`, blueprint: 'data', version }));
    const r = { name: 'llm-v1.0.0', version: '1.0.0', created: '', spec: { planes: [], requires } };
    const root = blueprintTree({ metadata: { name: 'llm' }, revisions: [r], clusters: [] }, r);
    const drawn = (root.detached || []).filter((n) => n.nodeType === 'spoke');
    expect(drawn.map((n) => `${n.resource.name} ${n.spoke?.line}`)).to.eql(['data >=1.0.0, >=1.2.0']);
    expect(root.spoke?.line).to.equal('v1.0.0');
  });
});

describe('A pool on the graph', () => {
  const pool = {
    metadata: { name: 'models', creationTimestamp: '' },
    spec: {},
    status: {
      members: [
        { name: 'llm', phase: 'Ready' },
        { name: 'llm-new', phase: 'Creating', message: 'not connected' },
      ],
    },
  } as unknown as Pool;
  const root = poolTree(pool, map);

  it('leads to its members, one that is not a cluster yet too', () => {
    expect(root.leafNodes?.map((n) => n.resource.name)).to.deep.equal(['llm', 'llm-new']);
    expect(root.leafNodes?.[1].spoke?.message).to.equal('not connected');
  });

  it('shows what its members require, and no other cluster', () => {
    const names = (root.detached || []).map((n) => n.resource?.name);
    expect(names).to.include('data');
    expect(names).to.not.include('apps');
    expect(names).to.not.include('alone');
  });
});

describe('the graph of a plane', () => {
  const components = [
    { name: 'crds', type: 'k8s-objects', phase: 'Healthy' as const },
    { name: 'gateway', type: 'helmchart', dependsOn: ['crds'], phase: 'Progressing' as const, message: '1 of 2' },
    { name: 'dns', type: 'k8s-objects', dependsOn: ['gateway', 'absent'] },
  ];
  const on = cluster('eu', [
    ['certs', []],
    ['ingress', ['certs']],
  ]);
  on.status.planes![1].sources = [{ name: 'list', message: 'not found' }];
  const item = { read: 'x', property: 'y' };
  const after = (root: TreeNode) =>
    [...(root.leafNodes || []), ...(root.detached || [])].flatMap((n) =>
      (n.after || []).map((a) => `${a.split('/').pop()}>${n.resource.name}`)
    );

  it('joins components that only wait with a plain line, and labels what is read', () => {
    const root = planeTree(
      {
        name: 'ingress',
        components,
        reads: [{ from: { component: 'gateway' }, to: { component: 'dns' }, items: [item] }],
      },
      on
    );
    expect(names(root.leafNodes)).to.eql(['crds']);
    expect(names(root.detached)).to.eql(['gateway', 'dns']);
    expect(after(root)).to.eql(['crds>gateway']);
    expect(lines(root)).to.eql(['gateway>dns:1']);
  });

  it('draws each source and plane outside it once, as it is on the cluster', () => {
    const root = planeTree(
      {
        name: 'ingress',
        components,
        reads: [
          { from: { plane: 'certs' }, to: { component: 'gateway' }, items: [item] },
          { from: { source: 'list' }, to: { component: 'gateway' }, items: [item] },
          { from: { source: 'list' }, to: { component: 'dns' }, items: [item, item] },
        ],
      },
      on
    );
    const outside = root.detached!.filter((n) => ['certs', 'list'].includes(n.resource.name));
    expect(outside.map((n) => n.plane?.health || n.spoke?.label)).to.eql(['healthy', 'Not Readable']);
    expect(lines(root)).to.eql(['certs>gateway:1', 'list>dns:2', 'list>gateway:1']);
  });

  it('says that a source has another value', () => {
    const held = cluster('eu', [['ingress', []]]);
    held.status.planes![0].sources = [{ name: 'list', updateAvailable: true }];
    const root = planeTree(
      { name: 'ingress', components, reads: [{ from: { source: 'list' }, to: { component: 'dns' }, items: [item] }] },
      held
    );
    expect(root.detached!.find((n) => n.resource.name === 'list')!.spoke).to.include({
      tone: 'suspended',
      label: 'Update Available',
    });
  });

  it('gives no status to a version that is on no cluster', () => {
    const root = planeTree({
      name: 'ingress',
      revision: 'ingress-v3.2.0',
      components: [{ name: 'a', type: 'webservice' }],
    });
    expect(root.plane).to.include({ version: 'v3.2.0', health: undefined });
    expect(root.leafNodes![0].plane).to.include({ version: 'webservice', health: undefined, component: true });
  });
});
