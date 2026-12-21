import { hubBase } from './hubBase';

const tenantPrefix = /^\/tenants\/([^/]+)/;

/** tenantBase is the `/tenants/<tenant>` part of the address, after any hub base; empty when no tenant is picked. */
export function tenantBase(pathname: string = window.location.pathname): string {
  const match = tenantPrefix.exec(pathname.slice(hubBase(pathname).length));
  return match ? `/tenants/${match[1]}` : '';
}

/** tenantName is the tenant the page is scoped to, or empty for every tenant. */
export function tenantName(pathname: string = window.location.pathname): string {
  const match = tenantPrefix.exec(pathname.slice(hubBase(pathname).length));
  return match ? decodeURIComponent(match[1]) : '';
}

// Sections whose page is named by their second segment: the rest of the address names something in one tenant.
const twoSegments = ['platform', 'tenant-settings'];

/** switchTenantPath is the same section scoped to tenant `to`, or to every tenant when `to` is empty. */
export function switchTenantPath(pathname: string, to: string): string {
  const rest = pathname.slice(hubBase(pathname).length + tenantBase(pathname).length);
  const parts = rest.split('/').filter(Boolean);
  const section = parts.slice(0, twoSegments.includes(parts[0]) ? 2 : 1).join('/');
  return hubBase(pathname) + (to ? `/tenants/${encodeURIComponent(to)}` : '') + '/' + section;
}
