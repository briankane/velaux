import { Button, Dialog, Form, Message, Radio, Select } from '@alifd/next';
import React, { useEffect, useState } from 'react';
import { AiOutlineDisconnect, AiOutlineEdit } from 'react-icons/ai';

import { listBlueprintChoices, setClusterBlueprint } from '../../api/clusterInfra';
import Permission from '../../components/Permission';
import { RowAction } from '../../components/RowAction';
import { Translation } from '../../components/Translation';
import { locale } from '../../utils/locale';
import { assigned, versionOf } from './model';
import { t } from './shared';
import type { BlueprintChoice, BlueprintRef, FleetCluster } from './types';

type Props = { c: FleetCluster; onClose: () => void; onSaved: () => void };

const called = (c: FleetCluster) => c.alias || c.metadata.name;

const Notice = (props: { tone: 'suspended' | 'failed'; children: React.ReactNode }) => (
  <div className={`op-notice ci-notice tone-${props.tone}`}>{props.children}</div>
);

// useSave has the cluster follow a blueprint or none, and keeps why it was refused for the dialog to show.
function useSave({ c, onSaved }: Props) {
  const [saving, setSaving] = useState(false);
  const [refused, setRefused] = useState('');
  const save = (ref?: BlueprintRef) => {
    setSaving(true);
    setRefused('');
    setClusterBlueprint(c.metadata.name, ref)
      .then(() => {
        Message.success(t('Saved'));
        onSaved();
      })
      .catch((e: any) => {
        setSaving(false);
        setRefused(e?.Message || t('The hub refused the change'));
      });
  };
  return { saving, refused, save };
}

// BlueprintDialog chooses the blueprint a cluster follows, and whether rollouts may move it.
const BlueprintDialog = (props: Props) => {
  const { c, onClose } = props;
  const { saving, refused, save } = useSave(props);
  const was = c.spec.blueprintRef;
  const at = assigned(c);
  const [blueprints, setBlueprints] = useState<BlueprintChoice[]>();
  const [unread, setUnread] = useState('');
  const [name, setName] = useState(was?.name || '');
  const [pin, setPin] = useState(!!was?.revision);
  const [revision, setRevision] = useState(at);
  useEffect(() => {
    listBlueprintChoices(c.metadata.name)
      .then((r) => setBlueprints(r?.blueprints || []))
      .catch((e: any) => setUnread(e?.Message || t('The blueprints could not be read')));
  }, [c.metadata.name]);
  const picked = blueprints?.find((b) => b.name === name);
  const another = !!was && !!name && name !== was.name;
  const moves = pin && !!revision && !another && revision !== at;
  return (
    <Dialog
      v2
      visible
      width={520}
      title={`${t('Blueprint for')} ${called(c)}`}
      locale={locale().Dialog}
      onClose={onClose}
      onCancel={onClose}
      onOk={() => save({ name, revision: pin ? revision : undefined })}
      okProps={{ children: t('Save'), loading: saving, disabled: !name || (pin && !revision) }}
    >
      <Form labelAlign="top" className="ci-dialog">
        <Form.Item label={t('Blueprint')}>
          <Select
            value={name || undefined}
            style={{ width: '100%' }}
            state={blueprints || unread ? undefined : 'loading'}
            placeholder={t('Choose a Blueprint')}
            dataSource={(blueprints || []).map((b) => ({ value: b.name, label: b.name }))}
            onChange={(v: string) => {
              setName(v);
              setRevision(undefined);
            }}
            aria-label="Blueprint"
          />
        </Form.Item>
        {name && (
          <Form.Item label={t('Version')}>
            <Radio.Group value={pin ? 'pin' : 'follow'} onChange={(v: any) => setPin(v === 'pin')} direction="ver">
              <Radio value="follow">
                <Translation>Follow Rollouts</Translation>
                <small>
                  {another || !was
                    ? t('It starts on the newest version, and rollouts move it from there')
                    : t('It stays on its version until a rollout moves it')}
                </small>
              </Radio>
              <Radio value="pin">
                <Translation>Pin a Version</Translation>
                <small>{t('Rollouts leave it where it is')}</small>
              </Radio>
            </Radio.Group>
            {pin && (
              <Select
                value={revision}
                className="ci-pin"
                placeholder={t('Version')}
                dataSource={(picked?.revisions || []).map((r) => ({ value: r.name, label: versionOf(r.name) }))}
                onChange={(v: string) => setRevision(v)}
                aria-label="Version"
              />
            )}
          </Form.Item>
        )}
      </Form>
      {another && (
        <Notice tone="suspended">
          <Translation>What only the old blueprint set up is removed from the cluster</Translation>: {was?.name}.
        </Notice>
      )}
      {moves && (
        <Notice tone="suspended">
          <Translation>
            The cluster moves as soon as this is saved, with no rollout to check it or put it back.
          </Translation>
        </Notice>
      )}
      {(refused || unread) && <Notice tone="failed">{refused || unread}</Notice>}
    </Dialog>
  );
};

// DetachDialog says what letting go of a blueprint does before it is done.
const DetachDialog = (props: Props) => {
  const { c, onClose } = props;
  const { saving, refused, save } = useSave(props);
  return (
    <Dialog
      v2
      visible
      width={520}
      title={`${t('Detach the Blueprint From')} ${called(c)}`}
      locale={locale().Dialog}
      onClose={onClose}
      onCancel={onClose}
      onOk={() => save()}
      okProps={{ children: t('Detach'), loading: saving, warning: true }}
    >
      <p>
        <Translation>This removes everything in the cluster set up by</Translation>{' '}
        <strong>{c.spec.blueprintRef?.name}</strong>.
      </p>
      <p>
        <Translation>The cluster stays joined, and whatever else runs in it is left as it is.</Translation>
      </p>
      {refused && <Notice tone="failed">{refused}</Notice>}
    </Dialog>
  );
};

// BlueprintActions change which blueprint a cluster follows, for whoever may: small in a row of the list.
export const BlueprintActions = (props: { c: FleetCluster; onSaved: () => void; small?: boolean }) => {
  const { c, small, onSaved } = props;
  const [open, setOpen] = useState<'edit' | 'detach'>();
  const dialog = {
    c,
    onClose: () => setOpen(undefined),
    onSaved: () => {
      setOpen(undefined);
      onSaved();
    },
  };
  const attached = !!c.spec.blueprintRef;
  return (
    <Permission request={{ resource: `cluster:${c.metadata.name}`, action: 'update' }} project="">
      <>
        {small ? (
          <>
            <RowAction icon={<AiOutlineEdit />} label="Edit Blueprint" onClick={() => setOpen('edit')} />
            {attached && (
              <RowAction icon={<AiOutlineDisconnect />} label="Detach" danger onClick={() => setOpen('detach')} />
            )}
          </>
        ) : (
          <>
            <Button onClick={() => setOpen('edit')}>
              <Translation>Edit Blueprint</Translation>
            </Button>
            {attached && (
              <Button warning onClick={() => setOpen('detach')} className="ci-detach">
                <Translation>Detach</Translation>
              </Button>
            )}
          </>
        )}
        {open === 'edit' && <BlueprintDialog {...dialog} />}
        {open === 'detach' && <DetachDialog {...dialog} />}
      </>
    </Permission>
  );
};
