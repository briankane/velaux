import { Button, Dialog, Form, Loading, Message, Select, Table } from '@alifd/next';
import React, { useEffect, useState } from 'react';

import { loadBlueprintForm, loadBlueprints, setDefaultBlueprint, setTenantBlueprint } from '../../api/tenantSettings';
import type {
  BlueprintPlane,
  BlueprintRef,
  PlaneForm,
  PlaneSets,
  PlaneValues,
  PlatformBlueprint,
  PlatformBlueprints,
  PlatformPlane,
  TenantFollows,
  UpgradeHook,
} from '../../api/tenantSettings';
import { PageHeader } from '../../components/PageHeader';
import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import UISchema from '../../components/UISchema';
import i18n from '../../i18n';
import { hubBase } from '../../utils/hubBase';
import { locale } from '../../utils/locale';
import { scopeLabels } from '../../utils/planeSets';
import { UpgradeFirst, UpgradeBadge } from '../TenantSettings/Upgrade';
import '../TenantSettings/index.less';
import '../PlatformAccess/index.less';
import './index.less';

const t = (s: string) => i18n.t(s).toString();

/** idOf is a blueprint as a select value. */
const idOf = (b?: { name: string; namespace?: string }) => (b ? `${b.namespace || 'vela-system'}/${b.name}` : '');

/** newest is the version choice that follows whatever is published last. */
const newest = 'newest';

const Sets = ({ sets }: { sets: PlaneSets[] }) => (
  <div className="blueprint-sets">
    {sets.map((s) => (
      <div key={s.scope}>
        <span>{t(scopeLabels[s.scope])}</span>
        <div>
          {s.components.map((c, i) => (
            <React.Fragment key={c}>
              {i > 0 && ', '}
              {c}
              {s.exposed?.[c] && (
                <span
                  className="access-tag blueprint-exposed"
                  title={t(
                    s.exposed[c] === 'Hidden'
                      ? "The Tenant's people are not shown this"
                      : "The Tenant's people may open this"
                  )}
                >
                  {t(s.exposed[c])}
                </span>
              )}
            </React.Fragment>
          ))}
        </div>
      </div>
    ))}
  </div>
);

/** BlueprintSelect picks a blueprint and a version, or none, which none names. */
const BlueprintSelect = (props: {
  blueprints: PlatformBlueprint[];
  value?: BlueprintRef;
  none: string;
  disabled?: boolean;
  onChange: (ref?: BlueprintRef) => void;
}) => {
  const { blueprints, value, none, disabled, onChange } = props;
  const picked = blueprints.find((b) => idOf(b) === idOf(value));
  return (
    <>
      <Select
        value={idOf(value)}
        disabled={disabled}
        style={{ width: 260 }}
        locale={locale().Select}
        dataSource={[{ value: '', label: none }, ...blueprints.map((b) => ({ value: idOf(b), label: b.title }))]}
        onChange={(v: string) => {
          const b = blueprints.find((x) => idOf(x) === v);
          onChange(b && { name: b.name, namespace: b.namespace });
        }}
      />
      {value && (
        <Select
          value={value.version || newest}
          disabled={disabled}
          style={{ width: 120 }}
          locale={locale().Select}
          dataSource={[
            { value: newest, label: t('Newest') },
            ...(picked?.revisions || []).map((r) => ({ value: r.version, label: r.version })),
          ]}
          onChange={(v: string) => onChange({ ...value, version: v === newest ? undefined : v })}
        />
      )}
    </>
  );
};

const plain = (v: any) => ['string', 'number', 'boolean'].includes(typeof v);

/** hinted is a plane's form with what the Tenant gets with nothing set beside each field. */
const hinted = (f: PlaneForm) =>
  (f.uiSchema || []).map((p) => {
    const gives = f.inherited?.[p.jsonKey];
    return plain(gives)
      ? { ...p, description: [`${t('Default')}: ${gives}`, p.description].filter(Boolean).join('. ') }
      : p;
  });

