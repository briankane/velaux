import { Input, NumberPicker, Radio } from '@alifd/next';
import React, { useState } from 'react';

import { Translation } from '../../components/Translation';
import { EditDialog, Field, TextField } from './editing';
import {
  countOf,
  isDuration,
  isQuantity,
  keeping,
  resources,
  shortDuration,
  shrinks,
  sizeFrom,
  sizeInto,
  waits,
} from './pool-edits';
import type { Size } from './pool-edits';
import { say } from './setup';
import { t } from './shared';
import type { WrittenPool } from './types';

const names = { cpu: 'CPU', memory: 'Memory' };

const targetError = (v: string) => !!v && (!/^\d+$/.test(v) || Number(v) < 1 || Number(v) > 100) && 'From 1 to 100';
const capacityError = (v: string) => !!v && !isQuantity(v) && 'A quantity, such as 4 or 16Gi';

export const sizeError = (s: Size): string | undefined => {
  if (!s.auto) {
    return undefined;
  }
  if (s.min > s.max) {
    return 'Minimum is higher than maximum';
  }
  if (!s.targets.cpu && !s.targets.memory) {
    return 'Set a CPU or memory target';
  }
  return resources.some((r) => targetError(s.targets[r]) || capacityError(s.capacities[r]))
    ? 'Check the highlighted fields'
    : undefined;
};

const Percent = (props: { label: string; value: string; error?: string | false; onChange: (v: string) => void }) => (
  <Field label={props.label} error={props.error}>
    <Input
      value={props.value}
      placeholder={t('Not used')}
      addonTextAfter="%"
      style={{ width: '100%' }}
      aria-label={props.label}
      onChange={props.onChange}
    />
  </Field>
);

const Count = (props: { label: string; min: number; value: number; onChange: (v: number) => void }) => (
  <Field label={props.label} required>
    <NumberPicker
      min={props.min}
      value={props.value}
      aria-label={props.label}
      onChange={(v: number) => props.onChange(v)}
    />
  </Field>
);

export const GroupHead = ({ children, aside }: { children: string; aside?: React.ReactNode }) => (
  <div className="ci-wide ci-edit-group-head">
    <h4>{t(children)}</h4>
    {aside}
  </div>
);

// SizeFields is a fixed size, or bounds with what the clusters are to be used to. full has how much each cluster has too.
export const SizeFields = ({ of, full, onChange }: { of: Size; full?: boolean; onChange: (s: Size) => void }) => {
  const put = (part: Partial<Size>) => onChange({ ...of, ...part });
  return (
    <>
      <GroupHead>Size</GroupHead>
      <Field label="Clusters" wide>
        <Radio.Group value={of.auto ? 'auto' : 'fixed'} onChange={(v) => put({ auto: v === 'auto' })}>
          <Radio value="fixed">{t('Fixed')}</Radio>
          <Radio value="auto">{t('Autoscaled')}</Radio>
        </Radio.Group>
      </Field>
      {of.auto ? (
        <>
          <Count label="Minimum Clusters" min={1} value={of.min} onChange={(min) => put({ min })} />
          <Count label="Maximum Clusters" min={1} value={of.max} onChange={(max) => put({ max })} />
          {resources.map((r) => (
            <React.Fragment key={r}>
              <Percent
                label={`${names[r]} Target`}
                value={of.targets[r]}
                error={targetError(of.targets[r])}
                onChange={(v) => put({ targets: { ...of.targets, [r]: v.trim() } })}
              />
              {full && (
                <TextField
                  label={`${names[r]} per Cluster`}
                  value={of.capacities[r]}
                  disabled={!of.targets[r]}
                  error={capacityError(of.capacities[r])}
                  help={t('Required for virtual clusters')}
                  onChange={(v) => put({ capacities: { ...of.capacities, [r]: v.trim() } })}
                />
              )}
            </React.Fragment>
          ))}
        </>
      ) : (
        <Count label="Number of Clusters" min={0} value={of.replicas} onChange={(replicas) => put({ replicas })} />
      )}
    </>
  );
};

const durationError = (v: string) => !isDuration(v) && 'A duration, such as 10m or 1h30m';
const heldError = (v: string) => !!v.trim() && !/^\d+$/.test(v.trim()) && 'A number';
const countError = (v: string) => countOf(v) === undefined && 'A number, or a percentage such as 25%';

