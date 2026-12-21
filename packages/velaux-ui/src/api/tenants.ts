import { get } from './request';

/** Tenant is a tenant a person may switch to. */
export interface Tenant {
  name: string;
  alias: string;
  path: string[];
  projects: string[];
  /** platform is set for the Tenant holding KubeVela's own namespace. */
  platform?: boolean;
}

export function loadTenants(): Promise<{ tenants: Tenant[] } | undefined> {
  return get('/api/v1/tenants/', { customError: true });
}
