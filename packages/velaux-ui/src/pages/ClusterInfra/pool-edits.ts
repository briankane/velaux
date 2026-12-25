import type { UIParam } from '@velaux/data';

import type { ExpressionVariable } from '../../extends/ExpressionEditor/completion';
import { versionOf } from './model';
import type {
  BlueprintRef,
  CredentialProvider,
  Pool,
  RequirementStatus,
  SpecChange,
  WrittenComponent,
  WrittenPool,
  WrittenTemplate,
} from './types';

type Say = (s: string) => string;
type Fields = NonNullable<SpecChange['fields']>;

const isObject = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);

// same is whether two values say the same, in whatever order their fields are. One that is not set is as one set to nothing.
export function same(a: unknown, b: unknown): boolean {
  if (isObject(a) && isObject(b)) {
    return [...new Set([...Object.keys(a), ...Object.keys(b)])].every((k) => same(a[k], b[k]));
  }
  if (Array.isArray(a) && Array.isArray(b)) {
    return a.length === b.length && a.every((x, i) => same(x, b[i]));
  }
  return a === b || (a ?? undefined) === (b ?? undefined);
}

// setOnly is an object without what is not set in it.
export const setOnly = <T extends object>(of: T): T =>
  Object.fromEntries(Object.entries(of).filter(([, v]) => v !== undefined)) as T;

const short = (v: unknown) =>
  ['string', 'number', 'boolean'].includes(typeof v) && String(v).length <= 60 ? v : undefined;

// fieldChanges is each value that is not the same, by its path.
export function fieldChanges(was: unknown, now: unknown, path = ''): Fields {
  if (same(was, now)) {
    return [];
  }
  const at = (k: string | number) => (path ? `${path}.${k}` : String(k));
  if (isObject(was) && isObject(now)) {
    return [...new Set([...Object.keys(was), ...Object.keys(now)])].flatMap((k) => fieldChanges(was[k], now[k], at(k)));
  }
  if (Array.isArray(was) && Array.isArray(now) && was.length === now.length && was.every(isObject)) {
    return was.flatMap((x, i) => fieldChanges(x, now[i], at(i)));
  }
  const kind = was === undefined ? 'added' : now === undefined ? 'removed' : 'changed';
  return [{ path, kind, from: short(was), to: short(now) }];
}

const componentFields = (was: WrittenComponent, now: WrittenComponent): Fields => {
  const { traits: before = [], ...a } = was;
  const { traits: after = [], ...b } = now;
  const types = [...new Set([...before, ...after].map((x) => x.type))];
  return [
    ...fieldChanges(a, b),
    ...types.flatMap((type): Fields => {
      const [x, y] = [before, after].map((all) => all.find((z) => z.type === type));
      return same(x, y) ? [] : [{ path: `traits.${type}`, kind: !x ? 'added' : !y ? 'removed' : 'changed' }];
    }),
  ];
};

const removals = { detach: 'Remove Its Credentials', orphan: 'Keep Its Credentials' };
export const removalLabel = (policy?: 'detach' | 'orphan') => removals[policy || 'detach'];

const refText = (ref: BlueprintRef | undefined, t: Say) =>
  ref ? `${ref.name} (${ref.revision ? versionOf(ref.revision) : t('Newest')})` : t('None');

