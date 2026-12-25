import 'mocha';
import { assert } from 'chai';

import { enterTenantPath, switchTenantPath, tenantBase, tenantName } from '../tenantBase';

describe('tenantBase', () => {
  it('reads the tenant after any hub base', () => {
    assert.equal(tenantBase('/tenants/acme/applications'), '/tenants/acme');
    assert.equal(tenantName('/hubs/eu/tenants/acme/applications'), 'acme');
    assert.equal(tenantName('/applications'), '');
  });
  it('switches the tenant and keeps the section', () => {
    assert.equal(
      switchTenantPath('/tenants/acme/applications/shop-web/config', 'studio'),
      '/tenants/studio/applications'
    );
    assert.equal(switchTenantPath('/hubs/eu/projects', 'acme'), '/hubs/eu/tenants/acme/projects');
    assert.equal(switchTenantPath('/hubs/eu/tenants/acme/projects', ''), '/hubs/eu/projects');
  });
  it('keeps a page named by two segments, such as the platform and settings pages', () => {
    assert.equal(switchTenantPath('/platform/tenants', 'acme'), '/tenants/acme/platform/tenants');
    assert.equal(
      switchTenantPath('/tenants/acme/tenant-settings/policies', 'studio'),
      '/tenants/studio/tenant-settings/policies'
    );
  });
});

describe('enterTenantPath', () => {
  const at = (pathname: string, search = '', hash = '') => ({ pathname, search, hash });
  it('keeps the whole address when it names no tenant', () => {
    assert.equal(
      enterTenantPath(at('/clusters/prod', '?tab=nodes', '#top'), 'acme'),
      '/tenants/acme/clusters/prod?tab=nodes#top'
    );
    assert.equal(enterTenantPath(at('/'), 'acme'), '/tenants/acme/');
  });
  it('puts the tenant after the hub', () => {
    assert.equal(
      enterTenantPath(at('/hubs/eu/clusters/prod', '?tab=nodes'), 'acme'),
      '/hubs/eu/tenants/acme/clusters/prod?tab=nodes'
    );
    assert.equal(enterTenantPath(at('/hubs/eu'), 'acme'), '/hubs/eu/tenants/acme/');
  });
  it('keeps only the section when the address names another tenant', () => {
    assert.equal(
      enterTenantPath(at('/tenants/studio/clusters/prod', '?tab=nodes', '#top'), 'acme'),
      '/tenants/acme/clusters'
    );
  });
});
