import { expect } from 'chai';

import { planeTree, resourceTree } from '../tenantGraph';

describe('planeTree', () => {
  const plane = (name: string, after?: string[]) => ({ name, title: name.toUpperCase(), version: '1.0.0', health: 'healthy' as const, after });
  const tree = planeTree(
    {
      name: 'shop',
      alias: 'Shop',
      children: [{ name: 'eu', alias: 'EU' }],
      places: [
        { place: 'local/acme', sharedWith: 'Acme', planes: [plane('logs')] },
        { place: 'eu/web', project: 'web', planes: [plane('quota', ['net', 'logs']), plane('net')] },
      ],
    },
    (t) => `/tenants/${t}`
  );
  it('has a place for each, and the Tenants below', () => {
    expect(tree.leafNodes?.map((n) => [n.nodeType, n.resource.name, n.caption, n.to])).to.deep.equal([
      ['target', 'Acme', 'Shared, Set Up Once', undefined],
      ['target', 'eu/web', 'Project web', undefined],
      ['tenant', 'EU', 'Child Tenant', '/tenants/eu'],
    ]);
  });
  it('links a plane to those it waits for in the same place only', () => {
    const [quota, net] = tree.leafNodes?.[1].leafNodes || [];
    expect(quota.linksFrom).to.deep.equal([
      [net.resource.cluster, net.resource.apiVersion, net.resource.kind, net.resource.namespace, net.resource.name].join('/'),
    ]);
    expect(net.linksFrom).to.deep.equal([]);
  });
});

describe('resourceTree', () => {
  const tree = resourceTree('Shop', [
    { plane: 'Quotas', project: 'web', exposed: 'Detail', readAs: 'web', tree: { cluster: 'eu', kind: 'Deployment', name: 'a', namespace: 'web-prod', leafNodes: [{ kind: 'Pod', name: 'a-1' }] } },
    { plane: 'Bills', exposed: 'Hidden', missing: true, tree: { cluster: 'eu', kind: 'ConfigMap', name: 'b' } },
    { tree: { kind: 'ConfigMap', name: 'c' } },
  ]);
  it('groups by cluster, then namespace', () => {
    expect(tree.leafNodes?.map((n) => [n.resource.name, n.leafNodes?.length])).to.deep.equal([
      ['eu', 2],
      ['local', 1],
    ]);
  });
  it('says whose a namespace is', () => {
    const ns = tree.leafNodes?.[0].leafNodes?.[0];
    expect([ns?.nodeType, ns?.resource.name, ns?.caption]).to.deep.equal(['target', 'eu/web-prod', 'Project web']);
  });
  it('reads what the plane shows in detail, and not what that made', () => {
    const top = tree.leafNodes?.[0].leafNodes?.[0].leafNodes?.[0];
    expect(top?.origin).to.deep.equal({ component: 'Quotas' });
    expect(top?.leafNodes?.[0].nodeType).to.equal('pod');
    expect((top?.resource as any).project).to.equal('web');
    expect((top?.leafNodes?.[0].resource as any).project).to.equal(undefined);
  });
  it('says to the Platform what is hidden from the Tenant', () => {
    expect(tree.leafNodes?.[0].leafNodes?.[1].origin?.component).to.equal('Bills (Hidden)');
  });
  it('shows one that is gone as unhealthy', () => {
    expect(tree.leafNodes?.[0].leafNodes?.[1].resource.healthStatus?.statusCode).to.equal('UnHealthy');
  });
});