// templateChanges is how a pool's template differs from the one that is applied, in the words of the page.
export function templateChanges(was: WrittenTemplate, now: WrittenTemplate, pool: string, t: Say): SpecChange[] {
  const out: SpecChange[] = [];
  const names = [...new Set([...was.components, ...now.components].map((c) => c.name))];
  for (const name of names) {
    const [a, b] = [was, now].map((x) => x.components.find((c) => c.name === name));
    if (!a || !b) {
      out.push({ section: 'components', name, kind: a ? 'removed' : 'added' });
      continue;
    }
    const fields = componentFields(a, b);
    if (fields.length) {
      out.push({ section: 'components', name, kind: 'changed', fields });
    }
  }
  const add = (section: string, fields: Fields) => fields.length && out.push({ section, kind: 'changed', fields });
  const one = (path: string, from: string | number, to: string | number): Fields =>
    from === to ? [] : [{ path, kind: 'changed', from, to }];
  const [p, q] = [was, now].map((x) => x.spec.credential?.credentialProvider);
  add('connection', [
    ...one('', p?.name || t('None'), q?.name || t('None')),
    ...fieldChanges(p?.config || {}, q?.config || {}),
    ...one(
      t('When a Cluster Is Removed'),
      t(removalLabel(was.spec.deletionPolicy)),
      t(removalLabel(now.spec.deletionPolicy))
    ),
    ...one(t('Check Every'), was.spec.probeIntervalSeconds || 30, now.spec.probeIntervalSeconds || 30),
    ...one(t('Fail After'), was.spec.probeTimeoutSeconds || 10, now.spec.probeTimeoutSeconds || 10),
  ]);
  add('blueprint', one('', refText(was.spec.blueprintRef, t), refText(now.spec.blueprintRef, t)));
  add('namePrefix', one('', was.namePrefix || pool, now.namePrefix || pool));
  for (const key of ['labels', 'placementLabels'] as const) {
    add(
      key,
      fieldChanges(was[key] || {}, now[key] || {}).map((f) =>
        f.kind === 'changed' ? f : { path: f.path, kind: f.kind }
      )
    );
  }
  return out;
}

// atATime is how many clusters are replaced together, where it can be said without the size of the pool.
export function atATime(spec: Pick<WrittenPool, 'updateStrategy'>): number | undefined {
  const { maxSurge = 1, maxUnavailable = 0 } = spec.updateStrategy || {};
  const all = [maxSurge, maxUnavailable].map((x) => (/^\d+$/.test(String(x)) ? Number(x) : NaN));
  const sum = all[0] + all[1];
  return Number.isNaN(sum) ? undefined : sum || 1;
}

export const waits = (spec: Pick<WrittenPool, 'updateStrategy'>) => spec.updateStrategy?.type === 'OnDelete';

// shrinks is whether a pool with the size of next can have fewer clusters than it can now.
export function shrinks(was: WrittenPool, next: WrittenPool, desired: number): boolean {
  const [a, b] = [was.autoscaling, next.autoscaling];
  if (b) {
    const [least, most] = a ? [a.minReplicas, a.maxReplicas] : [was.replicas || 0, was.replicas || 0];
    return b.minReplicas < least || b.maxReplicas < most;
  }
  return (next.replicas || 0) < (a ? Math.max(desired, a.minReplicas) : was.replicas || 0);
}

// shortDuration is a duration as KubeVela gives it, 10m0s, without the parts that are nothing.
export const shortDuration = (d?: string) => (d || '').replace(/([hm])0s$/, '$1').replace(/h0m$/, 'h');
export const isDuration = (d: string) => /^(\d+(\.\d+)?(ms|s|m|h))+$/.test(d.trim());
export const isQuantity = (q: string) => /^\d+(\.\d+)?(m|k|Ki|M|Mi|G|Gi|T|Ti)?$/.test(q.trim());
// countOf reads a number of clusters, or a part of them.
export const countOf = (v: string): number | string | undefined =>
  /^\d+$/.test(v.trim()) ? Number(v) : /^\d+%$/.test(v.trim()) ? v.trim() : undefined;

const labelPart = /^([A-Za-z0-9]([-A-Za-z0-9_.]{0,61}[A-Za-z0-9])?)$/;
// labelsError is what is wrong with labels as they are typed.
export function labelsError(rows: Array<[string, string]>): string | undefined {
  const keys = rows.map(([k]) => k);
  const key = (k: string) => {
    const [name, prefix, more] = k.split('/').reverse();
    return (
      more === undefined &&
      labelPart.test(name) &&
      (prefix === undefined || /^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$/.test(prefix))
    );
  };
  if (new Set(keys).size !== keys.length) {
    return 'A label can only be set once';
  }
  return keys.every(key) && rows.every(([, v]) => !v || labelPart.test(v))
    ? undefined
    : 'Letters, digits, hyphens, underscores and dots';
}

// evaluated puts what is known in place of the expressions in text, or gives nothing where one reads anything else.
export function evaluated(text: string, known: Record<string, string>): string | undefined {
  const out = text.replace(/\$\(\s*([\w.-]+)\s*\)/g, (whole, path) => known[path] ?? whole);
  return out.includes('$(') ? undefined : out;
}

