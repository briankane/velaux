import { Button, Checkbox, Dialog, Input, Message, Table } from '@alifd/next';
import React, { useEffect, useState } from 'react';

import { loadPlatformRules, setRuleFor } from '../../api/tenantSettings';
import type { PlatformRule, PlatformRules, RulePlace } from '../../api/tenantSettings';
import { PageHeader } from '../../components/PageHeader';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { locale } from '../../utils/locale';
import { ruleLines, ruleTitle } from '../../utils/platformRules';
import '../TenantSettings/index.less';
import './index.less';

const t = (s: string) => i18n.t(s).toString();

const kinds: Array<[PlatformRule['kind'], string]> = [
  ['cluster', 'Cluster-wide kinds'],
  ['namespace', 'Platform namespaces'],
];

/** above are the Tenants over a place, nearest first. */
const above = (p: RulePlace, places: RulePlace[]): RulePlace[] => {
  const parent = places.find((x) => x.name === p.parent);
  return parent ? [parent, ...above(parent, places)] : [];
};

/** RuleForDialog ticks whom a rule is for. A Tenant ticked covers those below it, whose admins choose for their projects. */
const RuleForDialog = (props: {
  rule: PlatformRule;
  places: RulePlace[];
  onClose: () => void;
  onSaved: (r: PlatformRules) => void;
}) => {
  const { rule, places, onClose, onSaved } = props;
  const [tenants, setTenants] = useState(rule.tenants || []);
  const [projects, setProjects] = useState(rule.projects || []);
  const [query, setQuery] = useState('');
  const [saving, setSaving] = useState(false);
  const q = query.trim().toLowerCase();
  const toggle = (list: string[], x: string, on: boolean) => (on ? [...list, x] : list.filter((y) => y !== x));
  const save = () => {
    setSaving(true);
    setRuleFor({
      kind: rule.kind,
      config: rule.config || '',
      name: rule.name,
      wasTenants: rule.tenants || [],
      wasProjects: rule.projects || [],
      tenants,
      projects,
    })
      .then((r) => {
        Message.success(t('Saved'));
        onSaved(r);
      })
      .catch((e: any) => Message.error(e?.Message || t('The hub refused the change')))
      .finally(() => setSaving(false));
  };
  return (
    <Dialog
      v2
      visible
      width={560}
      title={ruleTitle(rule)}
      locale={locale().Dialog}
      onClose={onClose}
      onCancel={onClose}
      onOk={save}
      okProps={{ children: t('Save'), loading: saving }}
    >
      <div className="rule-allows">
        {ruleLines(rule).map((l) => (
          <div key={l.label}>
            <span>{t(l.label)}</span>
            {l.text}
          </div>
        ))}
      </div>
      <Input
        hasClear
        value={query}
        placeholder={t('Search')}
        onChange={(v: string) => setQuery(v)}
        style={{ width: '100%' }}
      />
      <div className="rule-places">
        {places.map((p) => {
          const over = above(p, places);
          const by = over.find((x) => tenants.includes(x.name));
          const own = p.projects.filter((x) => !q || `${p.alias} ${p.name} ${x}`.toLowerCase().includes(q));
          if (q && !`${p.alias} ${p.name}`.toLowerCase().includes(q) && own.length === 0) {
            return null;
          }
          const indent = 24 * over.length;
          return (
            <React.Fragment key={p.name}>
              <div className="access-row" style={{ paddingLeft: indent }}>
                <Checkbox
                  checked={!!by || tenants.includes(p.name)}
                  disabled={!!by || saving}
                  onChange={(v: boolean) => setTenants(toggle(tenants, p.name, v))}
                >
                  {p.alias}
                </Checkbox>
                {by && <span className="access-from">{`${t('From')} ${by.alias}`}</span>}
              </div>
              {own.map((x) => {
                const ref = `${p.name}/${x}`;
                return (
                  <div className="access-row" key={ref} style={{ paddingLeft: indent + 24 }}>
                    <Checkbox
                      checked={projects.includes(ref)}
                      disabled={saving}
                      onChange={(v: boolean) => setProjects(toggle(projects, ref, v))}
                    >
                      {x}
                    </Checkbox>
                    <span className="access-count">
                      <Translation>Project</Translation>
                    </span>
                  </div>
                );
              })}
            </React.Fragment>
          );
        })}
      </div>
      <p className="rule-note">
        <Translation>
          {"A Tenant's admins choose which of its projects use the rule. A project ticked here uses it at once."}
        </Translation>
      </p>
    </Dialog>
  );
};

