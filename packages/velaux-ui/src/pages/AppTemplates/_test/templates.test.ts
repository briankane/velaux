import { expect } from 'chai';

import type { TenantAccess } from '../../../api/tenantSettings';
import {
  grantable,
  kindOf,
  newestOnHub,
  searchTemplates,
  standingOf,
  tenantsToGrant,
  ungranted,
  whoMayInstall,
} from '../templates';

const role = 'vela:templates:vela-system.web';
const web = { tree: 'template', groups: ['databases'], name: 'web', role } as const;
const all = { tree: 'template', role: 'vela:templates:all' } as const;
const access = (a: Partial<TenantAccess>) =>
  ({ scope: 'tenant', projects: [], nodes: [all, web], ticked: [], above: [], can: true, ...a } as unknown as TenantAccess);

describe('the Platform templates', () => {
  it('says what the hub has of a template in a registry', () => {
    const t = (published: string[]) => ({ name: 'web', versions: ['2.0.0-beta.1', '1.1.0', '1.0.0'], newest: '1.1.0', published });
    expect(standingOf(t([]))).to.equal('unpublished');
    expect(standingOf(t(['1.0.0']))).to.equal('newer');
    expect(standingOf(t(['1.1.0', '1.0.0']))).to.equal('published');
    expect(newestOnHub(t(['1.0.0', '1.1.0']))).to.equal('1.1.0');
    expect(newestOnHub(t(['0.9.0']))).to.equal('0.9.0');
    expect(newestOnHub(t([]))).to.equal(undefined);
  });

  it('says who may install one, and when nobody may', () => {
    const none = { role, tenants: [], projects: [] };
    expect(ungranted(none)).to.equal(true);
    expect(ungranted({ ...none, everyone: true })).to.equal(false);
    expect(ungranted(undefined)).to.equal(false);
    expect(
      whoMayInstall({ role, tenants: [{ name: 'retail', alias: 'Retail' }], projects: [{ name: 'payments' }] })
    ).to.deep.equal(['Retail', 'payments']);
  });

  it("names every kind of definition, as the hub's API spells it", () => {
    const named = ['component', 'trait', 'policy', 'workflowstep', 'source', 'trigger', 'action'].map((kind) =>
      kindOf({ kind, type: 'x' })
    );
    expect(named).to.deep.equal(['Component', 'Trait', 'Policy', 'Workflow Step', 'Source', 'Trigger', 'Action']);
  });

  it('finds a template by any of its words', () => {
    const list = [{ name: 'web', title: 'Web Service', tags: ['http'] }, { name: 'redis', category: 'databases' }];
    expect(searchTemplates(list, 'service HTTP').map((t) => t.name)).to.deep.equal(['web']);
    expect(searchTemplates(list, '').length).to.equal(2);
  });

  it('offers the Tenants that do not have it by name, the Platform never', () => {
    const t = (name: string, path: string[], platform = false) => ({ name, alias: name, path, projects: [], platform });
    const list = [t('shop', ['Retail', 'Shop']), t('retail', ['Retail']), t('platform', ['Platform'], true), t('bank', ['Bank'])];
    expect(tenantsToGrant(list, { role, tenants: [{ name: 'retail' }], projects: [] })).to.deep.equal([
      { label: 'Bank', value: 'bank' },
      { label: 'Retail / Shop', value: 'shop' },
    ]);
  });

  it('says whether a template can be granted to a Tenant, and why not', () => {
    expect(grantable(access({}), role)).to.deep.equal({ state: 'yes' });
    expect(grantable(access({ ticked: [role] }), role)).to.deep.equal({ state: 'given' });
    expect(grantable(access({ ticked: [all.role] }), role)).to.deep.equal({ state: 'given' });
    expect(grantable(access({ above: [{ tree: 'template', from: 'Retail' }] }), role)).to.deep.equal({
      state: 'given',
      from: 'Retail',
    });
    expect(grantable(access({ above: [{ tree: 'template', name: 'web', from: 'Retail' }] }), role).state).to.equal('given');
    expect(grantable(access({ above: [{ tree: 'template', groups: ['queues'], from: 'Retail' }] }), role).state).to.equal('yes');
    expect(grantable(access({ nodes: [all] }), role)).to.deep.equal({ state: 'limited' });
    expect(grantable(access({ can: false }), role)).to.deep.equal({ state: 'forbidden' });
  });
});
