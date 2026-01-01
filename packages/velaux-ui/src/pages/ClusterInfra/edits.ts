import type { ExpressionVariable, Suggested } from '../../extends/ExpressionEditor/completion';
import { suggest } from '../../extends/ExpressionEditor/completion';
import type {
  Blueprint,
  FleetCluster,
  Parameter,
  Plane,
  PlaneSpec,
  Publication,
  SpecChange,
  WrittenBlueprint,
  WrittenBlueprintPlane,
  WrittenPlane,
  WrittenShared,
} from './types';
import { versionOf } from './model';

// sectionTitles is what a page heads each section with.
export const sectionTitles: Record<string, string> = {
  planes: 'Planes',
  requires: 'Requires',
  components: 'Components',
  sources: 'Sources',
  policies: 'Policies',
  workflow: 'Workflow',
  triggers: 'Triggers',
  parameters: 'Parameters',
  outputs: 'Outputs',
  details: 'Details',
  connection: 'Connection',
  blueprint: 'Blueprint',
  shared: 'Shared',
  properties: 'Properties',
  namePrefix: 'Name Prefix',
  labels: 'Labels',
  placementLabels: 'Placement Labels',
};

// nextVersion is the minor version after the newest, which a person can change.
export function nextVersion(newest?: string): string {
  const at = /^v?(\d+)\.(\d+)\./.exec(newest || '');
  return at ? `v${at[1]}.${Number(at[2]) + 1}.0` : 'v1.0.0';
}

// isVersion is whether text is a version KubeVela can publish: three numbers, and what may follow them.
export const isVersion = (text: string) =>
  /^v?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$/.test(text.trim());

type Say = (s: string) => string;

const shown = (path: string, v: unknown) => (path === 'ref.revision' ? versionOf(String(v)) : String(v));

// changeTexts says a change in a few words each: one for each field that is not the same.
export function changeTexts(c: SpecChange, t: Say): string[] {
  const name = c.section === 'details' ? '' : c.name || '';
  switch (c.kind) {
    case 'added':
      return [`${t('Added')} ${name || t(titled(c.name))}`.trim()];
    case 'removed':
      return [`${t('Removed')} ${name || t(titled(c.name))}`.trim()];
    case 'moved':
      return [t('Steps in a new order')];
  }
  return (c.fields || []).map((f) => {
    if (c.section === 'sources' && f.path === 'autoUpdate') {
      return `${name}: ${t(f.to ? 'changes applied automatically' : 'changes applied when the plane next runs')}`;
    }
    const trait = /^traits\.([^.]+)$/.exec(f.path);
    if (trait) {
      return `${name}: ${t(`trait ${f.kind}`)} ${trait[1]}`;
    }
    const field = f.path === 'ref.revision' ? '' : f.path.replace(/^(properties|valueFrom)\./, '');
    const at = c.section === 'details' ? t(titled(c.name, f.path)) : [name, field].filter(Boolean).join(': ');
    const { from, to } = f;
    if (from !== undefined && to !== undefined) {
      return `${at} ${shown(f.path, from)} → ${shown(f.path, to)}`.trim();
    }
    // A plane with no version written takes its newest.
    if (f.path === 'ref.revision') {
      const newest = t('Latest When Published');
      return `${at} ${from === undefined ? newest : shown(f.path, from)} → ${
        to === undefined ? newest : shown(f.path, to)
      }`;
    }
    if (f.kind === 'added' && to !== undefined) {
      return `${at} ${shown(f.path, to)}`;
    }
    return `${at} ${t(f.kind)}`;
  });
}

const details: Record<string, string> = {
  requirements: 'Minimum Kubernetes Version',
  inPlace: 'Updated in Place',
  'inPlace.from': 'From Version',
};

// titled is what the page calls a detail of a plane or a blueprint, or one field of it.
const titled = (name = '', path = '') =>
  details[`${name}.${path}`] || details[name] || (name ? name[0].toUpperCase() + name.slice(1) : '');

// changesBySection is the words for each change under the section it is in, in the order of the sections.
export function changesBySection(changes: SpecChange[], t: Say): Array<{ section: string; texts: string[] }> {
  const out: Array<{ section: string; texts: string[] }> = [];
  for (const c of changes) {
    let at = out.find((x) => x.section === c.section);
    if (!at) {
      at = { section: c.section, texts: [] };
      out.push(at);
    }
    at.texts.push(...changeTexts(c, t));
  }
  return out;
}

// markOf is how a row of a section differs from the newest version, where there is one.
export function markOf(p: Publication, section: string, name: string): 'Added' | 'Changed' | undefined {
  const c = p.changes?.find((x) => x.section === section && x.name === name);
  return c && (c.kind === 'added' ? 'Added' : 'Changed');
}