// SizeDialog is how many clusters a pool has, and how they are replaced and removed.
export const SizeDialog = (props: {
  spec: WrittenPool;
  // now is how the pool is, which one that is not created yet has nothing of.
  now?: { desired: number; outdated: number };
  mayDelete: boolean;
  onSave: (spec: WrittenPool) => Promise<unknown>;
  onClose: () => void;
}) => {
  const { spec, now, mayDelete } = props;
  const [size, setSize] = useState(sizeFrom(spec, now?.desired));
  const [upAfter, setUpAfter] = useState(shortDuration(spec.autoscaling?.scaleUpAfter) || '30s');
  const [after, setAfter] = useState(shortDuration(spec.autoscaling?.scaleDownAfter) || '10m');
  const [drain, setDrain] = useState(shortDuration(spec.drainTimeout) || '5m');
  const [replaces, setReplaces] = useState(!waits(spec));
  const [surge, setSurge] = useState(String(spec.updateStrategy?.maxSurge ?? 1));
  const [unavailable, setUnavailable] = useState(String(spec.updateStrategy?.maxUnavailable ?? 0));
  const [deletesData, setDeletesData] = useState(!!spec.deleteData);
  const [held, setHeld] = useState(String(spec.maxHeldReplicas ?? ''));
  const next: WrittenPool = {
    ...keeping(sizeInto(spec, size, { scaleUpAfter: upAfter.trim(), scaleDownAfter: after.trim() }), deletesData, held),
    drainTimeout: drain.trim(),
    updateStrategy: {
      ...spec.updateStrategy,
      type: replaces ? 'RollingUpdate' : 'OnDelete',
      maxSurge: countOf(surge),
      maxUnavailable: countOf(unavailable),
    },
  };
  const wrong =
    sizeError(size) ||
    ((size.auto && (durationError(upAfter) || durationError(after))) ||
    durationError(drain) ||
    countError(surge) ||
    countError(unavailable) ||
    heldError(held)
      ? 'Check the highlighted fields'
      : undefined);
  const smaller = !!now && !wrong && shrinks(spec, next, now.desired);
  const removed = now ? now.desired - (size.auto ? size.max : size.replicas) : 0;
  const replaced = now && waits(spec) && replaces ? now.outdated : 0;
  const refused = (smaller || replaced > 0 || (!!now && deletesData && !spec.deleteData)) && !mayDelete;
  const data = t(deletesData ? 'Data on them will be lost.' : 'Those with data stay.');
  return (
    <EditDialog
      title="Size and Updates"
      ok={now ? 'Save' : 'Done'}
      disabled={!!wrong || refused}
      onSave={() => props.onSave(next)}
      onClose={props.onClose}
    >
      <SizeFields full of={size} onChange={setSize} />
      {size.auto && (
        <>
          <TextField
            label="Add Clusters After"
            value={upAfter}
            error={durationError(upAfter)}
            help={t('How long the target has to be exceeded')}
            onChange={setUpAfter}
          />
          <TextField label="Remove Clusters After" value={after} error={durationError(after)} onChange={setAfter} />
        </>
      )}
      <TextField
        label="Drain Timeout"
        value={drain}
        error={durationError(drain)}
        help={t('Deleted after this, even with Applications on it')}
        onChange={setDrain}
      />
      <TextField
        label="Maximum Held Clusters"
        value={held}
        placeholder={t('No limit')}
        error={heldError(held)}
        help={t('Clusters kept because applications need them')}
        onChange={setHeld}
      />
      <Field label="Clusters with Data" wide>
        <Radio.Group value={deletesData ? 'delete' : 'keep'} onChange={(v) => setDeletesData(v === 'delete')}>
          <Radio value="keep">{t('Keep')}</Radio>
          <Radio value="delete">{t('Delete with Their Data')}</Radio>
        </Radio.Group>
      </Field>
      <GroupHead>Updates</GroupHead>
      <Field label="When the Template Changes" wide>
        <Radio.Group value={replaces ? 'replace' : 'wait'} onChange={(v) => setReplaces(v === 'replace')}>
          <Radio value="replace">{t('Replace Clusters')}</Radio>
          <Radio value="wait">{t('Wait')}</Radio>
        </Radio.Group>
      </Field>
      {replaces && (
        <>
          <TextField
            label="Extra Clusters"
            value={surge}
            error={countError(surge)}
            help={t('Number or percentage')}
            onChange={setSurge}
          />
          <TextField
            label="Unavailable Clusters"
            value={unavailable}
            error={countError(unavailable)}
            help={t('Number or percentage')}
            onChange={setUnavailable}
          />
        </>
      )}
      {wrong && wrong !== 'Check the highlighted fields' && (
        <div className="ci-wide op-notice tone-failed">
          <Translation>{wrong}</Translation>
        </div>
      )}
      {refused && (
        <div className="ci-wide op-notice tone-neutral">
          <Translation>You need permission to delete clusters.</Translation>
        </div>
      )}
      {!wrong && !refused && removed > 0 && (
        <div className="ci-wide op-notice tone-suspended">
          {removed === 1
            ? t('1 cluster will be deleted.')
            : say('{{count}} clusters will be deleted.', { count: removed })}{' '}
          {data}
        </div>
      )}
      {!wrong && !refused && replaced > 0 && (
        <div className="ci-wide op-notice tone-suspended">
          {say('Clusters to replace: {{count}}', { count: replaced })}. {data}
        </div>
      )}
    </EditDialog>
  );
};
