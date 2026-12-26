import { Button, Dialog, Form, Input, Loading, Message, Select, Table } from '@alifd/next';
import React, { useEffect, useState } from 'react';

import { loadTenantSettings, setPolicies } from '../../api/tenantSettings';
import type { DestinationSelector, TenantCluster, TenantSettings } from '../../api/tenantSettings';
import i18n from '../../i18n';
import { locale } from '../../utils/locale';
import { Translation } from '../Translation';

const t = (s: string) => i18n.t(s).toString();

const pair = ([k, v]: [string, string]) => `${k}=${v}`;

export const clusterName = (c: TenantCluster) => (c.alias && c.alias !== c.name ? `${c.alias} (${c.name})` : c.name);

const clustersOf = (d: DestinationSelector) =>
  [
    ...(d.clusters || []),
    Object.entries(d.clusterSelector?.matchLabels || {})
      .map(pair)
      .join(' + '),
  ]
    .filter(Boolean)
    .join(', ') || t('Every Cluster');

interface Allowed {
  platform?: boolean;
  hubOnly?: boolean;
  /** parent is the Tenant above, whose destinations hold where none are set. */
  parent?: string;
  destinations?: DestinationSelector[];
}

/** fallback says what a Tenant reaches when no destinations are set on it. */
const fallback = (a: Allowed) =>
  a.platform ? t('Every Cluster') : a.hubOnly || !a.parent ? t('Hub Only') : `${t('Same As')} ${a.parent}`;

/** DestinationsCell sums up a Tenant's destinations in a table, with Edit where the person may. */
export const DestinationsCell = (props: Allowed & { onEdit?: () => void }) => {
  const list = props.destinations || [];
  return (
    <div style={{ display: 'flex', gap: 12, alignItems: 'baseline', justifyContent: 'space-between' }}>
      <div>
        {list.length === 0
          ? fallback(props)
          : list.map((d, i) => (
              <div key={i}>
                {clustersOf(d)}: {(d.envs || []).join(', ')}
              </div>
            ))}
      </div>
      {props.onEdit && (
        <Button text type="primary" onClick={props.onEdit}>
          <Translation>Edit</Translation>
        </Button>
      )}
    </div>
  );
};

/** DestinationsTable lists a Tenant's destinations, or what holds where there are none. */
export const DestinationsTable = (props: Allowed & { onRemove?: (i: number) => void }) => {
  const list = props.destinations || [];
  if (list.length === 0) {
    return <p>{fallback(props)}</p>;
  }
  return (
    <Table dataSource={list} locale={locale().Table}>
      <Table.Column title={t('Clusters')} cell={(_: any, __: number, x: DestinationSelector) => clustersOf(x)} />
      <Table.Column
        title={t('Namespaces')}
        cell={(_: any, __: number, x: DestinationSelector) => (x.envs || []).join(', ')}
      />
      {props.onRemove && (
        <Table.Column
          width={120}
          cell={(_: any, i: number) => (
            <Button text warning onClick={() => props.onRemove?.(i)}>
              <Translation>Remove</Translation>
            </Button>
          )}
        />
      )}
    </Table>
  );
};