const without = (all: string[] | undefined, name: string) => {
  const left = (all || []).filter((x) => x !== name);
  return left.length ? left : undefined;
};

// putNamed puts one in a list in place of the one of its name, or at the end.
export const putNamed = <T extends { name: string }>(all: T[] | undefined, one: T): T[] =>
  (all || []).some((x) => x.name === one.name)
    ? (all || []).map((x) => (x.name === one.name ? one : x))
    : [...(all || []), one];

export const dropNamed = <T extends { name: string }>(all: T[] | undefined, name: string): T[] =>
  (all || []).filter((x) => x.name !== name);

// dropComponent takes a component out, and out of what waits for it.
export const dropComponent = <T extends Pick<WrittenPlane, 'components'>>(spec: T, name: string): T => ({
  ...spec,
  components: dropNamed(spec.components, name).map((c) => ({ ...c, dependsOn: without(c.dependsOn, name) })),
});

// dropPlane takes a plane out of a blueprint, and out of what waits for it.
export const dropPlane = (spec: WrittenBlueprint, name: string): WrittenBlueprint => ({
  ...spec,
  planes: dropNamed(spec.planes, name).map((p) => ({ ...p, dependsOn: without(p.dependsOn, name) })),
});

// usersOf is the use other parts of a plane make of a component, which removing it would leave with nothing.
export const usersOf = (spec: Pick<WrittenPlane, 'outputs'>, name: string): string[] =>
  (spec.outputs || []).filter((o) => o.valueFrom.component === name).map((o) => o.name);

// canFollow is the names that one can depend on: those that do not wait for it already.
export function canFollow(all: Array<{ name: string; dependsOn?: string[] }>, name?: string): string[] {
  const waits = (at: string, seen: string[]): boolean =>
    at === name ||
    (!seen.includes(at) && (all.find((x) => x.name === at)?.dependsOn || []).some((d) => waits(d, [...seen, at])));
  return all.map((x) => x.name).filter((x) => !name || !waits(x, []));
}

// behind is the blueprints that name another version of a plane than revision, as they are written now. One that names none
// takes the newest when it is published.
export const behind = (blueprints: Blueprint[], plane: Plane, revision: string): Blueprint[] =>
  blueprints.filter(
    (b) =>
      (b.metadata.namespace || '') === (plane.metadata.namespace || '') &&
      b.unpublished.spec.planes.some(
        (x) => x.ref.name === plane.metadata.name && !!x.ref.revision && x.ref.revision !== revision
      )
  );

// moveTo has a blueprint take a plane at a revision, wherever it names one.
export const moveTo = (spec: WrittenBlueprint, plane: string, revision: string): WrittenBlueprint => ({
  ...spec,
  planes: (spec.planes || []).map((p) =>
    p.ref.name === plane && p.ref.revision ? { ...p, ref: { ...p.ref, revision } } : p
  ),
});

export const variable = (name: string, type: string, description?: string, children?: ExpressionVariable[]) => ({
  name,
  type,
  description,
  children,
});

const clusterVariables: ExpressionVariable[] = [
  variable('name', 'string', 'Name of the cluster'),
  variable('labels', 'object', 'Labels of the cluster'),
];

// poolVariables is what the parameters of an Operation of a pool can read, where labels are those of the pool's template.
export const poolVariables = (labels: Record<string, string> = {}): ExpressionVariable[] => [
  variable('context', 'object', undefined, [
    variable('cluster', 'object', undefined, [
      variable('name', 'string', 'Name of the cluster'),
      variable('index', 'int', 'Number of the cluster in the pool, from 0'),
      variable(
        'labels',
        'object',
        'Labels of the cluster',
        Object.keys(labels)
          .sort()
          .map((l) => variable(l, 'string'))
      ),
    ]),
    variable('pool', 'object', undefined, [variable('name', 'string', 'Name of the pool')]),
  ]),
];

// suggestParameters is what may come next in the parameters of an Operation of a pool, whose $( ) is CEL.
export function suggestParameters(before: string, labels?: Record<string, string>): Suggested {
  const { items, replace } = suggest(before, {
    enabled: true,
    optedIn: true,
    surface: '',
    variables: poolVariables(labels),
  });
  // How suggest describes a $( ) is about Applications.
  return { items: items.map((i) => (i.label === '$( )' ? { ...i, documentation: undefined } : i)), replace };
}

