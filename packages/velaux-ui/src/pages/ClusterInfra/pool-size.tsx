import { Input, NumberPicker, Radio } from '@alifd/next';
import React, { useState } from 'react';

import { Translation } from '../../components/Translation';
import { EditDialog, Field, TextField } from './editing';
import { countOf, isDuration, isQuantity, shortDuration, shrinks, waits } from './pool-edits';
import { say } from './setup';
import { t } from './shared';
import type { WrittenMetric, WrittenPool } from './types';

export type Size = {
  auto: boolean;
  replicas: number;
  min: number;
  max: number;
  targets: Record<'cpu' | 'memory', string>;
  capacities: Record<'cpu' | 'memory', string>;
};

const resources = ['cpu', 'memory'] as const;
const names = { cpu: 'CPU', memory: 'Memory' };

// sizeFrom is the size of spec as the form has it. desired is how many clusters there are to be now, for one that becomes fixed.
export const sizeFrom = (spec?: Pick<WrittenPool, 'replicas' | 'autoscaling'>, desired?: number): Size => {
  const auto = spec?.autoscaling;
  const of = (r: 'cpu' | 'memory') => auto?.metrics?.find((m) => m.resource === r);
  const each = (get: (m?: WrittenMetric) => string) => ({ cpu: get(of('cpu')), memory: get(of('memory')) });
  return {
    auto: !!auto,
    replicas: spec?.replicas ?? desired ?? auto?.minReplicas ?? 1,
    min: auto?.minReplicas ?? Math.max(1, spec?.replicas || 1),
    max: auto?.maxReplicas ?? Math.max(3, spec?.replicas || 1),
    targets: auto ? each((m) => (m ? String(m.target) : '')) : { cpu: '60', memory: '' },
    capacities: each((m) => m?.memberCapacity || ''),
  };
};

const targetError = (v: string) => !!v && (!/^\d+$/.test(v) || Number(v) < 1 || Number(v) > 100) && 'From 1 to 100';
const capacityError = (v: string) => !!v && !isQuantity(v) && 'A quantity, such as 4 or 16Gi';

export const sizeError = (s: Size): string | undefined => {
  if (!s.auto) {
    return undefined;
  }
  if (s.min > s.max) {
    return 'The fewest clusters is more than the most';
  }
  if (!s.targets.cpu && !s.targets.memory) {
    return 'Set a CPU or memory target';
  }
  return resources.some((r) => targetError(s.targets[r]) || capacityError(s.capacities[r]))
    ? 'Check the highlighted fields'
    : undefined;
};

// sizeInto is spec with the size in place of its own, and what the form does not show of it kept.
export function sizeInto(spec: WrittenPool, s: Size, scaleDownAfter?: string): WrittenPool {
  const { replicas: _replicas, autoscaling: was, ...rest } = spec;
  if (!s.auto) {
    return { ...rest, replicas: s.replicas };
  }
  const metrics = resources
    .filter((r) => s.targets[r])
    .map((r): WrittenMetric => {
      const { memberCapacity: _capacity, ...m } = was?.metrics?.find((x) => x.resource === r) || {
        type: 'Utilization' as const,
        resource: r,
        target: 0,
      };
      return { ...m, target: Number(s.targets[r]), ...(s.capacities[r] && { memberCapacity: s.capacities[r].trim() }) };
    });
  const after = scaleDownAfter ?? was?.scaleDownAfter;
  return {
    ...rest,
    autoscaling: { minReplicas: s.min, maxReplicas: s.max, metrics, ...(after && { scaleDownAfter: after }) },
  };
}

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
          <Count label="Fewest Clusters" min={1} value={of.min} onChange={(min) => put({ min })} />
          <Count label="Most Clusters" min={1} value={of.max} onChange={(max) => put({ max })} />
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
                  help={t('Needed for virtual clusters')}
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
  const [after, setAfter] = useState(shortDuration(spec.autoscaling?.scaleDownAfter) || '10m');
  const [drain, setDrain] = useState(shortDuration(spec.drainTimeout) || '5m');
  const [replaces, setReplaces] = useState(!waits(spec));
  const [surge, setSurge] = useState(String(spec.updateStrategy?.maxSurge ?? 1));
  const [unavailable, setUnavailable] = useState(String(spec.updateStrategy?.maxUnavailable ?? 0));
  const next: WrittenPool = {
    ...sizeInto(spec, size, after.trim()),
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
    ((size.auto && durationError(after)) || durationError(drain) || countError(surge) || countError(unavailable)
      ? 'Check the highlighted fields'
      : undefined);
  const smaller = !!now && !wrong && shrinks(spec, next, now.desired);
  const removed = now ? now.desired - (size.auto ? size.max : size.replicas) : 0;
  const replaced = now && waits(spec) && replaces ? now.outdated : 0;
  const refused = (smaller || replaced > 0) && !mayDelete;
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
        <TextField
          label="Remove Clusters After"
          value={after}
          error={durationError(after)}
          help={t('How long fewer clusters must be enough')}
          onChange={setAfter}
        />
      )}
      <TextField
        label="Drain Timeout"
        value={drain}
        error={durationError(drain)}
        help={t('A cluster is removed after this, even if Applications are still on it')}
        onChange={setDrain}
      />
      <GroupHead>Updates</GroupHead>
      <Field label="When the Template Changes" wide>
        <Radio.Group value={replaces ? 'replace' : 'wait'} onChange={(v) => setReplaces(v === 'replace')}>
          <Radio value="replace">
            {t('Replace Clusters')}
            <small>{t('A few at a time, within the limits below')}</small>
          </Radio>
          <Radio value="wait">
            {t('Wait')}
            <small>{t('Clusters keep the old template until they are removed or a workflow step replaces them')}</small>
          </Radio>
        </Radio.Group>
      </Field>
      {replaces && (
        <>
          <TextField
            label="Extra Clusters"
            value={surge}
            error={countError(surge)}
            help={t('A number, or a percentage of the pool')}
            onChange={setSurge}
          />
          <TextField
            label="Unavailable Clusters"
            value={unavailable}
            error={countError(unavailable)}
            help={t('A number, or a percentage of the pool')}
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
          <Translation>You need permission to delete clusters to make this change.</Translation>
        </div>
      )}
      {!wrong && !refused && removed > 0 && (
        <div className="ci-wide op-notice tone-suspended">
          {removed}{' '}
          {t(removed === 1 ? 'cluster will be deleted with its data.' : 'clusters will be deleted with their data.')}
        </div>
      )}
      {!wrong && !refused && replaced > 0 && (
        <div className="ci-wide op-notice tone-suspended">
          {say('Clusters on the old template will be replaced: {{count}}', { count: replaced })}
        </div>
      )}
    </EditDialog>
  );
};