/** PlatformAccess lists the Platform's rules and whom each is for, the one place that is set. */
const PlatformAccess = () => {
  const [data, setData] = useState<PlatformRules>();
  const [error, setError] = useState('');
  const [kind, setKind] = useState<PlatformRule['kind']>('cluster');
  const [editing, setEditing] = useState<PlatformRule>();
  useEffect(() => {
    loadPlatformRules()
      .then(setData)
      .catch((e: any) => setError(e?.Message || t('This could not be read')));
  }, []);
  const places = data?.tenants || [];
  const named = (ref: string) => {
    const [tenant, project] = ref.split('/');
    const p = places.find((x) => x.name === tenant);
    return (p?.alias || tenant) + (project ? ` / ${project}` : '');
  };
  const whom = (r: PlatformRule) => [...(r.tenants || []), ...(r.projects || [])];
  return (
    <div>
      <PageHeader
        breadcrumb={[{ title: 'Platform access' }]}
        title="Platform access"
        description="What Tenants may use beyond their own namespaces"
      />
      <div className="rule-tabs">
        {kinds.map(([id, name]) => (
          <button key={id} type="button" className={id === kind ? 'on' : ''} onClick={() => setKind(id)}>
            <Translation>{name}</Translation>
          </button>
        ))}
      </div>
      {error ? (
        <div className="tenant-settings-empty">{error}</div>
      ) : (
        <Table
          dataSource={(data?.rules || []).filter((r) => r.kind === kind)}
          loading={!data}
          locale={{ ...locale().Table, empty: t('No rules yet: the Platform writes them as Configs in vela-system') }}
        >
          <Table.Column
            title={t('Rule')}
            width={240}
            cell={(_: any, __: number, r: PlatformRule) => (
              <span className="access-name">
                {ruleTitle(r)}
                <small>{r.name}</small>
              </span>
            )}
          />
          <Table.Column
            title={t('Allows')}
            cell={(_: any, __: number, r: PlatformRule) => (
              <div className="rule-allows">
                {ruleLines(r).map((l) => (
                  <div key={l.label}>
                    <span>{t(l.label)}</span>
                    {l.text}
                  </div>
                ))}
              </div>
            )}
          />
          <Table.Column
            title={t('For')}
            width={260}
            cell={(_: any, __: number, r: PlatformRule) =>
              whom(r).length ? (
                <span className="rule-whom">
                  {whom(r).map((x) => (
                    <span className="access-tag" key={x}>
                      {named(x)}
                    </span>
                  ))}
                </span>
              ) : (
                <span className="access-count">
                  <Translation>Nobody</Translation>
                </span>
              )
            }
          />
          <Table.Column
            width={90}
            cell={(_: any, __: number, r: PlatformRule) =>
              data?.can ? (
                <Button text type="primary" onClick={() => setEditing(r)}>
                  <Translation>Edit</Translation>
                </Button>
              ) : null
            }
          />
        </Table>
      )}
      {editing && (
        <RuleForDialog
          rule={editing}
          places={places}
          onClose={() => setEditing(undefined)}
          onSaved={(r) => {
            setData(r);
            setEditing(undefined);
          }}
        />
      )}
    </div>
  );
};

export default PlatformAccess;