// planeVariables is what the properties of a plane can read.
export const planeVariables = (spec: WrittenPlane, parameters: Parameter[], sources: boolean): ExpressionVariable[] => [
  ...(parameters.length
    ? [
        variable(
          'parameter',
          'object',
          undefined,
          parameters.map((p) => variable(p.name, p.type || 'any', p.description))
        ),
      ]
    : []),
  ...(sources && spec.sources?.length
    ? [
        variable(
          'source',
          'object',
          undefined,
          spec.sources.map((s) => variable(s.name, 'object', s.type))
        ),
      ]
    : []),
  variable('context', 'object', undefined, [
    variable('cluster', 'object', undefined, clusterVariables),
    variable('planes', 'object', 'Outputs of the planes this one depends on'),
    variable('shared', 'object', 'Outputs of shared infrastructure'),
    variable('requires', 'object', 'Outputs of the clusters that the blueprint requires'),
  ]),
];

// sharedOutputs is what can be read of shared infrastructure, by the name it is read by.
export const sharedOutputs = (
  uses: Record<string, { name: string }> | undefined,
  all: FleetCluster[] = []
): ExpressionVariable =>
  variable(
    'shared',
    'object',
    'Outputs of shared infrastructure',
    Object.entries(uses || {}).map(([alias, { name }]) =>
      variable(
        alias,
        'object',
        name,
        (all.find((c) => c.metadata.name === name)?.shared?.plane.outputs || []).map((o) => variable(o.name, 'string'))
      )
    )
  );

// sharedVariables is what the properties of shared infrastructure can read.
export const sharedVariables = (
  spec: WrittenShared,
  labels: Record<string, string>,
  all: FleetCluster[]
): ExpressionVariable[] => [
  ...(spec.plane.sources?.length
    ? [
        variable(
          'source',
          'object',
          undefined,
          spec.plane.sources.map((s) => variable(s.name, 'object', s.type))
        ),
      ]
    : []),
  variable('context', 'object', undefined, [
    variable('infrastructure', 'object', undefined, [
      variable('name', 'string', 'Name of the shared infrastructure'),
      variable(
        'labels',
        'object',
        'Labels of the shared infrastructure',
        Object.keys(labels).map((k) => variable(k, 'string'))
      ),
    ]),
    ...(Object.keys(spec.shared || {}).length ? [sharedOutputs(spec.shared, all)] : []),
  ]),
];

const uiTypes = { string: 'Input', int: 'Number', number: 'Number', bool: 'Switch' };

// settingsForm is the form for what a blueprint sets on a plane, or undefined where the plane takes more than plain values, or
// the blueprint sets what it does not list. given is what has a value without it.
export function settingsForm(
  parameters: Parameter[] | undefined,
  values: Record<string, any> = {},
  given: string[] = []
) {
  const all = parameters || [];
  if (all.some((p) => !p.type) || Object.keys(values).some((k) => !all.some((p) => p.name === k))) {
    return undefined;
  }
  return all.map((p, i) => ({
    jsonKey: p.name,
    label: p.name,
    description: p.description,
    sort: i,
    uiType: uiTypes[p.type!],
    validate: { required: !!p.required && !given.includes(p.name) },
  }));
}

// settingTexts is what a blueprint sets on a plane, in one line each.
export const settingTexts = (p: WrittenBlueprintPlane) =>
  Object.entries(p.properties || {}).map(([k, v]) => `${k}: ${typeof v === 'object' ? JSON.stringify(v) : v}`);

// blank is whether there is nothing in v, so that it can be left out.
export const blank = (v: unknown) =>
  v === undefined || v === null || v === '' || (typeof v === 'object' && !Object.keys(v as object).length);

// parameterDefault reads what was typed as a default for its type. It is undefined for none, and null where it is no such value.
export function parameterDefault(type: Parameter['type'], text: string): string | number | boolean | undefined | null {
  const v = text.trim();
  if (!v) {
    return undefined;
  }
  switch (type) {
    case 'bool':
      return v === 'true' ? true : v === 'false' ? false : null;
    case 'int':
      return /^-?\d+$/.test(v) ? Number(v) : null;
    case 'number':
      return Number.isNaN(Number(v)) ? null : Number(v);
    default:
      return text;
  }
}

// definitionsOf is the definitions a published plane is made of, each with its version, or latest where it has none.
export function definitionsOf(spec: PlaneSpec | undefined, latest: string): string[] {
  const types = [
    ...(spec?.components || []).flatMap((c) => [c.type, ...(c.traits || [])]),
    ...(spec?.sources || []).map((s) => s.type),
  ];
  return [...new Set(types)].map((x) => {
    const [name, version] = x.split('@');
    // A crate's type names its API line, which is its version.
    return version ? `${name} ${version}` : name.includes('/') ? name : `${name} ${latest}`;
  });
}
