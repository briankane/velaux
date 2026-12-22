import { Button, Dialog, Form, Select, Table } from '@alifd/next';
import React, { useState } from 'react';
import { AiOutlineArrowRight } from 'react-icons/ai';

import type { Connection, Sharing, SharingRule, TenantSettings } from '../../api/tenantSettings';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { locale } from '../../utils/locale';

const t = (s: string) => i18n.t(s).toString();

const kinds: Array<{ key: 'configs' | 'configMaps' | 'secrets'; label: string }> = [
  { key: 'configs', label: 'Configs' },
  { key: 'configMaps', label: 'ConfigMaps' },
  { key: 'secrets', label: 'Secrets' },
];

const named = (names?: string[]) => (names || []).map((n) => (n === '*' ? t('all') : n)).join(', ');

/** whats lists what a rule shares, one line a kind. */
const whats = (r: SharingRule) => [
  ...kinds.filter((k) => r[k.key]?.length).map((k) => ({ kind: t(k.label), names: named(r[k.key]) })),
  ...(r.objects || []).map((o) => ({ kind: o.kind.split('.')[0], names: `${named(o.names)} (${o.verbs.join(', ')})` })),
];

const opens = (c: Connection) => [
  ...kinds.filter((k) => c[k.key]).map((k) => t(k.label)),
  ...(c.rules || []).flatMap((r) => r.kinds.map((k) => `${k.split('.')[0]} (${r.verbs.join(', ')})`)),
];

/** ShareDialog asks what to share, from where and with whom. */
const ShareDialog = (props: {
  settings: TenantSettings;
  onClose: () => void;
  onOk: (project: string, rule: SharingRule) => void;
}) => {
  const { settings: s } = props;
  const [from, setFrom] = useState('');
  const [to, setTo] = useState<string[]>([]);
  const [names, setNames] = useState<Record<string, string[]>>({});
  const out = (s.connections || []).filter((c) => !!c.to && c.to !== s.name).map((c) => c.to);
  const shared = kinds.some((k) => names[k.key]?.length);
  const build = (): SharingRule => {
    const projects = to.filter((x) => x.includes('/'));
    const tenants = to.filter((x) => !x.includes('/'));
    const rule: SharingRule = { with: {} };
    if (tenants.length) {
      rule.with.tenants = tenants;
    }
    if (projects.length) {
      rule.with.projects = projects;
    }
    kinds.forEach((k) => {
      if (names[k.key]?.length) {
        rule[k.key] = names[k.key];
      }
    });
    return rule;
  };
  return (
    <Dialog
      v2
      visible
      width={560}
      title={<Translation>Share with Another Tenant</Translation>}
      locale={locale().Dialog}
      onClose={props.onClose}
      onCancel={props.onClose}
      okProps={{ disabled: !to.length || !shared }}
      onOk={() => props.onOk(from, build())}
    >
      <Form labelAlign="top">
        <Form.Item label={<Translation>Share from</Translation>}>
          <Select
            locale={locale().Select}
            value={from}
            onChange={(v: string) => setFrom(v)}
            style={{ width: '100%' }}
            dataSource={[
              { value: '', label: t('The Tenant’s shared Configs') },
              ...(s.projects || []).map((p) => ({ value: p, label: `${t('Project')} ${p}` })),
            ]}
          />
        </Form.Item>
        <Form.Item
          label={<Translation>Share with</Translation>}
          required
          help={t('A Tenant, which includes the Tenants below it, or one project as tenant/project')}
        >
          <Select
            locale={locale().Select}
            mode="tag"
            value={to}
            onChange={(v: string[]) => setTo(v)}
            style={{ width: '100%' }}
            placeholder={t('Choose or type a Tenant')}
            dataSource={Array.from(new Set(out))}
          />
        </Form.Item>
        {kinds.map((k) => (
          <Form.Item key={k.key} label={<Translation>{k.label}</Translation>}>
            <Select
              locale={locale().Select}
              mode="tag"
              value={names[k.key] || []}
              onChange={(v: string[]) => setNames({ ...names, [k.key]: v })}
              style={{ width: '100%' }}
              placeholder={t('Names; * matches any')}
              dataSource={[]}
            />
          </Form.Item>
        ))}
      </Form>
    </Dialog>
  );
};

/** SharingTab shows what a Tenant and its projects share with other Tenants, and the connections that allow it. */
export const SharingTab = (props: {
  settings: TenantSettings;
  readOnly: React.ReactNode;
  open: (dialog?: React.ReactNode) => void;
  onSave: (project: string, rules: SharingRule[]) => void;
}) => {
  const { settings: s } = props;
  const sharing = s.sharing || [];
  const rulesOf = (project: string) => sharing.filter((x) => (x.project || '') === project);
  const editable = !props.readOnly;
  return (
    <div className="tenant-section">
      {props.readOnly}
      <div className="tenant-section-head">
        <h3>
          <Translation>Shared with Other Tenants</Translation>
        </h3>
        {editable && (
          <Button
            type="primary"
            onClick={() =>
              props.open(
                <ShareDialog
                  settings={s}
                  onClose={() => props.open(undefined)}
                  onOk={(project, rule) => props.onSave(project, [...rulesOf(project).map((x) => x.rule), rule])}
                />
              )
            }
          >
            <Translation>Share</Translation>
          </Button>
        )}
      </div>
      <Table dataSource={sharing} locale={locale().Table}>
        <Table.Column
          title={t('From')}
          cell={(_: any, __: number, x: Sharing) => (x.project ? `${t('Project')} ${x.project}` : t('The Tenant'))}
        />
        <Table.Column
          title={t('Shared with')}
          cell={(_: any, __: number, x: Sharing) =>
            [...(x.rule.with.tenants || []), ...(x.rule.with.projects || [])].join(', ')
          }
        />
        <Table.Column
          title={t('Shares')}
          cell={(_: any, __: number, x: Sharing) =>
            whats(x.rule).map((w) => (
              <div key={w.kind}>
                <span className="tenant-kind">{w.kind}</span> {w.names}
              </div>
            ))
          }
        />
        <Table.Column
          title={t('Status')}
          cell={(_: any, __: number, x: Sharing) =>
            x.closed?.length ? (
              <span className="tenant-closed">
                {t('Not all shared')}: {x.closed.join('; ')}
              </span>
            ) : (
              <span className="tenant-open">{t('Shared')}</span>
            )
          }
        />
        {editable && (
          <Table.Column
            width={120}
            cell={(_: any, __: number, x: Sharing) => (
              <Button
                text
                warning
                onClick={() =>
                  props.onSave(
                    x.project || '',
                    rulesOf(x.project || '')
                      .filter((y) => y !== x)
                      .map((y) => y.rule)
                  )
                }
              >
                <Translation>Remove</Translation>
              </Button>
            )}
          />
        )}
      </Table>

      <div className="tenant-section-head">
        <h3>
          <Translation>Connections</Translation>
        </h3>
      </div>
      <div className="tenant-hint">
        <Translation>What the Platform lets Tenants share with each other. Hub admins set these.</Translation>
      </div>
      <Table dataSource={s.connections || []} locale={locale().Table} className="tenant-connections">
        <Table.Column
          title={t('Between')}
          cell={(_: any, __: number, c: Connection) => (
            <span className="tenant-between">
              {c.from} <AiOutlineArrowRight size={12} /> {c.to}
            </span>
          )}
        />
        <Table.Column title={t('May share')} cell={(_: any, __: number, c: Connection) => opens(c).join(', ') || '-'} />
        <Table.Column title={t('Name')} dataIndex="name" />
      </Table>
    </div>
  );
};
