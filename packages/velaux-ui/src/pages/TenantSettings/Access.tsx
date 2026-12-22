import { Button, Input, Loading, Message, Select } from '@alifd/next';
import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { AiOutlineDown, AiOutlineLock, AiOutlineRight } from 'react-icons/ai';

import { loadAccess, loadReadables, setAccess } from '../../api/tenantSettings';
import type { AccessState, AccessThing, TenantAccess, TenantReadables } from '../../api/tenantSettings';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { locale } from '../../utils/locale';
import { Readables } from './Readables';

const t = (s: string) => i18n.t(s).toString();

const kindLabels: Record<string, string> = {
  componentdefinition: 'Component',
  traitdefinition: 'Trait',
  policydefinition: 'Policy',
  workflowstepdefinition: 'Workflow step',
  sourcedefinition: 'Source',
};

const kindGroups: Record<string, string> = {
  componentdefinition: 'Other components',
  traitdefinition: 'Other traits',
  policydefinition: 'Other policies',
  workflowstepdefinition: 'Other workflow steps',
  sourcedefinition: 'Sources',
};

const effectLabels: Record<string, string> = {
  read: 'Reads',
  list: 'Lists',
  write: 'Writes',
};

const hubGives = (role?: string) => {
  switch (role) {
    case 'vela:all':
      return 'everything';
    case 'vela:definitions:standard':
      return 'the standard definitions';
    case 'vela:definitions:all':
      return 'every definition';
    case undefined:
    case '':
      return 'nothing until it is given';
    default:
      return role;
  }
};

const title = (s: string) => (s === 'ci-integration' ? 'CI integration' : sentence(s));

const sentence = (s: string) => s.charAt(0).toUpperCase() + s.slice(1).replace(/-/g, ' ');

const effect = (x: AccessThing) => t(effectLabels[x.effect || ''] || title(x.effect || ''));

const effects = ['read', 'list', 'write'];

interface Group {
  name: string;
  things: AccessThing[];
}

/** grouped puts each thing in one group: privileged definitions first, then by category, then the rest. */
const grouped = (things: AccessThing[], packages: boolean): Group[] => {
  const by = new Map<string, AccessThing[]>();
  things.forEach((x) => {
    let name = t(kindGroups[x.kind] || 'Other');
    if (packages) {
      name = x.group || '';
    } else if (x.privileged) {
      name = t('Privileged');
    } else if (x.group) {
      name = title(x.group);
    }
    by.set(name, [...(by.get(name) || []), x]);
  });
  const last = Object.values(kindGroups).map(t);
  if (packages) {
    by.forEach((list) => list.sort((a, b) => effects.indexOf(a.effect || '') - effects.indexOf(b.effect || '')));
  }
  const rank = (n: string) => (n === t('Privileged') ? 0 : last.includes(n) ? 2 : 1);
  return Array.from(by, ([name, list]) => ({ name, things: list })).sort(
    (a, b) => rank(a.name) - rank(b.name) || a.name.localeCompare(b.name)
  );
};

/** Choice is the three states, of which only those the person may choose can be. */
const Choice = (props: {
  things: AccessThing[];
  access: TenantAccess;
  saving: boolean;
  onSet: (state: AccessState) => void;
}) => {
  const { things, access } = props;
  const states = new Set(things.map((x) => x.state));
  const current = states.size === 1 ? things[0].state : undefined;
  const above = things.every((x) => x.allowedAbove);
  const held = things.some((x) => x.givenAbove);
  // Taking it away from everyone, or letting it back, is the level above's; giving it, the Tenant's own.
  const limited = things.some((x) => x.state === 'notAllowed');
  const may = (state: AccessState) => {
    if (!above) {
      return false;
    }
    switch (state) {
      case 'notAllowed':
        return access.canLimit;
      case 'canBeGiven':
        return !held && (limited ? access.canLimit : access.canGive);
      default:
        return limited ? access.canLimit : access.canGive;
    }
  };
  const label: Record<AccessState, string> = {
    notAllowed: 'Not allowed',
    canBeGiven: access.project ? 'Not given' : 'Can be given',
    given: access.project ? 'Given' : 'Given to all',
  };
  const options: AccessState[] = access.project && !limited ? ['canBeGiven', 'given'] : ['notAllowed', 'canBeGiven', 'given'];
  if (!options.some((o) => o !== current && may(o))) {
    return (
      <span className={`access-fixed ${current || ''}`}>
        <AiOutlineLock size={13} />
        {current ? t(label[current]) : t('Mixed')}
      </span>
    );
  }
  return (
    <span className="access-choice">
      {options.map((o) => (
        <button
          key={o}
          type="button"
          className={o === current ? `on ${o}` : ''}
          disabled={props.saving || (o !== current && !may(o))}
          title={o === 'canBeGiven' && held ? t('A level above already gives it to every project') : undefined}
          onClick={() => o !== current && props.onSet(o)}
        >
          {t(label[o])}
        </button>
      ))}
    </span>
  );
};

