import { expect } from 'chai';

import {
  innerServices,
  observedAge,
  partRole,
  partTone,
  planCounts,
  planSign,
  recordId,
  recordLabel,
  recordTooltip,
  topServices,
} from '../compositions';

const svc = (name: string, cluster = 'local', namespace = 'team-a') =>
  ({ name, cluster, namespace, healthy: true }) as any;

describe('topServices and innerServices', () => {
  const services = [
    svc('orders'),
    svc('orders/db'),
    svc('orders/db/replica'),
    svc('orders/user'),
    svc('web'),
    svc('orders', 'east'),
  ];
  it('keeps only the components the Application lists at the top', () => {
    expect(topServices(services).map((s) => `${s.cluster}:${s.name}`)).to.deep.equal([
      'local:orders',
      'local:web',
      'east:orders',
    ]);
  });
  it('finds a part`s own inner parts on its placement, one level down', () => {
    expect(innerServices(services, services[0]).map((s) => s.name)).to.deep.equal(['orders/db', 'orders/user']);
    expect(innerServices(services, services[1]).map((s) => s.name)).to.deep.equal(['orders/db/replica']);
    expect(innerServices(services, services[5])).to.deep.equal([]);
  });
});

describe('recordId', () => {
  it('joins the identity values in order', () => {
    expect(recordId({ kind: 'dbaas-user', id: { id: 'db-1', name: 'app' } })).to.equal('db-1/app');
    expect(recordId({ kind: 'thing' })).to.equal('');
  });
});

describe('recordLabel', () => {
  it('names the object by its kind and identity', () => {
    expect(recordLabel({ kind: 'dbaas-database', id: { id: 'db-1' } })).to.equal('dbaas-database db-1');
    expect(recordLabel({ kind: 'github-repository', id: { owner: 'acme', name: 'shop' } })).to.equal(
      'github-repository acme/shop'
    );
    expect(recordLabel({ kind: 'thing' })).to.equal('thing');
  });
});

describe('observedAge', () => {
  const now = new Date('2026-12-20T12:00:00Z');
  it('says how long ago the object was read', () => {
    expect(observedAge('2026-12-20T11:59:40Z', now)).to.equal('just now');
    expect(observedAge('2026-12-20T11:57:00Z', now)).to.equal('3m ago');
    expect(observedAge('2026-12-20T09:00:00Z', now)).to.equal('3h ago');
    expect(observedAge('2026-12-18T12:00:00Z', now)).to.equal('2d ago');
  });
  it('says so when it was never read', () => {
    expect(observedAge(undefined, now)).to.equal('not read yet');
  });
});

describe('partRole', () => {
  const part = { path: 'a', component: 'a', type: 't', settled: true, healthy: true };
  it('tells a composition from a part that keeps an outside object', () => {
    expect(partRole({ ...part, children: ['db'] })).to.equal('composition');
    expect(partRole({ ...part, records: [{ kind: 'dbaas-database', id: { id: 'db-1' } }] })).to.equal('external');
    expect(partRole(part)).to.equal(undefined);
    expect(partRole(undefined)).to.equal(undefined);
  });
});

describe('partTone', () => {
  it('reads failed, progressing and drifted parts apart', () => {
    expect(partTone({ path: 'a', component: 'a', type: 't', settled: true, healthy: false, failed: true })).to.equal(
      'failed'
    );
    expect(partTone({ path: 'a', component: 'a', type: 't', settled: false, healthy: false })).to.equal('progressing');
    expect(partTone({ path: 'a', component: 'a', type: 't', settled: true, healthy: false })).to.equal('unhealthy');
    expect(partTone({ path: 'a', component: 'a', type: 't', settled: true, healthy: true })).to.equal('healthy');
  });
});

describe('recordTooltip', () => {
  const now = new Date('2026-12-20T12:00:00Z');
  it('shows the part, the read and what drifted', () => {
    const t = recordTooltip(
      {
        path: 'orders/db',
        component: 'orders',
        type: 'dbaas-database',
        settled: true,
        healthy: true,
        message: 'available',
        observed: { observedAt: '2026-12-20T11:55:00Z', exists: true, drift: ['size'] },
        driftHeld: true,
        orphan: true,
      },
      { kind: 'dbaas-database', id: { id: 'db-1' }, at: 'https://db.example.com/databases/db-1' },
      now
    );
    expect(t.title).to.equal('dbaas-database db-1');
    expect(t.healthy).to.equal(true);
    expect(t.message).to.equal('available');
    expect(t.summary?.map((e) => [e.key, e.value])).to.deep.equal([
      ['Part', 'orders/db'],
      ['Definition', 'dbaas-database'],
      ['Read', '5m ago'],
      ['Drifted', 'size'],
      ['Drift', 'Reported, not corrected'],
      ['On delete', 'Kept'],
      ['URL', 'https://db.example.com/databases/db-1'],
    ]);
  });
});

describe('planSign and planCounts', () => {
  it('signs each action as vela plan does', () => {
    expect(['create', 'update', 'delete', 'forget'].map((a) => planSign(a as any))).to.deep.equal(['+', '~', '-', '!']);
  });
  it('counts the changes of every held plan', () => {
    const changes = (...actions: string[]) => actions.map((action) => ({ path: 'p', type: 't', action }) as any);
    expect(
      planCounts([
        { component: 'a', cluster: 'local', approved: '', planned: '1', changes: changes('create', 'update') },
        { component: 'b', cluster: 'east', approved: '', planned: '2', changes: changes('update', 'delete') },
      ])
    ).to.deep.equal({ create: 1, update: 2, delete: 1, forget: 0 });
  });
});