/** TenantDialog chooses what a Tenant follows and sets where it differs. */
const TenantDialog = (props: {
  tenant: TenantFollows;
  data: PlatformBlueprints;
  onClose: () => void;
  onSaved: (d: PlatformBlueprints) => void;
}) => {
  const { tenant, data, onClose, onSaved } = props;
  const [ref, setRef] = useState<BlueprintRef | undefined>(tenant.own);
  const [forms, setForms] = useState<PlaneForm[]>();
  const [hook, setHook] = useState<UpgradeHook>();
  const [was, setWas] = useState<PlaneValues>();
  const [values, setValues] = useState<PlaneValues>({});
  const [bad, setBad] = useState<Record<string, boolean>>({});
  const [submitted, setSubmitted] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const key = `${idOf(ref)}@${ref?.version || ''}`;
  useEffect(() => {
    let left = false;
    setForms(undefined);
    setHook(undefined);
    setError('');
    setBad({});
    loadBlueprintForm(tenant.name, ref)
      .then((r) => {
        if (left) {
          return;
        }
        const set = Object.fromEntries(r.planes.filter((p) => p.values).map((p) => [p.name, p.values || {}]));
        setValues(Object.fromEntries(r.planes.map((p) => [p.name, { ...p.inherited, ...p.values }])));
        setWas((w) => w || set);
        setHook(r.upgradeHook);
        // Last, as a form reads its values once, when it is first drawn, and its schema is worked out here so it is not
        // drawn again.
        setForms(r.planes.map((p) => ({ ...p, uiSchema: hinted(p) })));
      })
      .catch((e: any) => !left && setError(e?.Message || t('This could not be read')));
    return () => {
      left = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tenant.name, key]);
  const save = () => {
    setSubmitted(true);
    if (Object.values(bad).some(Boolean)) {
      return;
    }
    setSaving(true);
    setTenantBlueprint(tenant.name, { was: tenant.own, to: ref, wasValues: was || {}, values })
      .then((d) => {
        Message.success(t('Saved'));
        onSaved(d);
      })
      .catch((e: any) => Message.error(e?.Message || t('The hub refused the change')))
      .finally(() => setSaving(false));
  };
  const moves = key !== `${idOf(tenant.own)}@${tenant.own?.version || ''}`;
  const none = tenant.depth > 0 ? t('Same as the Tenant Above') : t('The Default');
  return (
    <Dialog
      v2
      visible
      width={620}
      title={`${t('Blueprint for')} ${tenant.alias}`}
      locale={locale().Dialog}
      onClose={onClose}
      onCancel={onClose}
      onOk={save}
      okProps={{ children: t('Save'), loading: saving, disabled: !forms }}
    >
      <div className="blueprint-dialog">
        <Form labelAlign="top">
          <Form.Item label={t('Blueprint')}>
            <div className="blueprint-default" style={{ marginBottom: 0 }}>
              <BlueprintSelect blueprints={data.blueprints} value={ref} none={none} onChange={setRef} />
            </div>
          </Form.Item>
        </Form>
        {error && <Message type="error">{error}</Message>}
        {moves && hook && <UpgradeFirst name={tenant.alias} hook={hook} />}
        <Loading visible={!forms && !error} style={{ width: '100%', minHeight: 40 }}>
          {(forms || []).map((f) => (
            <div key={`${key}/${f.name}`}>
              <h4>{f.title}</h4>
              {f.problem ? (
                <Message type="notice">{t(f.problem)}</Message>
              ) : (
                <UISchema
                  uiSchema={f.uiSchema}
                  value={values[f.name]}
                  mode="edit"
                  deployed={false}
                  submitted={submitted}
                  onValidityChange={(ok) => setBad((b) => ({ ...b, [f.name]: !ok }))}
                  onChange={(v: any) => setValues((all) => ({ ...all, [f.name]: v }))}
                />
              )}
            </div>
          ))}
        </Loading>
      </div>
    </Dialog>
  );
};

const tenantPage = (x: TenantFollows) => `${hubBase()}/tenants/${encodeURIComponent(x.name)}/tenant-settings`;

/** Status says whether everything a Tenant follows is set up. */
const Status = ({ tenant }: { tenant: TenantFollows }) => {
  if (!tenant.title) {
    return null;
  }
  if (tenant.upgrade) {
    return (
      <a href={`${tenantPage(tenant)}/overview`}>
        <UpgradeBadge upgrade={tenant.upgrade} />
      </a>
    );
  }
  if (tenant.notReady) {
    const n = tenant.notReady;
    return (
      <StatusBadge
        tone="unhealthy"
        label={`${n} ${t(n === 1 ? 'Place Not Ready' : 'Places Not Ready')}`}
        title={tenant.problem}
      />
    );
  }
  return tenant.problem ? (
    <StatusBadge tone="unhealthy" label="Not Ready" title={tenant.problem} />
  ) : (
    <StatusBadge tone="healthy" label="Healthy" />
  );
};

const BlueprintCard = ({ blueprint }: { blueprint: PlatformBlueprint }) => {
  const [version, setVersion] = useState(blueprint.revisions[0]?.version);
  const planes = (blueprint.revisions.find((r) => r.version === version) || blueprint.revisions[0])?.planes || [];
  const title = (name: string) => planes.find((p) => p.name === name)?.title || name;
  return (
    <>
      <div className="blueprint-head">
        <h3>{blueprint.title}</h3>
        <p>{blueprint.description}</p>
        <Select
          value={version}
          style={{ width: 120 }}
          locale={locale().Select}
          dataSource={blueprint.revisions.map((r) => ({ value: r.version, label: r.version }))}
          onChange={(v: string) => setVersion(v)}
        />
      </div>
      <Table dataSource={planes} primaryKey="name" locale={{ ...locale().Table, empty: t('Sets nothing up') }}>
        <Table.Column title={t('Plane')} dataIndex="title" width={220} />
        <Table.Column title={t('Sets Up')} cell={(_: any, __: number, p: BlueprintPlane) => <Sets sets={p.sets} />} />
        <Table.Column title={t('Version')} dataIndex="version" width={120} />
        <Table.Column
          title={t('After')}
          width={200}
          cell={(_: any, __: number, p: BlueprintPlane) => (p.after || []).map(title).join(', ')}
        />
      </Table>
    </>
  );
};

type Tab = 'tenants' | 'blueprints' | 'planes';

const tabs: Array<[Tab, string]> = [
  ['tenants', 'Tenants'],
  ['blueprints', 'Blueprints'],
  ['planes', 'Planes'],
];

/** TenantBlueprints says what the Platform sets up for each Tenant, the one place that is chosen. */
const TenantBlueprints = () => {
  const [data, setData] = useState<PlatformBlueprints>();
  const [error, setError] = useState('');
  const [tab, setTab] = useState<Tab>('tenants');
  const [editing, setEditing] = useState<TenantFollows>();
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    loadBlueprints()
      .then(setData)
      .catch((e: any) => setError(e?.Message || t('This could not be read')));
  }, []);
  // KubeVela moves Tenants by itself once a default or a version changes, so the page is read again while it is looked at.
  useEffect(() => {
    if (!data) {
      return undefined;
    }
    let current = true;
    const timer = setInterval(() => {
      if (document.visibilityState === 'visible') {
        loadBlueprints()
          .then((d) => current && setData(d))
          .catch(() => undefined);
      }
    }, 10 * 1000);
    return () => {
      current = false;
      clearInterval(timer);
    };
  }, [data]);
  const changeDefault = (to?: BlueprintRef) => {
    const named = data?.blueprints.find((b) => idOf(b) === idOf(to));
    Dialog.confirm({
      title: t('Change the Default Blueprint?'),
      content: to
        ? `${named?.title} ${to.version || ''} ${t(
            'is set up for every Tenant that follows the default. Where an Operation runs first, that Tenant waits for it.'
          )}`
        : t(
            'Tenants that follow the default stop following a blueprint. What was set up is kept or removed as each Tenant says.'
          ),
      locale: locale().Dialog,
      onOk: () => {
        setSaving(true);
        setDefaultBlueprint({ was: data?.default, to })
          .then((d) => {
            setData(d);
            Message.success(t('Saved'));
          })
          .catch((e: any) => Message.error(e?.Message || t('The hub refused the change')))
          .finally(() => setSaving(false));
      },
    });
  };
  const empty = t('No blueprints yet: the Platform publishes them as TenantBlueprints');
  return (
    <div>
      <PageHeader
        breadcrumb={[{ title: 'Tenant Blueprints' }]}
        title="Tenant Blueprints"
        description="What the Platform sets up for each Tenant"
      />
      <div className="rule-tabs">
        {tabs.map(([id, name]) => (
          <button key={id} type="button" className={id === tab ? 'on' : ''} onClick={() => setTab(id)}>
            <Translation>{name}</Translation>
          </button>
        ))}
      </div>
      {error && <div className="tenant-settings-empty">{error}</div>}
      {!error && tab === 'tenants' && (
        <>
          <div className="blueprint-default">
            <Translation>Default for Every Tenant</Translation>
            <BlueprintSelect
              blueprints={data?.blueprints || []}
              value={data?.default}
              none={t('None')}
              disabled={!data?.can || saving}
              onChange={changeDefault}
            />
            {data?.default && (
              <small>
                <Translation>Tenants added later follow it too</Translation>
              </small>
            )}
          </div>
          <Table dataSource={data?.tenants || []} primaryKey="name" loading={!data} locale={locale().Table}>
            <Table.Column
              title={t('Tenant')}
              cell={(_: any, __: number, x: TenantFollows) => (
                <span className="access-name" style={{ paddingLeft: 20 * x.depth }}>
                  <a href={`${tenantPage(x)}/tenant-graph`}>{x.alias}</a>
                </span>
              )}
            />
            <Table.Column
              title={t('Blueprint')}
              cell={(_: any, __: number, x: TenantFollows) => (
                <>
                  {x.title || <span className="access-count">{t('None')}</span>}
                  {x.fromDefault && <span className="blueprint-muted">{t('Default')}</span>}
                  {x.from && <span className="blueprint-muted">{`${t('From')} ${x.from}`}</span>}
                  {x.values && <span className="blueprint-muted">{t('With Its Own Values')}</span>}
                </>
              )}
            />
            <Table.Column
              title={t('Version')}
              width={140}
              cell={(_: any, __: number, x: TenantFollows) =>
                x.upgrade ? `${x.upgrade.from} → ${x.version}` : x.version || ''
              }
            />
            <Table.Column
              title={t('Status')}
              width={220}
              cell={(_: any, __: number, x: TenantFollows) => <Status tenant={x} />}
            />
            <Table.Column
              width={100}
              cell={(_: any, __: number, x: TenantFollows) =>
                data?.can ? (
                  <Button text type="primary" onClick={() => setEditing(x)}>
                    <Translation>Change</Translation>
                  </Button>
                ) : null
              }
            />
          </Table>
        </>
      )}
      {!error &&
        tab === 'blueprints' &&
        (data?.blueprints.length ? (
          data.blueprints.map((b) => <BlueprintCard key={idOf(b)} blueprint={b} />)
        ) : (
          <div className="tenant-settings-empty">{data ? empty : ''}</div>
        ))}
      {!error && tab === 'planes' && (
        <Table
          dataSource={data?.planes || []}
          primaryKey="name"
          loading={!data}
          locale={{ ...locale().Table, empty: t('No planes yet: the Platform publishes them as TenantPlanes') }}
        >
          <Table.Column
            title={t('Plane')}
            width={300}
            cell={(_: any, __: number, p: PlatformPlane) => (
              <span className="access-name">
                {p.title}
                <small>{p.description}</small>
              </span>
            )}
          />
          <Table.Column title={t('Sets Up')} cell={(_: any, __: number, p: PlatformPlane) => <Sets sets={p.sets} />} />
          <Table.Column title={t('Version')} dataIndex="version" width={120} />
          <Table.Column title={t('Owner')} dataIndex="namespace" width={180} />
          <Table.Column
            title={t('Used By')}
            width={240}
            cell={(_: any, __: number, p: PlatformPlane) => (
              <span className="rule-whom">
                {p.usedBy.map((b) => (
                  <span className="access-tag" key={b}>
                    {b}
                  </span>
                ))}
              </span>
            )}
          />
        </Table>
      )}
      {editing && data && (
        <TenantDialog
          tenant={editing}
          data={data}
          onClose={() => setEditing(undefined)}
          onSaved={(d) => {
            setData(d);
            setEditing(undefined);
          }}
        />
      )}
    </div>
  );
};

export default TenantBlueprints;
