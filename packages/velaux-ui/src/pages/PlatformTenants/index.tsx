import { Button, Dialog, Form, Input, Message, Table } from '@alifd/next';
import React, { useEffect, useState } from 'react';

import { createTopTenant } from '../../api/tenantSettings';
import { loadTenants } from '../../api/tenants';
import type { Tenant } from '../../api/tenants';
import { PageHeader } from '../../components/PageHeader';
import { DestinationsCell, DestinationsDialog } from '../../components/TenantDestinations';
import { PlatformMark } from '../../components/PlatformMark';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { locale } from '../../utils/locale';
import { hubBase } from '../../utils/hubBase';

const t = (s: string) => i18n.t(s).toString();

/** PlatformTenants lists every Tenant, for hub admins, who create the top-level ones. */
const PlatformTenants = () => {
  const [tenants, setTenants] = useState<Tenant[]>([]);
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<Tenant>();
  const [name, setName] = useState('');
  const [alias, setAlias] = useState('');
  const load = () =>
    loadTenants()
      .then((r) => setTenants(r?.tenants || []))
      .catch(() => setTenants([]));
  useEffect(() => {
    load();
  }, []);
  const valid = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/.test(name);
  return (
    <div>
      <PageHeader
        breadcrumb={[{ title: 'Tenants' }]}
        title="Tenants"
        description="Every Tenant on this hub; open one to manage it"
      >
        <Button type="primary" onClick={() => setAdding(true)}>
          <Translation>New Tenant</Translation>
        </Button>
      </PageHeader>
      <Table dataSource={tenants} locale={locale().Table}>
        <Table.Column
          title={t('Tenant')}
          cell={(_: any, __: number, x: Tenant) => (
            <a className="platform-inline" href={`${hubBase()}/tenants/${x.name}/tenant-settings/overview`}>
              {x.platform && <PlatformMark size={16} />}
              {x.path.join(' / ')}
            </a>
          )}
        />
        <Table.Column title={t('Name')} dataIndex="name" />
        <Table.Column title={t('Projects')} cell={(_: any, __: number, x: Tenant) => x.projects.length} />
        <Table.Column
          title={t('Allowed Destinations')}
          cell={(_: any, __: number, x: Tenant) => (
            <DestinationsCell
              platform={x.platform}
              hubOnly={x.hubOnly}
              parent={x.path.length > 1 ? x.path[x.path.length - 2] : undefined}
              destinations={x.allowedDestinations}
              onEdit={x.platform ? undefined : () => setEditing(x)}
            />
          )}
        />
      </Table>
      {editing && (
        <DestinationsDialog
          tenant={editing.name}
          title={editing.alias}
          onClose={() => {
            setEditing(undefined);
            load();
          }}
        />
      )}
      {adding && (
        <Dialog
          v2
          visible
          title={<Translation>New Tenant</Translation>}
          locale={locale().Dialog}
          onClose={() => setAdding(false)}
          onCancel={() => setAdding(false)}
          okProps={{ disabled: !valid }}
          onOk={() =>
            createTopTenant({ name, alias })
              .then(() => {
                setAdding(false);
                Message.success(t('Created'));
                load();
              })
              .catch((e: any) => Message.error(e?.Message || t('The hub refused the change')))
          }
        >
          <Form labelAlign="top">
            <Form.Item label={<Translation>Name</Translation>} required>
              <Input value={name} onChange={(v: string) => setName(v)} />
            </Form.Item>
            <Form.Item label={<Translation>Alias</Translation>}>
              <Input value={alias} onChange={(v: string) => setAlias(v)} />
            </Form.Item>
          </Form>
        </Dialog>
      )}
    </div>
  );
};

export default PlatformTenants;
