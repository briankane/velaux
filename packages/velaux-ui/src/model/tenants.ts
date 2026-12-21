import { loadTenants } from '../api/tenants';
import type { Tenant } from '../api/tenants';
import { switchTenantPath, tenantName } from '../utils/tenantBase';

const lastTenant = 'tenant';

// settle keeps the page in a tenant the person reaches: the one in its address, else the last they used, else the
// first. A hub with no tenants keeps its pages as they are.
function settle(tenants: Tenant[]) {
  if (tenants.length === 0) {
    return;
  }
  const names = tenants.map((t) => t.name);
  const current = tenantName();
  if (names.includes(current)) {
    try {
      localStorage.setItem(lastTenant, current);
    } catch (e) {
      // Nothing to remember it in.
    }
    return;
  }
  let last = '';
  try {
    last = localStorage.getItem(lastTenant) || '';
  } catch (e) {
    // Nothing remembered.
  }
  window.location.replace(switchTenantPath(window.location.pathname, names.includes(last) ? last : names[0]));
}

// tenants are the tenants the person may switch to; the page's tenant is read from its address.
const tenants: any = {
  namespace: 'tenants',
  state: {
    tenants: [] as Tenant[],
    switching: false,
  },
  reducers: {
    set(state: any, { payload }: { payload: any }) {
      return { ...state, ...payload };
    },
  },
  effects: {
    *load(_: any, { call, put }: { call: any; put: any }) {
      try {
        const result: { tenants: Tenant[] } = yield call(loadTenants);
        yield put({ type: 'set', payload: { tenants: result?.tenants || [] } });
        settle(result?.tenants || []);
      } catch (e) {
        // Without tenancy there are no tenants to switch between.
      }
    },
  },
};

export default tenants;
