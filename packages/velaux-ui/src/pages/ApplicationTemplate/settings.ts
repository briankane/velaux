import type { ApplicationBase, UIParam } from '@velaux/data';

import type {
  ApplicationTemplate,
  ChangeRequest,
  ObjectChange,
  TemplateChange,
  WhatItMade,
} from '../../api/appTemplate';
import { wholeForm } from '../Library/library';
import { defaultsOf } from '../Operations/offers';

// settingsLink is an application's Settings, at a version of its template or with what one of its revisions had.
export function settingsLink(appName: string, at: { version?: string; revision?: string } = {}): string {
  const query = new URLSearchParams();
  if (at.version) {
    query.set('version', at.version);
  }
  if (at.revision) {
    query.set('revision', at.revision);
  }
  const search = query.toString();
  return `/applications/${appName}/template${search ? `?${search}` : ''}`;
}

export function settingsAt(search?: string): { version?: string; revision?: string } {
  const query = new URLSearchParams(search || '');
  return { version: query.get('version') || undefined, revision: query.get('revision') || undefined };
}

// specLocked is whether an application's own page can't change what is in it: its addon or its template does.
export const specLocked = (app?: Pick<ApplicationBase, 'readOnly' | 'template'>): boolean =>
  !!app && (!!app.readOnly || !!app.template);

// templateTitle names the template and the version an application runs.
export const templateTitle = (t: Pick<ApplicationTemplate, 'name' | 'title' | 'installed'>): string =>
  `${t.title || t.name} ${t.installed}`;

// wholeOf fills in what the server leaves out: a template with no parameters has no form.
export const wholeOf = (t: ApplicationTemplate): ApplicationTemplate => ({
  ...t,
  versions: t.versions || [],
  uiSchema: wholeForm(t.uiSchema),
  parameters: t.parameters || {},
  dropped: t.dropped || [],
  objects: t.objects || [],
});

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
const isSet = (v: unknown) => v !== undefined && v !== null && v !== '';

// changeOf is the change the form asks for. A default nobody chose stays the template's to change.
export function changeOf(
  t: ApplicationTemplate,
  parameters: Record<string, unknown>,
  revision?: string
): ChangeRequest {
  const defaults = defaultsOf(t.uiSchema);
  return {
    version: t.version,
    generation: t.generation,
    revision,
    parameters: Object.fromEntries(
      Object.entries(parameters).filter(([k, v]) => isSet(v) && (k in t.parameters || !same(v, defaults[k])))
    ),
  };
}

// touched is whether a request can change anything, so that opening the page asks the hub nothing.
export const touched = (t: ApplicationTemplate, request: ChangeRequest): boolean =>
  t.version !== t.installed ||
  !!request.revision ||
  !!t.dropped?.length ||
  Object.keys({ ...t.parameters, ...request.parameters }).some((k) => !same(t.parameters[k], request.parameters[k]));

// saveLabel says what saving does. The versions are newest first.
export function saveLabel(t: Pick<ApplicationTemplate, 'version' | 'installed' | 'update' | 'versions'>): string {
  if (t.version === t.installed) {
    return 'Save';
  }
  const runs = t.versions.indexOf(t.installed);
  const goes = t.versions.indexOf(t.version);
  return t.version === t.update || (runs >= 0 && goes >= 0 && goes < runs) ? 'Upgrade' : 'Change Version';
}

// versionOptions are the versions to choose from, the one it runs among them.
export function versionOptions(
  t: Pick<ApplicationTemplate, 'versions' | 'installed' | 'version'>,
  installed: string
): Array<{ label: string; value: string }> {
  const all = [t.installed, t.version].reduce((v, one) => (v.includes(one) ? v : [...v, one]), t.versions);
  return all.map((v) => ({ value: v, label: v === t.installed ? `${v} (${installed})` : v }));
}

// valueText is a parameter's value as a change shows it.
export function valueText(v: unknown): string {
  return typeof v === 'string' ? v : JSON.stringify(v) ?? '';
}

// objectsChanged are the objects a change adds, changes and removes, and how many it leaves as they are.
export function objectsChanged(change: Pick<TemplateChange, 'objects'>): { changed: ObjectChange[]; same: number } {
  const objects = change.objects || [];
  const changed = objects.filter((o) => o.change);
  return { changed, same: objects.length - changed.length };
}

// madeIn groups what an application has made by where it is, in order.
export function madeIn(objects: WhatItMade[] = []): Array<{ place: string; objects: WhatItMade[] }> {
  const groups: Array<{ place: string; objects: WhatItMade[] }> = [];
  objects.forEach((o) => {
    const place = [o.cluster, o.namespace].filter(Boolean).join(' / ');
    const group = groups.find((g) => g.place === place);
    if (group) {
      group.objects.push(o);
    } else {
      groups.push({ place, objects: [o] });
    }
  });
  return groups;
}

// labelsOf are the names of parameters as the form shows them.
export const labelsOf = (names: string[] = [], uiSchema: UIParam[] = []): string =>
  names.map((n) => uiSchema.find((p) => p.jsonKey === n)?.label || n).join(', ');
