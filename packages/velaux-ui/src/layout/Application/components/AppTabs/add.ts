import { specLocked } from '../../../../pages/ApplicationTemplate/settings';

// addQuery asks a configure tab to open its add dialog once it loads.
export const addQuery = 'add=1';

// addLink is a configure tab's path with its add dialog asked for.
export function addLink(to: string): string {
  return `${to}?${addQuery}`;
}

// wantsAdd reports whether a page's query asks for its add dialog.
export function wantsAdd(search?: string): boolean {
  return new URLSearchParams(search || '').get('add') === '1';
}

// tabsReadOnly reports whether an application's tabs offer no +: when it is
// read-only or its template makes it, and until its own details have loaded.
export function tabsReadOnly(detail: ({ name?: string } & Parameters<typeof specLocked>[0]) | undefined, appName: string): boolean {
  if (!detail || detail.name !== appName) {
    return true;
  }
  return specLocked(detail);
}

// tabRuns splits tabs into runs of neighbours that share a group, or none.
export function tabRuns<T extends { group?: string }>(tabs: T[]): Array<{ group?: string; tabs: T[] }> {
  const runs: Array<{ group?: string; tabs: T[] }> = [];
  tabs.forEach((t) => {
    const last = runs[runs.length - 1];
    if (last && last.group === t.group) {
      last.tabs.push(t);
    } else {
      runs.push({ group: t.group, tabs: [t] });
    }
  });
  return runs;
}

// environmentViews are one env's views, in one row: its status three ways, then its
// instances, logs, workflow and YAML. base is the env's path.
export function environmentViews(
  base: string
): Array<{ key: string; label: string; to: string; active: (path: string) => boolean }> {
  const status = `${base}/status`;
  const under = (path: string, prefix: string) => path === prefix || path.startsWith(prefix + '/');
  // A status path is on the view statusMode reads from its first segment, the same view the page draws.
  const onStatus = (path: string, mode: ReturnType<typeof statusMode>) =>
    under(path, status) && statusMode(path.slice(status.length).split('/').filter(Boolean)[0]) === mode;
  return [
    { key: 'overview', label: 'Overview', to: `${status}/overview`, active: (p) => onStatus(p, 'overview') },
    { key: 'resources', label: 'Resource Graph', to: status, active: (p) => onStatus(p, 'resource-graph') },
    {
      key: 'graph',
      label: 'Application Graph',
      to: `${status}/graph`,
      active: (p) => onStatus(p, 'application-graph'),
    },
    { key: 'instances', label: 'Instances', to: `${base}/instances`, active: (p) => under(p, `${base}/instances`) },
    { key: 'logs', label: 'Logs', to: `${base}/logs`, active: (p) => under(p, `${base}/logs`) },
    { key: 'workflow', label: 'Workflow', to: `${base}/workflow`, active: (p) => under(p, `${base}/workflow`) },
    { key: 'yaml', label: 'YAML', to: `${base}/yaml`, active: (p) => under(p, `${base}/yaml`) },
  ];
}

// statusMode is the status view a URL names: /status/overview, /status/graph (or
// /status/application-graph), or the resource graph at /status (or /status/resource-graph).
export function statusMode(view?: string): 'overview' | 'resource-graph' | 'application-graph' {
  if (view === 'overview') {
    return 'overview';
  }
  return view === 'graph' || view === 'application-graph' ? 'application-graph' : 'resource-graph';
}

// A tab may sit in a labelled group; one that can add has a + that opens its
// add dialog.
export type Tab = {
  key: string;
  label: string;
  to: string;
  active: (path: string) => boolean;
  group?: string;
  canAdd?: boolean;
};

// appTabs are the application page's tabs, in the order a reader builds an
// application up: what starts it, what it reads, what it runs, its rules, then
// how it is delivered and where, then what is done to it once it runs.
// operations is whether the cluster serves Operations at all. An application its
// template makes has its settings in place of the Configure tabs.
export function appTabs(appName: string, operations = false, fromTemplate = false): Tab[] {
  const base = `/applications/${appName}`;
  const config = (section: string) => ({
    to: `${base}/config/${section}`,
    active: (path: string) => path.startsWith(`${base}/config/${section}`),
    group: 'Configure',
    canAdd: true,
  });
  const tabs: Tab[] = [
    { key: 'overview', label: 'Overview', to: `${base}/config`, active: (path) => path === `${base}/config` },
    ...(fromTemplate
      ? [
          {
            key: 'template',
            label: 'Settings',
            to: `${base}/template`,
            active: (path: string) => path === `${base}/template`,
          },
        ]
      : []),
    { key: 'triggers', label: 'Triggers', ...config('triggers') },
    { key: 'webhooks', label: 'Webhooks', ...config('webhooks') },
    { key: 'sources', label: 'Sources', ...config('sources') },
    { key: 'components', label: 'Components', ...config('components') },
    { key: 'policies', label: 'Policies', ...config('policies') },
    {
      key: 'workflows',
      group: 'Deploy',
      label: 'Workflows',
      to: `${base}/workflows`,
      active: (path) => path.startsWith(`${base}/workflows`),
    },
    {
      key: 'environments',
      group: 'Deploy',
      label: 'Environments',
      to: `${base}/environments`,
      active: (path) => path.startsWith(`${base}/environments`) || path.startsWith(`${base}/envbinding`),
    },
    {
      key: 'revisions',
      group: 'Deploy',
      label: 'Revisions',
      to: `${base}/revisions`,
      active: (path) => path.startsWith(`${base}/revisions`),
    },
    ...(operations
      ? [
          {
            key: 'operations',
            group: 'Operate',
            label: 'Operations',
            to: `${base}/operations`,
            active: (path: string) => path.startsWith(`${base}/operations`),
          },
        ]
      : []),
  ];
  return fromTemplate ? tabs.filter((t) => t.group !== 'Configure') : tabs;
}