/** DestinationsDialog edits what a Tenant may reach, from the level above it. */
export const DestinationsDialog = (props: { tenant: string; title: string; onClose: () => void }) => {
  const [s, setS] = useState<TenantSettings>();
  const [adding, setAdding] = useState(false);
  const refused = (e: any) => {
    Message.error(e?.Message || t('The hub refused the change'));
  };
  useEffect(() => {
    loadTenantSettings(props.tenant).then(setS).catch(refused);
  }, [props.tenant]);
  const set = (allowedDestinations: DestinationSelector[]) =>
    s &&
    setPolicies(s.name, { sessions: s.sessions || {}, attributes: s.attributes || {}, allowedDestinations })
      .then((next) => {
        setS(next);
        setAdding(false);
        Message.success(t('Saved'));
      })
      .catch(refused);
  const list = s?.allowedDestinations || [];
  return (
    <>
      <Dialog
        v2
        visible
        width={720}
        title={`${t('Allowed Destinations')}: ${props.title}`}
        footer={false}
        locale={locale().Dialog}
        onClose={props.onClose}
      >
        <Loading visible={!s} style={{ width: '100%' }}>
          {s && (
            <>
              {s.can.policies && (
                <div style={{ textAlign: 'right', marginBottom: 12 }}>
                  <Button type="primary" onClick={() => setAdding(true)}>
                    <Translation>Add Destination</Translation>
                  </Button>
                </div>
              )}
              <DestinationsTable
                platform={s.platform}
                hubOnly={s.hubOnly}
                parent={s.parent}
                destinations={list}
                onRemove={s.can.policies ? (i) => set(list.filter((_, j) => j !== i)) : undefined}
              />
            </>
          )}
        </Loading>
      </Dialog>
      {adding && s && (
        <DestinationDialog
          clusters={s.clusters || []}
          onClose={() => setAdding(false)}
          onOk={(d) => set([...list, d])}
        />
      )}
    </>
  );
};

/** DestinationDialog asks for clusters, by name, by label or both, and the namespaces there. */
const DestinationDialog = (props: {
  clusters: TenantCluster[];
  onClose: () => void;
  onOk: (d: DestinationSelector) => void;
}) => {
  const [names, setNames] = useState<string[]>(props.clusters.length === 1 ? [props.clusters[0].name] : []);
  const [labels, setLabels] = useState<string[]>([]);
  const [envs, setEnvs] = useState('');
  const list = envs
    .split(',')
    .map((x) => x.trim())
    .filter(Boolean);
  const known = Array.from(new Set(props.clusters.flatMap((c) => Object.entries(c.labels || {}).map(pair)))).sort();
  const matched = props.clusters.filter(
    (c) =>
      labels.length > 0 &&
      labels.every((l) =>
        Object.entries(c.labels || {})
          .map(pair)
          .includes(l)
      )
  );
  return (
    <Dialog
      v2
      visible
      title={<Translation>Add Destination</Translation>}
      locale={locale().Dialog}
      onClose={props.onClose}
      onCancel={props.onClose}
      okProps={{ disabled: (names.length === 0 && labels.length === 0) || list.length === 0 }}
      onOk={() =>
        props.onOk({
          clusters: names.length > 0 ? names : undefined,
          clusterSelector:
            labels.length > 0
              ? {
                  matchLabels: Object.fromEntries(
                    labels.map((l) => [l.slice(0, l.indexOf('=')), l.slice(l.indexOf('=') + 1)])
                  ),
                }
              : undefined,
          envs: list,
        })
      }
    >
      <Form labelAlign="top">
        <Form.Item label={<Translation>Clusters</Translation>}>
          <Select
            mode="multiple"
            showSearch
            style={{ width: '100%' }}
            placeholder={t('Please select')}
            notFoundContent={t('No clusters to choose from')}
            locale={locale().Select}
            value={names}
            onChange={(v: string[]) => setNames(v)}
            dataSource={props.clusters.map((c) => ({ value: c.name, label: clusterName(c) }))}
          />
        </Form.Item>
        <Form.Item
          label={<Translation>Clusters with Labels</Translation>}
          help={
            labels.length > 0
              ? `${t('Matches Now')}: ${matched.map(clusterName).join(', ') || t('none')}`
              : t('Includes clusters that join later')
          }
        >
          <Select
            mode="multiple"
            showSearch
            style={{ width: '100%' }}
            placeholder={t('Please select')}
            notFoundContent={t('No labels to choose from')}
            locale={locale().Select}
            value={labels}
            onChange={(v: string[]) => setLabels(v)}
            dataSource={known.map((l) => ({ value: l, label: l }))}
          />
        </Form.Item>
        <Form.Item
          label={<Translation>Namespaces</Translation>}
          required
          help={t('Comma separated; a trailing * matches a prefix')}
        >
          <Input value={envs} onChange={(v: string) => setEnvs(v)} placeholder="shop-*" />
        </Form.Item>
      </Form>
    </Dialog>
  );
};
