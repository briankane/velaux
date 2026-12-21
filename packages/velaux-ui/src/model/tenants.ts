import { loadTenants } from '../api/tenants';
import type { Tenant } from '../api/tenants';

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
      } catch (e) {
        // Without tenancy there are no tenants to switch between.
      }
    },
  },
};

export default tenants;
