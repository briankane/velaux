import { Button, Checkbox, Input, Loading, Message, Select, Switch } from '@alifd/next';
import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { AiOutlineDown, AiOutlineRight } from 'react-icons/ai';

import { loadAccess, loadReadables, loadRules, setAccess, setRules } from '../../api/tenantSettings';
import type {
  AccessLevel,
  AccessNode,
  AccessScope,
  TenantAccess,
  TenantReadables,
  TenantRules,
} from '../../api/tenantSettings';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { locale } from '../../utils/locale';
import { covers, isLevel, uniq } from './accessTree';
import { Operators } from './Operators';
import { Readables } from './Readables';
import { ruleId, Rules } from './Rules';

const t = (s: string) => i18n.t(s).toString();

/** definitionTypes are the types in the order they are listed, by the name their roles have. */
const definitionTypes: Array<[string, string]> = [
  ['sources', 'Sources'],
  ['components', 'Components'],
  ['traits', 'Traits'],
  ['workflowsteps', 'Workflow Steps'],
  ['policies', 'Policies'],
];

const labels: Record<string, string> = {
  ...Object.fromEntries(definitionTypes),
  read: 'Reads',
  list: 'Lists',
  write: 'Writes',
  standard: 'Standard',
  privileged: 'Privileged',
};

const effects = ['read', 'list', 'write'];

/** titled is a category as a label: ci-integration is CI Integration. */
const titled = (s: string) =>
  s
    .split(/[- ]/)
    .map((w) => w.charAt(0).toUpperCase() + w.slice(1))
    .join(' ');

const say = (s: string) => t(labels[s] || titled(s).replace(/^Ci\b/, 'CI'));

/** describe names a level as people read it, such as "aws Traits". */
const describe = (l: AccessLevel) =>
  l.name ||
  [
    l.module,
    l.tree === 'definition' && l.set ? say(l.set) : '',
    ...(l.groups || []).map(say),
    l.version || (l.prerelease ? t('Prerelease') : ''),
    l.type ? say(l.type) : '',
  ]
    .filter(Boolean)
    .join(' ') ||
  t(
    { package: 'All Packages', template: 'All Templates', operation: 'All Operations', definition: 'All Definitions' }[
      l.tree
    ]
  );

/** ruleSections are the Platform's rules, shown to a Tenant that was given some: id, name and kind. */
const ruleSections: Array<[string, string, 'cluster' | 'namespace']> = [
  ['clusterRules', 'Cluster-Wide Kinds', 'cluster'],
  ['namespaceRules', 'Platform Namespaces', 'namespace'],
];

const sameList = (a: string[], b: string[]) => [...a].sort().join() === [...b].sort().join();

/** builtIn is where definitions of no module are listed. It is no level, so there is nothing to tick. */
const builtIn = '';

