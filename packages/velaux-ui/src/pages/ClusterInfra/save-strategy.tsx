import { Button, Dialog, Field, Form, Input, Message } from '@alifd/next';
import React, { useState } from 'react';

import type { WorkflowStep } from '@velaux/data';
import { createStrategy, listStrategies } from '../../api/clusterInfra';
import Permission from '../../components/Permission';
import { Translation } from '../../components/Translation';
import { checkName } from '../../utils/common';
import { locale } from '../../utils/locale';
import { namespaceOf } from './model';
import { t, unread } from './shared';
import type { Strategy } from './types';

// NameStrategy asks for the name of a new strategy, which none of those in taken may have, and what it is for.
export const NameStrategy = (props: {
  title: string;
  ok: string;
  taken: Strategy[];
  busy?: boolean;
  onOk: (values: { name: string; description?: string }) => void;
  onClose: () => void;
  children?: React.ReactNode;
}) => {
  const field = Field.useField();
  return (
    <Dialog
      v2
      visible
      width={520}
      title={t(props.title)}
      locale={locale().Dialog}
      onClose={props.onClose}
      onCancel={props.onClose}
      onOk={() => field.validate((error: any, values: any) => !error && props.onOk(values))}
      okProps={{ children: t(props.ok), loading: props.busy }}
    >
      <Form labelAlign="top" className="ci-dialog" field={field}>
        <Form.Item label={t('Name')} required>
          <Input
            {...field.init('name', {
              rules: [
                { required: true, pattern: checkName, message: t('Please enter a valid name') },
                {
                  validator: (_rule: any, value: any, done: (e?: string) => void) =>
                    done(
                      props.taken.some((s) => s.metadata.name === value) ? t('This name is already in use') : undefined
                    ),
                },
              ],
            })}
            maxLength={63}
            name="name"
          />
        </Form.Item>
        <Form.Item label={t('Description')}>
          <Input {...field.init('description')} name="description" />
        </Form.Item>
        {props.children}
      </Form>
    </Dialog>
  );
};

// SaveAsStrategy keeps steps as a strategy others can go by: those given, or those of a rollout.
export const SaveAsStrategy = (props: {
  namespace?: string;
  steps?: WorkflowStep[];
  rollout?: string;
  onSaved?: (name: string) => void;
}) => {
  const { steps, rollout, onSaved } = props;
  const namespace = namespaceOf(props);
  const [open, setOpen] = useState(false);
  const [saving, setSaving] = useState(false);
  const [taken, setTaken] = useState<Strategy[]>([]);
  const save = (values: { name: string; description?: string }) => {
    setSaving(true);
    createStrategy({ ...values, namespace, steps, rollout })
      .then(() => {
        setOpen(false);
        Message.success(t('Saved'));
        onSaved?.(values.name);
      })
      .catch((e: any) => Message.error(e?.Message || t('Could not save the change')))
      .finally(() => setSaving(false));
  };
  return (
    <Permission request={{ resource: 'cluster:*', action: 'update' }} project="">
      <Button
        disabled={!rollout && !steps?.length}
        onClick={() => {
          listStrategies()
            .then((r) => setTaken((r?.strategies || []).filter((s) => namespaceOf(s.metadata) === namespace)))
            .catch(unread);
          setOpen(true);
        }}
      >
        <Translation>Save as Strategy</Translation>
      </Button>
      {open && (
        <NameStrategy
          title="Save as Strategy"
          ok="Save"
          taken={taken}
          busy={saving}
          onOk={save}
          onClose={() => setOpen(false)}
        />
      )}
    </Permission>
  );
};
