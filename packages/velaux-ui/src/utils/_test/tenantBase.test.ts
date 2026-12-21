import 'mocha';
import { assert } from 'chai';

import { switchTenantPath, tenantBase, tenantName } from '../tenantBase';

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