/** AccessTab ticks what a Tenant may use, what all its projects get, or what one gets on top. */
export const AccessTab = ({ tenant, alias }: { tenant: string; alias: string }) => {
  const [at, setAt] = useState<{ scope: AccessScope; project?: string }>({ scope: 'tenant' });
  const [access, setData] = useState<TenantAccess>();
  const [readables, setReadables] = useState<TenantReadables>();
  const [ticked, setTicked] = useState<string[]>([]);
  const [limited, setLimited] = useState(false);
  const [error, setError] = useState('');
  const [section, setSection] = useState('all');
  const [query, setQuery] = useState('');
  const [open, setOpen] = useState<Record<string, boolean>>({});
  const [saving, setSaving] = useState(false);
  const [given, setGiven] = useState<TenantRules>();
  const [taken, setTaken] = useState<string[]>([]);

  const showRules = (r: TenantRules) => {
    setGiven(r);
    setTaken(r.rules.filter((x) => x.taken).map(ruleId));
  };
  const show = (a: TenantAccess) => {
    setData(a);
    setTicked(a.ticked);
    setLimited(!!a.limited);
  };
  const load = useCallback(() => {
    setData(undefined);
    setReadables(undefined);
    loadAccess(tenant, at.scope, at.project)
      .then(show)
      .catch((e: any) => setError(e?.Message || t('This could not be read')));
    loadReadables(tenant, at.project)
      .then(setReadables)
      .catch(() => setReadables({ items: [], canShare: false }));
    setGiven(undefined);
    if (at.scope !== 'limit') {
      loadRules(tenant, at.scope, at.project)
        .then(showRules)
        .catch(() => showRules({ rules: [], can: false }));
    }
  }, [tenant, at]);
  useEffect(load, [load]);

  const tree = useMemo(() => {
    const nodes = access?.nodes || [];
    const on = new Set(ticked);
    return {
      nodes,
      things: nodes.filter((n) => n.name),
      on,
      sources: [
        ...(access?.above || []).map((l) => ({ level: l as AccessLevel, from: l.from, role: '' })),
        ...nodes
          .filter((n) => on.has(n.role))
          .map((n) => ({ level: n as AccessLevel, from: describe(n), role: n.role })),
      ],
    };
  }, [access, ticked]);

  /** from is what ticks n already, if something does. */
  const from = (n: AccessNode) =>
    tree.sources.find((s) => (s.role ? covers(s.level, n) : covers(s.level, n) || isLevel(n, s.level)))?.from;

  const limit = at.scope === 'limit';
  const frozen = !access?.can || saving || (limit && !limited);

  /** box ticks n. within is what its row lists, where that is more than n itself holds. */
  const box = (n: AccessNode, text: React.ReactNode, within?: AccessNode[]) => {
    const by = from(n);
    const checked = !!by || tree.on.has(n.role);
    const some =
      !checked &&
      !n.name &&
      (within || tree.things.filter((x) => covers(n, x))).some((x) => tree.on.has(x.role) || !!from(x));
    return (
      <Checkbox
        key={n.role}
        checked={checked}
        indeterminate={some}
        disabled={!!by || frozen}
        onChange={(v: boolean) => setTicked(v ? [...ticked, n.role] : ticked.filter((r) => r !== n.role))}
      >
        <span title={by ? `${t('From')} ${by}` : undefined}>{text}</span>
      </Checkbox>
    );
  };

  const deprecated = (n?: AccessNode) =>
    n?.deprecated ? (
      <span className="access-tag" title={n.deprecated === 'true' ? undefined : n.deprecated}>
        <Translation>Deprecated</Translation>
      </span>
    ) : null;

  const find = (want: AccessLevel) => tree.nodes.find((n) => isLevel(n, want));

  /** facet is a row of the types or groups under a level. */
  const facet = (name: string, wants: AccessLevel[], text: (l: AccessLevel) => string, nested?: boolean) => {
    const nodes = wants.map((w) => ({ w, n: find(w) })).filter((x): x is { w: AccessLevel; n: AccessNode } => !!x.n);
    return nodes.length ? (
      <div className={`access-facet${nested ? ' nested' : ''}`} key={name}>
        <span className="access-facet-name">{t(name)}</span>
        <span className="access-facet-boxes">{nodes.map(({ w, n }) => box(n, text(w)))}</span>
      </div>
    ) : null;
  };

  const branch = (base: AccessLevel, title: string) => {
    const packages = base.tree === 'package';
    const q = query.trim().toLowerCase();
    const things = tree.things.filter((x) => x.tree === base.tree && (!base.type || x.type === base.type));
    const matches = (x: AccessNode) =>
      !q || `${x.name} ${x.module || ''} ${(x.groups || []).join(' ')} ${say(x.type || '')}`.toLowerCase().includes(q);
    const typed = !base.type;
    const types = packages ? effects : definitionTypes.map(([id]) => id);
    const root = find(base);
    const groupsOf = (list: AccessNode[]) => uniq(list.flatMap((x) => x.groups || []));
    const facets = (list: AccessNode[], under: AccessLevel, nested?: boolean) => {
      const has = types.filter((ty) => list.some((x) => x.type === ty));
      const groups = groupsOf(list);
      // One set alone would tell of the other.
      const sets = uniq(list.map((x) => x.set)).reverse();
      return (
        <>
          {typed &&
            (!nested || has.length > 1) &&
            facet(
              packages ? 'Does' : 'Types',
              has.map((type) => ({ ...under, type })),
              (l) => say(l.type || ''),
              nested
            )}
          {!packages &&
            !nested &&
            sets.length > 1 &&
            facet(
              'Sets',
              sets.map((set) => ({ ...under, set })),
              (l) => say(l.set || '')
            )}
          {nested &&
            !packages &&
            facet(
              'Versions',
              [
                ...uniq(list.map((x) => x.version)).map((v) => ({
                  ...under,
                  version: v,
                  prerelease: !!list.find((x) => x.version === v)?.prerelease,
                })),
                { ...under, prerelease: true },
              ],
              (l) => l.version || t('All Prereleases'),
              nested
            )}
          {(!nested || groups.length > 1) &&
            facet(
              'Groups',
              groups.map((g) => ({ ...under, groups: [g] })),
              (l) => say((l.groups || [])[0]),
              nested
            )}
        </>
      );
    };
    const old = (m: string) => (find({ ...base, module: m })?.deprecated ? 1 : 0);
    const modules = uniq(things.map((x) => x.module)).sort((a, b) => old(a) - old(b) || a.localeCompare(b));
    if (things.some((x) => !x.module)) {
      modules.push(builtIn);
    }
    const rows = modules
      .map((m) => ({ m, list: things.filter((x) => (x.module || '') === m) }))
      .filter(({ list }) => list.some(matches));
    return (
      <>
        <div className="access-row top">{root ? box(root, t(title)) : <span>{t(title)}</span>}</div>
        {!q && facets(things, base)}
        {rows.map(({ m, list }) => {
          const id = `${base.tree}/${base.type || ''}/${m}`;
          const shown = !!q || !!open[id];
          const n = m ? find({ ...base, module: m }) : undefined;
          // A module with nothing stable yet is ticked for its prereleases.
          const pre = m && !packages && !n ? find({ ...base, module: m, prerelease: true }) : undefined;
          const name = m || t('Built In');
          const ticked = n || pre;
          const by = ticked && from(ticked);
          return (
            <React.Fragment key={id}>
              <div className="access-row module">
                <Button text className="access-twist" onClick={() => setOpen({ ...open, [id]: !shown })}>
                  {shown ? <AiOutlineDown size={12} /> : <AiOutlineRight size={12} />}
                </Button>
                {n ? box(n, name, list) : pre ? box(pre, name) : <span className="access-plain">{name}</span>}
                {!n && pre && (
                  <span className="access-tag">
                    <Translation>Prerelease</Translation>
                  </span>
                )}
                <span className="access-count">{list.length}</span>
                {deprecated(n)}
                {by && <span className="access-from">{`${t('From')} ${by}`}</span>}
              </div>
              {shown && m && !q && facets(list, { ...base, module: m }, true)}
              {shown &&
                list
                  .filter(matches)
                  .sort(
                    (a, b) =>
                      (packages ? effects.indexOf(a.type || '') - effects.indexOf(b.type || '') : 0) ||
                      (a.deprecated ? 1 : 0) - (b.deprecated ? 1 : 0) ||
                      (a.name || '').localeCompare(b.name || '')
                  )
                  .map((x) => (
                    <div className="access-row thing" key={x.role}>
                      {box(x, x.name)}
                      {(packages || typed) && <span className="access-count">{say(x.type || '')}</span>}
                      {x.set === 'privileged' && (
                        <span className="access-tag privileged">
                          <Translation>Privileged</Translation>
                        </span>
                      )}
                      {!packages && deprecated(x)}
                      {from(x) && <span className="access-from">{`${t('From')} ${from(x)}`}</span>}
                    </div>
                  ))}
            </React.Fragment>
          );
        })}
        {rows.length === 0 && (
          <div className="access-row">
            <Translation>Nothing matches</Translation>
          </div>
        )}
      </>
    );
  };

  /** plain is a tree with nothing but categories and modules over its things: application templates, or operations. */
  const plain = (kind: 'template' | 'operation', title: string) => {
    const q = query.trim().toLowerCase();
    const all = tree.things.filter((x) => x.tree === kind);
    const rows = all
      .filter((x) => !q || `${x.name} ${x.module || ''} ${(x.groups || []).join(' ')}`.toLowerCase().includes(q))
      .sort((a, b) => (a.name || '').localeCompare(b.name || ''));
    const root = find({ tree: kind });
    const modules = uniq(rows.map((x) => x.module));
    if (rows.some((x) => !x.module)) {
      modules.push(builtIn);
    }
    return (
      <>
        <div className="access-row top">{root ? box(root, t(title)) : <span>{t(title)}</span>}</div>
        {!q &&
          facet(
            'Groups',
            uniq(all.flatMap((x) => x.groups || [])).map((g) => ({ tree: kind, groups: [g] })),
            (l) => say((l.groups || [])[0])
          )}
        {modules.map((m) => {
          const n = m ? find({ tree: kind, module: m }) : undefined;
          return (
            <React.Fragment key={m}>
              {(m || modules.length > 1) && (
                <div className="access-row heading">
                  {n ? box(n, m) : <span className="access-plain">{m || t('Other')}</span>}
                  {n && from(n) && <span className="access-from">{`${t('From')} ${from(n)}`}</span>}
                </div>
              )}
              {rows
                .filter((x) => (x.module || '') === m)
                .map((x) => (
                  <div className="access-row thing" key={x.role}>
                    {box(x, x.name)}
                    {kind === 'operation' && x.type && (
                      <span className={`access-tag impact-${x.type}`}>{say(x.type)}</span>
                    )}
                    {(x.groups || []).map((g) => (
                      <span className="access-count" key={g}>
                        {say(g)}
                      </span>
                    ))}
                    {from(x) && <span className="access-from">{`${t('From')} ${from(x)}`}</span>}
                  </div>
                ))}
            </React.Fragment>
          );
        })}
        {rows.length === 0 && (
          <div className="access-row">
            <Translation>Nothing matches</Translation>
          </div>
        )}
      </>
    );
  };

  if (error) {
    return <div className="tenant-settings-empty">{error}</div>;
  }
  const same = limited === !!access?.limited && [...ticked].sort().join() === [...(access?.ticked || [])].sort().join();
  const save = () => {
    setSaving(true);
    setAccess(tenant, { ...at, was: access?.ticked || [], ticked, limited })
      .then((a) => {
        show(a);
        Message.success(t('Saved'));
      })
      .catch((e: any) => Message.error(e?.Message || t('The hub refused the change')))
      .finally(() => setSaving(false));
  };
  const ruleKind = ruleSections.find(([id]) => id === section)?.[2];
  const wasTaken = (given?.rules || []).filter((x) => x.taken).map(ruleId);
  const saveRules = () => {
    setSaving(true);
    setRules(tenant, { ...at, was: wasTaken, taken })
      .then((r) => {
        showRules(r);
        Message.success(t('Saved'));
      })
      .catch((e: any) => Message.error(e?.Message || t('The hub refused the change')))
      .finally(() => setSaving(false));
  };
  const has = (type: string) => tree.things.some((x) => x.tree === 'definition' && x.type === type);
  const item = (id: string, name: string, nested?: boolean) => (
    <button
      key={id}
      type="button"
      className={`${id === section ? 'on' : ''}${nested ? ' nested' : ''}`}
      onClick={() => {
        setSection(id);
        setQuery('');
      }}
    >
      {t(name)}
    </button>
  );
  const type = definitionTypes.find(([id]) => id === section);
  return (
    <div className="tenant-section">
      <div className="tenant-section-head">
        <h3>
          <Translation>Access</Translation>
        </h3>
        <Select
          value={at.scope === 'project' ? `project/${at.project}` : at.scope}
          style={{ width: 280, flex: 'none' }}
          dataSource={[
            ...(access?.canLimit || limit
              ? [{ value: 'limit', label: `${t('What This Tenant May Use')}: ${alias}` }]
              : []),
            { value: 'tenant', label: t('What All Its Projects Get') },
            ...(access?.projects || []).map((p) => ({ value: `project/${p}`, label: `${t('Project')}: ${p}` })),
          ]}
          locale={locale().Select}
          onChange={(v: string) => {
            const [scope, project] = v.split('/');
            if ((section === 'readables' || ruleKind) && scope === 'limit') {
              setSection('all');
            }
            setAt({ scope: scope as AccessScope, project });
          }}
        />
      </div>
      {limit && access && (
        <div className="access-limit">
          <Switch size="small" checked={limited} disabled={saving} onChange={(v: boolean) => setLimited(v)} />
          <span>
            <Translation>Limit This Tenant to What Is Ticked</Translation>
          </span>
        </div>
      )}
      <div className="access-layout">
        <div className="access-sections">
          <span className="access-heading">
            <Translation>Definitions</Translation>
          </span>
          {item('all', 'All', true)}
          {definitionTypes.filter(([id]) => has(id)).map(([id, name]) => item(id, name, true))}
          {item('packages', 'Packages')}
          {(section === 'templates' || tree.things.some((x) => x.tree === 'template')) &&
            item('templates', 'Application Templates')}
          {(section === 'operations' || tree.things.some((x) => x.tree === 'operation')) &&
            item('operations', 'Operations')}
          {!limit && item('readables', 'Configs and Secrets')}
          {ruleSections
            .filter(([id, , kind]) => section === id || given?.rules.some((r) => r.kind === kind))
            .map(([id, name]) => item(id, name))}
        </div>
        <div>
          <Loading visible={!access} style={{ width: '100%' }}>
            <div className="access-list">
              <div className="access-search">
                <Input
                  hasClear
                  value={query}
                  placeholder={t('Search')}
                  onChange={(v: string) => setQuery(v)}
                  style={{ width: '100%' }}
                />
              </div>
              {section === 'readables' && (
                <Readables tenant={tenant} data={readables} query={query} onChange={setReadables} />
              )}
              {ruleKind && given && (
                <Rules
                  tenant={tenant}
                  rules={given.rules.filter((r) => r.kind === ruleKind)}
                  taken={taken}
                  query={query}
                  frozen={!given.can || saving}
                  onChange={setTaken}
                />
              )}
              {access && section === 'all' && branch({ tree: 'definition' }, 'All Definitions')}
              {access && type && branch({ tree: 'definition', type: type[0] }, `All ${type[1]}`)}
              {access && section === 'packages' && branch({ tree: 'package' }, 'All Packages')}
              {access && section === 'templates' && plain('template', 'All Templates')}
              {access && section === 'operations' && plain('operation', 'All Operations')}
            </div>
          </Loading>
          {ruleKind && given?.can && (
            <div className="access-save">
              <span />
              <Button disabled={saving || sameList(taken, wasTaken)} onClick={() => showRules(given)}>
                <Translation>Discard</Translation>
              </Button>
              <Button type="primary" disabled={sameList(taken, wasTaken)} loading={saving} onClick={saveRules}>
                <Translation>Save</Translation>
              </Button>
            </div>
          )}
          {access?.can && section !== 'readables' && !ruleKind && (
            <div className="access-save">
              <span>{t('Ticking a level includes what is added to it later')}</span>
              <Button disabled={same || saving} onClick={() => show(access)}>
                <Translation>Discard</Translation>
              </Button>
              <Button type="primary" disabled={same} loading={saving} onClick={save}>
                <Translation>Save</Translation>
              </Button>
            </div>
          )}
          {access && section === 'operations' && !limit && <Operators tenant={tenant} project={at.project} />}
        </div>
      </div>
    </div>
  );
};
