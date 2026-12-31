import { Dialog, Form, Input } from '@alifd/next';
import React, { useState } from 'react';

import i18n from '../../i18n';
import { locale } from '../../utils/locale';
import { Translation } from '../Translation';

const t = (s: string) => i18n.t(s).toString();

/** NameDialog asks for a name and, for a Tenant, an alias. */
export const NameDialog = (props: {
  title: string;
  alias?: boolean;
  onClose: () => void;
  onOk: (name: string, alias: string) => void;
}) => {
  const [name, setName] = useState('');
  const [alias, setAlias] = useState('');
  const valid = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/.test(name);
  return (
    <Dialog
      v2
      visible
      title={<Translation>{props.title}</Translation>}
      locale={locale().Dialog}
      onClose={props.onClose}
      onCancel={props.onClose}
      okProps={{ disabled: !valid }}
      onOk={() => props.onOk(name, alias)}
    >
      <Form labelAlign="top">
        <Form.Item
          label={<Translation>Name</Translation>}
          required
          help={name && !valid ? t('Lower case letters, numbers and hyphens') : undefined}
          validateState={name && !valid ? 'error' : undefined}
        >
          <Input value={name} onChange={(v: string) => setName(v)} />
        </Form.Item>
        {props.alias && (
          <Form.Item label={<Translation>Alias</Translation>}>
            <Input value={alias} onChange={(v: string) => setAlias(v)} />
          </Form.Item>
        )}
      </Form>
    </Dialog>
  );
};