// example is what an expression can read of one of a pool's clusters.
export const example = (
  pool: string,
  cluster: string,
  labels: Record<string, string> = {}
): Record<string, string> => ({
  'context.pool.name': pool,
  'context.cluster.name': cluster,
  ...Object.fromEntries(Object.entries(labels).map(([k, v]) => [`context.cluster.labels.${k}`, v])),
});

// connectionForm is the form for the settings of a credential provider, or undefined where they are written as YAML: the
// provider is not registered, a form cannot hold all it takes, or something is set that it does not take. elsewhere is
// whether the rest of the settings are read from somewhere else, so that nothing has to be filled in here.
export function connectionForm(
  provider: CredentialProvider | undefined,
  config: Record<string, unknown> = {},
  elsewhere = false
): UIParam[] | undefined {
  const all = provider?.settings;
  if (!all || Object.keys(config).some((k) => !all.some((p) => p.jsonKey === k))) {
    return undefined;
  }
  return elsewhere ? all.map((p) => ({ ...p, validate: { ...p.validate, required: false } })) : all;
}

// evaluatedSettings is each setting with an expression in it as it is for one cluster, by its path.
export function evaluatedSettings(of: unknown, known: Record<string, string>, path = ''): Array<[string, string]> {
  if (typeof of === 'string') {
    const at = of.includes('$(') ? evaluated(of, known) : undefined;
    return at === undefined ? [] : [[path, at]];
  }
  return of && typeof of === 'object'
    ? Object.entries(of).flatMap(([k, v]) => evaluatedSettings(v, known, path ? `${path}.${k}` : k))
    : [];
}

const variable = (name: string, type: string, description?: string, children?: ExpressionVariable[]) => ({
  name,
  type,
  description,
  children,
});

// poolVariables is what a pool's template can read. A connection can read what the components give out as well.
export const poolVariables = (
  template: WrittenTemplate,
  requirements: RequirementStatus[] = [],
  connection = false
): ExpressionVariable[] => [
  variable('context', 'object', undefined, [
    variable('cluster', 'object', undefined, [
      variable('name', 'string', 'Name of the cluster'),
      variable('index', 'integer', 'Number of the cluster in the pool'),
      variable(
        'labels',
        'object',
        'Labels of the cluster',
        Object.keys(template.labels || {}).map((k) => variable(k, 'string'))
      ),
    ]),
    variable('pool', 'object', undefined, [variable('name', 'string', 'Name of the pool')]),
    ...(requirements.length
      ? [
          variable(
            'requires',
            'object',
            'Outputs of the clusters that the blueprint requires',
            requirements.map((r) =>
              variable(r.name, 'object', r.blueprint, [
                variable(
                  'planes',
                  'object',
                  undefined,
                  (r.clusters?.[0]?.planes || []).map((p) =>
                    variable(
                      p.name,
                      'object',
                      undefined,
                      Object.keys(p.outputs || {}).map((o) => variable(o, 'string'))
                    )
                  )
                ),
              ])
            )
          ),
        ]
      : []),
  ]),
  ...(connection && template.components.length
    ? [
        variable(
          'component',
          'object',
          undefined,
          template.components.map((c) => variable(c.name, 'object', c.type))
        ),
      ]
    : []),
];

// copied is the template of a pool for another. A label that was the first's name is the other's, and so is its name prefix.
export function copied(from: WrittenPool, was: string, name: string): WrittenPool {
  const renamed = (labels?: Record<string, string>) =>
    labels && Object.fromEntries(Object.entries(labels).map(([k, v]) => [k, v === was ? name : v]));
  const { namePrefix: _was, ...template } = from.template;
  return {
    ...from,
    template: {
      ...template,
      ...(template.labels && { labels: renamed(template.labels) }),
      ...(template.placementLabels && { placementLabels: renamed(template.placementLabels) }),
    },
  };
}

// missing is what is still to be done before a pool can be created.
export const missing = (t: WrittenTemplate): string[] => [
  ...(t.components.length ? [] : ['Add a component that creates the cluster.']),
  ...(t.spec.credential ? [] : ['Set a credential provider under Connection.']),
];

// memberOf is a cluster of a pool to show as an example, or a name that one could have.
export const memberOf = (name: string, pool?: Pool) => pool?.status.members?.[0]?.name || `${name}-7f3ka`;
