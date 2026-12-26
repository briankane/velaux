import { expect } from 'chai';

import { operationLink, person } from '../model';
import { starterOf, startersOf } from '../listed';
import { isPlaced, keyOf, nameOf, placeOf, poolOf, triggerOf } from '../place';
import type { Operation } from '../types';

const account = 'system:serviceaccount:vela-system:ingress-operations';
const run = (labels: Record<string, string>, user = account) =>
  ({
    metadata: { name: 'x', namespace: 'vela-system', labels },
    spec: { template: 'check', clusters: ['eu'], invoker: { user } },
    status: {},
  } as unknown as Operation);
const nightly = { 'cluster.oam.dev/trigger': 'nightly', 'cluster.oam.dev/plane': 'ingress' };

describe('Where Operations on clusters are', () => {
  it('has a page under a cluster, a pool and shared infrastructure', () => {
    expect(placeOf({ of: 'clusters', name: 'eu', namespace: 'vela-system' })).eq('/clusters/eu');
    expect(placeOf({ of: 'pools', name: 'web', namespace: 'platform' })).eq('/cluster-pools/platform/web');
    expect(placeOf({ of: 'shared', name: 'vpc', namespace: 'platform' })).eq('/shared-infrastructure/platform/vpc');
    const on = { of: 'pools' as const, name: 'web', namespace: 'platform' };
    expect(operationLink({ on, env: '' }, 'run-1')).eq('/cluster-pools/platform/web/operations/run-1');
    expect(operationLink({ appName: 'shop', env: 'prod' }, 'run-1')).eq('/applications/shop/operations/prod/run-1');
  });

  it('tells an application from what is on clusters', () => {
    expect(isPlaced('shop')).eq(false);
    expect(isPlaced(undefined)).eq(false);
    expect([nameOf('shop'), nameOf({ of: 'clusters', name: 'eu' })]).eql(['shop', 'eu']);
    expect([keyOf('shop'), keyOf({ of: 'clusters', name: 'eu' }), keyOf()]).eql(['shop', '/clusters/eu', '']);
  });
});

describe('What started an Operation on clusters', () => {
  it('is a trigger of a plane, on a cluster or on shared infrastructure', () => {
    expect(triggerOf(run({ ...nightly, 'cluster.oam.dev/cluster': 'eu' }))).eql({
      name: 'nightly',
      plane: 'ingress',
      place: '/clusters/eu',
    });
    expect(triggerOf(run({ ...nightly, 'cluster.oam.dev/infrastructure': 'vpc' }))?.place).eq(
      '/shared-infrastructure/vela-system/vpc'
    );
  });

  it('is the person where one did, whatever the labels say', () => {
    const forged = run({ ...nightly, 'cluster.oam.dev/cluster': 'eu' }, 'aoife');
    expect(triggerOf(forged)).eq(undefined);
    expect(starterOf(forged)).eq('aoife');
    expect(triggerOf(run({}))).eq(undefined);
    expect(starterOf(run({}))).eq(person(account));
  });

  it('is offered once each to filter by', () => {
    const by = run({ ...nightly, 'cluster.oam.dev/cluster': 'eu' });
    expect(startersOf([run({}, 'niamh'), by, run({}, 'aoife'), by])).eql(['aoife', 'niamh', 'nightly']);
  });

  it('has the pool it was run on', () => {
    expect(poolOf(run({ 'cluster.oam.dev/pool': 'web' }))).eq('web');
    expect(poolOf(run({}))).eq(undefined);
  });
});
