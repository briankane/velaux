import type { PublishedTemplate, RegistryTemplate, TemplateAccess, TemplateDefinition } from '../../api/appTemplate';
import type { Tenant } from '../../api/tenants';
import type { AccessLevel, TenantAccess } from '../../api/tenantSettings';
import { covers } from '../TenantSettings/accessTree';

export const templatesPath = '/app-templates';
export const publishedLink = (name: string): string => `${templatesPath}/${encodeURIComponent(name)}`;
export const registryLink = (registry?: string): string =>
  `${templatesPath}?from=${registry ? encodeURIComponent(registry) : ''}`;
export const accessLink = (tenant: string): string => `/tenant-settings/access?tenant=${encodeURIComponent(tenant)}`;

// ungranted is whether nobody can install a template yet.
export const ungranted = (a?: TemplateAccess): boolean =>
  !!a && !a.everyone && a.tenants.length === 0 && a.projects.length === 0;

// whoMayInstall names everybody a template is granted to, Tenants first.
export const whoMayInstall = (a: TemplateAccess): string[] =>
  [...a.tenants, ...a.projects].map((n) => n.alias || n.name);

// Standing is what the hub has of a template in a registry.
export type Standing = 'unpublished' | 'newer' | 'published';

export function standingOf(t: RegistryTemplate): Standing {
  if (t.published.length === 0) {
    return 'unpublished';
  }
  return t.published.includes(t.newest) ? 'published' : 'newer';
}

// newestOnHub is the newest version of a registry's template the hub has.
export const newestOnHub = (t: RegistryTemplate): string | undefined =>
  t.versions.find((v) => t.published.includes(v)) || t.published[0];

// searchTemplates keeps those every word of a search is found in.
export function searchTemplates<T extends Pick<PublishedTemplate, 'name'> & Partial<PublishedTemplate>>(
  list: T[],
  query: string
): T[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  return list.filter((t) => {
    const text = [t.name, t.title, t.description, t.category, ...(t.tags || [])].join(' ').toLowerCase();
    return words.every((w) => text.includes(w));
  });
}

const kinds: Record<string, string> = {
  component: 'Component',
  trait: 'Trait',
  policy: 'Policy',
  workflowstep: 'Workflow Step',
  source: 'Source',
  trigger: 'Trigger',
  action: 'Action',
};

// kindOf names a definition's kind.
export const kindOf = (d: TemplateDefinition): string => kinds[d.kind] || d.kind;

// tenantsToGrant are the Tenants a template can still be granted to, by their full path.
export function tenantsToGrant(list: Tenant[], access: TemplateAccess): Array<{ label: string; value: string }> {
  const has = new Set(access.tenants.map((t) => t.name));
  return list
    .filter((t) => !t.platform && !has.has(t.name))
    .map((t) => ({ label: t.path?.length ? t.path.join(' / ') : t.alias || t.name, value: t.name }))
    .sort((a, b) => a.label.localeCompare(b.label));
}

// Grantable is whether a template can be granted to a Tenant, and why not.
export type Grantable = 'yes' | 'given' | 'limited' | 'forbidden';

export function grantable(access: TenantAccess, role: string): { state: Grantable; from?: string } {
  const node = (access.nodes || []).find((n) => n.role === role);
  if (!node) {
    return { state: access.can ? 'limited' : 'forbidden' };
  }
  const same = (l: AccessLevel) => l.tree === node.tree && !!l.name && l.name === node.name;
  const above = (access.above || []).find((l) => same(l) || covers(l, node));
  if (above) {
    return { state: 'given', from: above.from };
  }
  const ticked = access.ticked || [];
  if (ticked.includes(role) || access.nodes.some((n) => ticked.includes(n.role) && covers(n, node))) {
    return { state: 'given' };
  }
  return { state: access.can ? 'yes' : 'forbidden' };
}
