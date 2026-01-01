import './browser';

import { expect } from 'chai';

import {
  addLink,
  appTabs,
  environmentViews,
  statusMode,
  tabRuns,
  tabsReadOnly,
  wantsAdd,
} from '../../layout/Application/components/AppTabs/add';

describe('configure tabs', () => {
  it('asks a tab for its add dialog through the URL', () => {
    expect(addLink('/applications/shop/config/components')).to.equal('/applications/shop/config/components?add=1');
    expect(wantsAdd('?add=1')).to.equal(true);
    expect(wantsAdd('?x=y&add=1')).to.equal(true);
    expect(wantsAdd('')).to.equal(false);
    expect(wantsAdd(undefined)).to.equal(false);
    expect(wantsAdd('?add=0')).to.equal(false);
  });

  it('offers no + on a read-only application, or before its details load', () => {
    expect(tabsReadOnly({ name: 'shop', readOnly: false }, 'shop')).to.equal(false);
    expect(tabsReadOnly({ name: 'addon-fluxcd', readOnly: true }, 'addon-fluxcd')).to.equal(true);
    expect(tabsReadOnly(undefined, 'shop')).to.equal(true);
    expect(tabsReadOnly({ name: 'other', readOnly: false }, 'shop')).to.equal(true, "another application's details");
  });
});

describe('appTabs', () => {
  it("gives the Application's triggers the first configure tab and VelaUX's webhooks their own", () => {
    const tabs = appTabs('shop');
    const byKey = (k: string) => tabs.find((t) => t.key === k);
    expect(tabs.map((t) => t.key).slice(1, 6)).to.deep.equal([
      'triggers',
      'webhooks',
      'sources',
      'components',
      'policies',
    ]);
    expect(byKey('triggers')?.to).to.equal('/applications/shop/config/triggers');
    expect(byKey('webhooks')?.to).to.equal('/applications/shop/config/webhooks');
    expect(byKey('webhooks')?.label).to.equal('Webhooks');
  });
});

describe('an application its template makes', () => {
  it('has its settings in place of the Configure tabs', () => {
    const tabs = appTabs('db', true, true);
    expect(tabs.map((t) => t.key)).to.deep.equal([
      'overview',
      'template',
      'workflows',
      'environments',
      'revisions',
      'operations',
    ]);
    expect(tabs.find((t) => t.active('/applications/db/template'))?.label).to.equal('Settings');
    expect(appTabs('db').some((t) => t.key === 'template')).to.equal(false);
    expect(tabsReadOnly({ name: 'db', template: { name: 'postgres', version: '1.0.0' } }, 'db')).to.equal(true);
  });
});

describe('tabRuns', () => {
  it('groups neighbouring tabs under their shared label, in order', () => {
    const tabs = [
      { key: 'overview' },
      { key: 'sources', group: 'Configure' },
      { key: 'components', group: 'Configure' },
      { key: 'workflows', group: 'Deploy' },
      { key: 'revisions', group: 'Deploy' },
    ];
    const runs = tabRuns(tabs).map((r) => ({ group: r.group, keys: r.tabs.map((t) => t.key) }));
    expect(runs).to.deep.equal([
      { group: undefined, keys: ['overview'] },
      { group: 'Configure', keys: ['sources', 'components'] },
      { group: 'Deploy', keys: ['workflows', 'revisions'] },
    ]);
  });
});

describe('environmentViews', () => {
  const base = '/applications/shop/envbinding/prod';
  const active = (path: string) =>
    environmentViews(base)
      .filter((v) => v.active(path))
      .map((v) => v.key);
  it('marks exactly the view a path is on', () => {
    expect(active(`${base}/status`)).to.deep.equal(['resources']);
    expect(active(`${base}/status/overview`)).to.deep.equal(['overview']);
    expect(active(`${base}/status/graph`)).to.deep.equal(['graph']);
    expect(active(`${base}/status/application-graph`)).to.deep.equal(['graph']);
    expect(active(`${base}/status/resource-graph`)).to.deep.equal(['resources']);
    expect(active(`${base}/workflow/records/run-1`)).to.deep.equal(['workflow']);
    expect(active(`${base}/yaml`)).to.deep.equal(['yaml']);
  });
  it('reads the status view back from its URL', () => {
    expect(statusMode(undefined)).to.equal('resource-graph');
    expect(statusMode('overview')).to.equal('overview');
    expect(statusMode('graph')).to.equal('application-graph');
    expect(statusMode('application-graph')).to.equal('application-graph');
    expect(statusMode('resource-graph')).to.equal('resource-graph');
    expect(statusMode('nonsense')).to.equal('resource-graph');
  });
});

describe('appTabs', () => {
  it('has Operations only where the hub runs them, in a group of its own', () => {
    const operations = appTabs('shop', true).find((t) => t.key === 'operations');
    expect(operations).to.include({ group: 'Operate', to: '/applications/shop/operations' });
    expect(operations?.active('/applications/shop/operations/prod/rotate-1')).to.equal(true);
    expect(appTabs('shop', false).map((t) => t.key)).to.not.include('operations');
  });
});
