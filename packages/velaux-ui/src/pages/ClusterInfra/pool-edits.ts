import type { UIParam } from '@velaux/data';

import type { ExpressionVariable } from '../../extends/ExpressionEditor/completion';
import { blank, settingsForm, sharedOutputs, variable } from './edits';
import { stageOf, versionOf } from './model';
import type {
  BlueprintRef,
  BlueprintSpec,
  CredentialProvider,
  FleetCluster,
  InPlace,
  Plane,
  PlaneSpec,
  Pool,
  RequirementStatus,
  SpecChange,
  Stage,
  WrittenMetric,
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

const removals = { detach: 'Remove Its Credentials', orphan: 'Keep Its Credentials' };
export const removalLabel = (policy?: 'detach' | 'orphan') => removals[policy || 'detach'];

const refText = (ref: BlueprintRef | undefined, t: Say) =>
  ref ? `${ref.name} (${ref.revision ? versionOf(ref.revision) : t('Latest')})` : t('None');

// templateChanges is how a pool's template differs from the one that is applied, in the words of the page.
export function templateChanges(was: WrittenTemplate, now: WrittenTemplate, pool: string, t: Say): SpecChange[] {
  const out: SpecChange[] = [];
  const keys = (key: 'shared' | 'properties') => [
    ...new Set([was, now].flatMap((x) => Object.keys(x.spec[key] || {}))),
  ];
  for (const name of keys('shared')) {
    const [from, to] = [was, now].map((x) => x.spec.shared?.[name]?.name);
    if (!from || !to) {
      out.push({ section: 'shared', name, kind: from ? 'removed' : 'added' });
    } else if (from !== to) {
      out.push({ section: 'shared', name, kind: 'changed', fields: [{ path: '', kind: 'changed', from, to }] });
    }
  }
  for (const name of keys('properties')) {
    const fields = fieldChanges(was.spec.properties?.[name] || {}, now.spec.properties?.[name] || {});
    if (fields.length) {
      out.push({ section: 'properties', name, kind: 'changed', fields });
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

// Effect is what applying a changed template does to the clusters a pool has: a new cluster for each, changes to those there
// are, one or the other as what they read says, or nothing.
export type Effect = 'replaced' | 'updated' | 'either' | 'none';

// effectOf is the effect of changes, going by what each plane of the blueprint can have changed in place.
export function effectOf(
  changes: SpecChange[],
  planes: Array<{ name: string; stage?: Stage; inPlace?: InPlace }> | undefined
): Effect {
  const of = (c: SpecChange): Effect => {
    if (c.section === 'namePrefix') {
      return 'none';
    }
    // Only the planes that read it know, and one that is new is read by none.
    if (c.section === 'shared') {
      return c.kind === 'added' ? 'updated' : 'either';
    }
    if (c.section !== 'properties') {
      return 'replaced';
    }
    const plane = planes?.find((p) => p.name === c.name);
    if (!plane) {
      return planes ? 'updated' : 'either';
    }
    const fixed = (path: string) => !plane.inPlace?.parameters?.includes(path.split('.')[0]);
    return plane.stage === 'provision' && c.fields?.some((f) => fixed(f.path)) ? 'replaced' : 'updated';
  };
  const all = changes.map(of);
  return (['replaced', 'either', 'updated'] as const).find((x) => all.includes(x)) || 'none';
}

// Part is a plane of a blueprint, with what can be set on it. given is what the blueprint sets itself.
export interface Part {
  name: string;
  ref: string;
  stage: Stage;
  dependsOn?: string[];
  given: string[];
  revision?: string;
  plane?: Plane;
  spec?: PlaneSpec;
}

// partsOf is the planes of a version of a blueprint. planes is those of its namespace.
export const partsOf = (of: BlueprintSpec, planes: Plane[]): Part[] =>
  of.planes.map((p) => {
    const plane = planes.find((x) => x.metadata.name === p.ref.name);
    const at = plane?.revisions.find((r) => r.name === p.ref.revision) || plane?.revisions[0];
    return {
      name: p.name,
      ref: p.ref.name,
      stage: stageOf(p),
      dependsOn: p.dependsOn,
      given: Object.keys(p.settings || {}),
      revision: at?.name,
      plane,
      spec: at?.spec,
    };
  });

type Properties = Record<string, Record<string, any>>;

// unset is each value that a plane needs and that nothing gives it.
export const unset = (parts: Part[], properties: Properties = {}): string[] =>
  parts.flatMap((p) =>
    (p.spec?.parameters || [])
      .filter((x) => x.required && !p.given.includes(x.name) && blank(properties[p.name]?.[x.name]))
      .map((x) => `${p.name}: ${x.name}`)
  );

// partsForm is one form for what can be set on several planes, but for what their blueprint sets and what is more than a
// plain value. A field is called plane/parameter.
export const partsForm = (parts: Part[]) =>
  parts.flatMap((p) =>
    (settingsForm((p.spec?.parameters || []).filter((x) => x.type && !p.given.includes(x.name))) || []).map((f) => ({
      ...f,
      jsonKey: `${p.name}/${f.jsonKey}`,
      label: `${p.name}: ${f.label}`,
    }))
  );

export const toForm = (properties: Properties = {}): Record<string, any> =>
  Object.fromEntries(
    Object.entries(properties).flatMap(([plane, set]) => Object.entries(set).map(([k, v]) => [`${plane}/${k}`, v]))
  );

export function fromForm(values: Record<string, any>): Properties | undefined {
  const out: Properties = {};
  for (const [key, v] of Object.entries(values)) {
    const [plane, name] = key.split('/');
    if (!blank(v)) {
      out[plane] = { ...out[plane], [name]: v };
    }
  }
  return Object.keys(out).length ? out : undefined;
}

// atATime is how many clusters are replaced together, where it can be said without the size of the pool.
export function atATime(spec: Pick<WrittenPool, 'updateStrategy'>): number | undefined {
  const { maxSurge = 1, maxUnavailable = 0 } = spec.updateStrategy || {};
  const all = [maxSurge, maxUnavailable].map((x) => (/^\d+$/.test(String(x)) ? Number(x) : NaN));
  const sum = all[0] + all[1];
  return Number.isNaN(sum) ? undefined : sum || 1;
}

export const waits = (spec: Pick<WrittenPool, 'updateStrategy'>) => spec.updateStrategy?.type === 'OnDelete';

export type Size = {
  auto: boolean;
  replicas: number;
  min: number;
  max: number;
  targets: Record<'cpu' | 'memory', string>;
  capacities: Record<'cpu' | 'memory', string>;
};

export const resources = ['cpu', 'memory'] as const;

// sizeFrom is the size of spec as the form has it. desired is how many clusters there are to be now, for one that becomes fixed.
export const sizeFrom = (spec?: Pick<WrittenPool, 'replicas' | 'autoscaling'>, desired?: number): Size => {
  const auto = spec?.autoscaling;
  const of = (r: 'cpu' | 'memory') => auto?.metrics?.find((m) => m.resource === r);
  const each = (get: (m?: WrittenMetric) => string) => ({ cpu: get(of('cpu')), memory: get(of('memory')) });
  return {
    auto: !!auto,
    replicas: spec?.replicas ?? desired ?? auto?.minReplicas ?? 1,
    min: auto?.minReplicas ?? Math.max(1, spec?.replicas || 1),
    max: auto?.maxReplicas ?? Math.max(3, spec?.replicas || 1),
    targets: auto ? each((m) => (m ? String(m.target) : '')) : { cpu: '60', memory: '' },
    capacities: each((m) => m?.memberCapacity || ''),
  };
};

// sizeInto is spec with the size in place of its own, and what the form does not show of it kept.
export function sizeInto(
  spec: WrittenPool,
  s: Size,
  after?: { scaleUpAfter: string; scaleDownAfter: string }
): WrittenPool {
  const { replicas: _replicas, autoscaling: was, ...rest } = spec;
  if (!s.auto) {
    return { ...rest, replicas: s.replicas };
  }
  const metrics = resources
    .filter((r) => s.targets[r])
    .map((r): WrittenMetric => {
      const { memberCapacity: _capacity, ...m } = was?.metrics?.find((x) => x.resource === r) || {
        type: 'Utilization' as const,
        resource: r,
        target: 0,
      };
      return { ...m, target: Number(s.targets[r]), ...(s.capacities[r] && { memberCapacity: s.capacities[r].trim() }) };
    });
  return { ...rest, autoscaling: { ...was, ...after, minReplicas: s.min, maxReplicas: s.max, metrics } };
}

// shrinks is whether a pool with the size of next can have fewer clusters than it can now.
export function shrinks(was: WrittenPool, next: WrittenPool, desired: number): boolean {
  const [a, b] = [was.autoscaling, next.autoscaling];
  if (b) {
    const [least, most] = a ? [a.minReplicas, a.maxReplicas] : [was.replicas || 0, was.replicas || 0];
    return b.minReplicas < least || b.maxReplicas < most;
  }
  return (next.replicas || 0) < (a ? Math.max(desired, a.minReplicas) : was.replicas || 0);
}

// keeping is the spec with what becomes of clusters with data, and how many applications can hold, where there is a limit.
export function keeping(spec: WrittenPool, deleteData: boolean, held: string): WrittenPool {
  const { deleteData: _data, maxHeldReplicas: _held, ...rest } = spec;
  return { ...rest, ...(deleteData && { deleteData }), ...(held.trim() && { maxHeldReplicas: Number(held) }) };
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

// poolVariables is what a pool's template can read. planes is the outputs of the Provision planes, which only a connection
// can read.
export const poolVariables = (
  template: WrittenTemplate,
  shared: FleetCluster[] = [],
  requirements: RequirementStatus[] = [],
  planes: Array<{ name: string; outputs: string[] }> = []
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
    ...(Object.keys(template.spec.shared || {}).length ? [sharedOutputs(template.spec.shared, shared)] : []),
    ...(planes.length
      ? [
          variable(
            'planes',
            'object',
            'Outputs of the Provision planes',
            planes.map((p) =>
              variable(
                p.name,
                'object',
                undefined,
                p.outputs.map((o) => variable(o, 'string'))
              )
            )
          ),
        ]
      : []),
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

// memberOf is a cluster of a pool to show as an example, or a name that one could have.
export const memberOf = (name: string, pool?: Pool) => pool?.status.members?.[0]?.name || `${name}-7f3ka`;
