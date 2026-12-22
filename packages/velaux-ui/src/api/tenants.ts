import { get } from './request';
import type { DestinationSelector } from './tenantSettings';

/** Tenant is a tenant a person may switch to. */
export interface Tenant {
  name: string;
  alias: string;
  path: string[];
  projects: string[];
  /** platform is set for the Tenant holding KubeVela's own namespace. */
  platform?: boolean;
  allowedDestinations?: DestinationSelector[];
  /** hubOnly is set when neither it nor a Tenant above was allowed any destination. */
  hubOnly?: boolean;
}

export function loadTenants(): Promise<{ tenants: Tenant[] } | undefined> {
  return get('/api/v1/tenants/', { customError: true });
}
