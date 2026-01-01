import { Dialog, Form, Loading, Message, Select } from '@alifd/next';
import { Link } from 'dva/router';
import React, { useEffect, useState } from 'react';

import type { TemplateAccess } from '../../api/appTemplate';
import type { Tenant } from '../../api/tenants';
import { loadTenants } from '../../api/tenants';
import type { TenantAccess } from '../../api/tenantSettings';
import { loadAccess, setAccess } from '../../api/tenantSettings';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { locale } from '../../utils/locale';
import type { Failure } from '../../utils/polling';
import { failureOf } from '../../utils/polling';
import { sentence } from '../Library/library';
import { accessLink, grantable, tenantsToGrant } from './templates';

type Props = { title: string; access: TemplateAccess; onClose: () => void; onGranted: () => void };

// GrantDialog lets a Tenant install a template.
export const GrantDialog = (props: Props) => {
  const { access } = props;
  const [tenants, setTenants] = useState<Tenant[]>();
  const [tenant, setTenant] = useState('');
  const [held, setHeld] = useState<{ of: string; access: TenantAccess }>();
  const [failure, setFailure] = useState<Failure>();
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    loadTenants().then(
      (res) => setTenants(res?.tenants || []),
      (e) => setFailure(failureOf(e))
    );
  }, []);
  useEffect(() => {
    if (!tenant) {
      return undefined;
    }
    let live = true;
    setFailure(undefined);
    loadAccess(tenant, 'tenant').then(
      (a) => live && setHeld({ of: tenant, access: a }),
      (e) => live && setFailure(failureOf(e))
    );
    return () => {
      live = false;
    };
  }, [tenant]);

  const now = held?.of === tenant ? held.access : undefined;
  const can = now && grantable(now, access.role);
  const grant = () => {
    if (!now) {
      return;
    }
    setSaving(true);
    setFailure(undefined);
    setAccess(tenant, { scope: 'tenant', was: now.ticked, ticked: [...now.ticked, access.role] }).then(props.onGranted, (e) => {
      setSaving(false);
      setFailure(failureOf(e));
    });
  };
  const options = tenantsToGrant(tenants || [], access);
  const link = (
    <Link to={accessLink(tenant)}>
      <Translation>Open its Access page</Translation>
    </Link>
  );
  return (
    <Dialog
      v2
      visible
      width={520}
      title={i18n.t('Grant {{template}}', { template: props.title }).toString()}
      locale={{ ...locale().Dialog, ok: i18n.t('Grant').toString() }}
      onClose={props.onClose}
      onCancel={props.onClose}
      okProps={{ disabled: can?.state !== 'yes' || saving, loading: saving }}
      onOk={grant}
      className="app-templates-dialog"
    >
      <Loading visible={!tenants && !failure} style={{ width: '100%' }}>
        <Form labelAlign="top">
          <Form.Item
            label={<Translation>Tenant</Translation>}
            help={
              can?.state === 'yes'
                ? i18n.t('Every project in this Tenant, and in the Tenants under it, can then install it.').toString()
                : undefined
            }
          >
            <Select
              showSearch
              value={tenant || undefined}
              dataSource={options}
              onChange={(v: string) => setTenant(v || '')}
              placeholder={i18n.t('Choose a Tenant').toString()}
              notFoundContent={i18n.t('Every Tenant has it already').toString()}
              locale={locale().Select}
              aria-label={i18n.t('Tenant').toString()}
              style={{ width: '100%' }}
            />
          </Form.Item>
        </Form>
        {can?.state === 'given' && (
          <Message type="notice">
            {can.from
              ? i18n.t('This Tenant can install it already, from {{from}}.', { from: can.from }).toString()
              : i18n.t('This Tenant can install it already.').toString()}
          </Message>
        )}
        {can?.state === 'limited' && (
          <Message type="warning">
            <Translation>The limit on this Tenant leaves this template out. Change the limit first.</Translation> {link}
          </Message>
        )}
        {can?.state === 'forbidden' && (
          <Message type="notice">
            <Translation>You do not have permission to change what this Tenant can use.</Translation>
          </Message>
        )}
        {failure && (
          <div className="library-refused" role="alert">
            {sentence(failure.message) || <Translation>VelaUX couldn&apos;t be reached.</Translation>}
          </div>
        )}
      </Loading>
    </Dialog>
  );
};
