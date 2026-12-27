import type { ApplicationBase, UIParam } from '@velaux/data';

import type { AppTemplate, AppTemplateDetail, Destination, InstallRequest, MadeObject, Place } from '../../api/appTemplate';
import { configScope } from '../../utils/configSource';

export const titleOf = (t: Pick<AppTemplate, 'name' | 'title'>): string => t.title || t.name;

// categoriesOf are the categories there are to filter by.
export const categoriesOf = (list: AppTemplate[]): string[] =>
  Array.from(new Set(list.map((t) => t.category || '').filter(Boolean))).sort();

// filterTemplates keeps those of a category that a search finds by name, title, description or tag.
export function filterTemplates(list: AppTemplate[], query: string, category: string): AppTemplate[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  return list.filter((t) => {
    const text = [t.name, t.title, t.description, t.category, ...(t.tags || [])].join(' ').toLowerCase();
    return (!category || t.category === category) && words.every((w) => text.includes(w));
  });
}

export const templateLink = (project: string, name: string): string =>
  `/library/${encodeURIComponent(name)}?project=${encodeURIComponent(project)}`;

// nameProblem is what KubeVela would not take in an Application's name.
export function nameProblem(name: string): string {
  if (!name) {
    return 'Enter a name';
  }
  if (name.length > 63 || !/^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/.test(name)) {
    return 'Use lowercase letters, numbers and dashes';
  }
  return '';
}

export const destinationLabel = (d: Destination): string => `${d.alias || d.cluster} / ${d.namespace}`;

// placeLabel names an env.
export const placeLabel = (p: Place): string => p.alias || p.env || '';

// Filled is what the form holds.
export interface Filled {
  name: string;
  version: string;
  env?: string;
  destinations: string[];
  parameters: Record<string, unknown>;
}

export const wholeForm = (uiSchema?: UIParam[] | null): UIParam[] => uiSchema || [];

// wholeOf fills in the lists the server leaves null: a template with no parameters has no form.
export const wholeOf = (d: AppTemplateDetail): AppTemplateDetail => ({
  ...d,
  versions: d.versions || [],
  places: d.places || [],
  uiSchema: wholeForm(d.uiSchema),
});

// startingAt is where the form opens: the only place or destination there is, so somebody with no choice makes none.
export function startingAt(places: Place[]): Pick<Filled, 'env' | 'destinations'> {
  const [only] = places;
  const to = only?.destinations || [];
  return { env: only?.env, destinations: to.length === 1 ? [to[0].name] : [] };
}

export function requestOf(filled: Filled): InstallRequest {
  const parameters = Object.fromEntries(
    Object.entries(filled.parameters).filter(([, v]) => v !== undefined && v !== null && v !== '')
  );
  return {
    name: filled.name,
    version: filled.version || undefined,
    env: filled.env || undefined,
    destinations: filled.destinations.length ? filled.destinations : undefined,
    parameters: Object.keys(parameters).length ? parameters : undefined,
  };
}

// carriedOver are the parameters of one version that the next still takes.
export function carriedOver(parameters: Record<string, unknown>, uiSchema: UIParam[] = []): Record<string, unknown> {
  const takes = new Set(uiSchema.map((p) => p.jsonKey));
  return Object.fromEntries(Object.entries(parameters).filter(([k]) => takes.has(k)));
}

// madeBy groups what an install makes by the component that makes it, in order.
export function madeBy(objects: MadeObject[] = []): Array<{ component: string; objects: MadeObject[] }> {
  const groups: Array<{ component: string; objects: MadeObject[] }> = [];
  objects.forEach((o) => {
    const component = o.component || '';
    const group = groups.find((g) => g.component === component);
    if (group) {
      group.objects.push(o);
    } else {
      groups.push({ component, objects: [o] });
    }
  });
  return groups;
}

// configsNamed are the project's Configs the parameters name, each once.
export function configsNamed(uiSchema: UIParam[] = [], parameters: unknown): string[] {
  const names = new Set<string>();
  const read = (params: UIParam[], values: any) =>
    params.forEach((p) => {
      const value = values?.[p.jsonKey];
      const from = p.style?.optionsFrom || '';
      if (from.startsWith('configs:') && configScope(from) !== 'shared' && typeof value === 'string' && value) {
        names.add(value);
      }
      if (p.subParameters) {
        (Array.isArray(value) ? value : [value]).forEach((v) => read(p.subParameters || [], v));
      }
    });
  read(uiSchema || [], parameters);
  return Array.from(names);
}

// sentence is what the hub answered, as a page says it.
export const sentence = (text = ''): string => text.charAt(0).toUpperCase() + text.slice(1);

// aboutOf is a readme without the heading that only names the template.
export const aboutOf = (readme = ''): string => readme.replace(/^\s*# [^\n]*(\n|$)/, '').trim();

// installedAs finds the application VelaUX shows an install as, once it has read it from the hub.
export function installedAs(
  apps: ApplicationBase[] = [],
  made: { name: string; namespace: string }
): ApplicationBase | undefined {
  return apps.find((a) => a.alias === made.name && a.labels?.['ux.oam.dev/from-namespace'] === made.namespace);
}