/** AccessTab is what the Tenant's projects, or one of them, may use, and where it is allowed and given. */
export const AccessTab = ({ tenant, setBy }: { tenant: string; setBy: string }) => {
  const [project, setProject] = useState('');
  const [access, setData] = useState<TenantAccess>();
  const [error, setError] = useState('');
  const [section, setSection] = useState('definitions');
  const [query, setQuery] = useState('');
  const [open, setOpen] = useState<Record<string, boolean>>({});
  const [saving, setSaving] = useState(false);
  const [readables, setReadables] = useState<TenantReadables>();

  const load = useCallback(() => {
    loadAccess(tenant, project || undefined)
      .then(setData)
      .catch((e: any) => setError(e?.Message || t('This could not be read')));
    setReadables(undefined);
    loadReadables(tenant, project || undefined)
      .then(setReadables)
      .catch(() => setReadables({ items: [], canShare: false }));
  }, [tenant, project]);
  useEffect(load, [load]);

  const packages = section === 'packages';
  const reads = section === 'readables';
  const things = useMemo(() => access?.things || [], [access]);
  const count = (p: boolean) => things.filter((x) => (x.kind === 'package') === p).length;
  const groups = useMemo(() => {
    const q = query.trim().toLowerCase();
    return grouped(
      things.filter(
        (x) =>
          (x.kind === 'package') === packages &&
          (!q || `${x.name} ${x.group || ''} ${kindLabels[x.kind] || effectLabels[x.effect || ''] || ''}`.toLowerCase().includes(q))
      ),
      packages
    );
  }, [things, packages, query]);

  const set = (roles: string[], state: AccessState) => {
    setSaving(true);
    setAccess(tenant, { project: project || undefined, roles, state })
      .then((r) => {
        setData(r);
        Message.success(t('Saved'));
      })
      .catch((e: any) => Message.error(e?.Message || t('The hub refused the change')))
      .finally(() => setSaving(false));
  };

  if (error) {
    return <div className="tenant-settings-empty">{error}</div>;
  }
  return (
    <div className="tenant-section">
      <div className="tenant-section-head">
        <h3>
          <Translation>Access</Translation>
        </h3>
        <Select
          value={project}
          style={{ width: 260, flex: 'none' }}
          dataSource={[
            { value: '', label: t('All its projects') },
            ...(access?.projects || []).map((p) => ({ value: p, label: p })),
          ]}
          locale={locale().Select}
          onChange={(v: string) => setProject(v)}
        />
      </div>
      <p className="access-default">
        {t('The hub gives every project')} <b>{t(hubGives(access?.hubDefault) || '')}</b>.{' '}
        {!project && access && !access.canLimit && (
          <span>
            {t('What is not allowed here is')} {setBy.charAt(0).toLowerCase() + setBy.slice(1)}.
          </span>
        )}
      </p>
      <div className="access-layout">
        <div className="access-sections">
          {[
            ['definitions', 'Definitions', count(false)],
            ['packages', 'Functions', count(true)],
            ['readables', 'Configs and Secrets', readables ? readables.items.length : ''],
          ].map(([id, name, n]) => (
            <button
              key={id}
              type="button"
              className={id === section ? 'on' : ''}
              onClick={() => {
                setSection(String(id));
                setQuery('');
              }}
            >
              <span>{t(String(name))}</span>
              <span>{n}</span>
            </button>
          ))}
        </div>
        <Loading visible={!access} style={{ width: '100%' }}>
          <div className="access-list">
            <div className="access-search">
              <Input
                hasClear
                value={query}
                placeholder={reads ? t('Search') : packages ? t('Search functions') : t('Search definitions')}
                onChange={(v: string) => setQuery(v)}
                style={{ width: '100%' }}
              />
            </div>
            {reads && <Readables tenant={tenant} data={readables} query={query} onChange={setReadables} />}
            {!reads &&
              access &&
              groups.map((g) => {
                const shown = open[g.name] || !!query.trim();
                return (
                  <React.Fragment key={g.name}>
                    <div className="access-row">
                      <Button text className="access-twist" onClick={() => setOpen({ ...open, [g.name]: !shown })}>
                        {shown ? <AiOutlineDown size={13} /> : <AiOutlineRight size={13} />}
                        <span className="access-name">
                          {g.name}
                          <small>
                            {`${g.things.length} ${t(
                              (packages ? 'function' : 'definition') + (g.things.length === 1 ? '' : 's')
                            )}`}
                          </small>
                        </span>
                      </Button>
                      <Choice
                        things={g.things}
                        access={access}
                        saving={saving}
                        onSet={(s) => set(g.things.map((x) => x.role), s)}
                      />
                    </div>
                    {shown &&
                      g.things.map((x) => (
                        <div className="access-row child" key={x.role}>
                          <span className="access-name">
                            {x.name}
                            <small>
                              {`${packages ? effect(x) : t(kindLabels[x.kind] || x.kind)} · `}
                              {x.why}
                            </small>
                          </span>
                          <Choice things={[x]} access={access} saving={saving} onSet={(s) => set([x.role], s)} />
                        </div>
                      ))}
                  </React.Fragment>
                );
              })}
            {!reads && access && groups.length === 0 && (
              <div className="access-row">
                <Translation>Nothing matches</Translation>
              </div>
            )}
          </div>
        </Loading>
      </div>
      {!project && !reads && (
        <p className="tenant-hint">
          {t('Can be given')}: {t('choose a project above to give it to that one alone.')}
        </p>
      )}
    </div>
  );
};
