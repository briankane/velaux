import { Button, Checkbox, Dialog, Form, Message, Select } from '@alifd/next';
import { routerRedux } from 'dva/router';
import React, { useEffect, useState } from 'react';

import { listStrategies, startRollout } from '../../api/clusterInfra';
import { Translation } from '../../components/Translation';
import { locale } from '../../utils/locale';
import { connect } from 'dva';
import { breaksOf, namespaceOf, rolloutLink, versionOf } from './model';
import { t, unread } from './shared';
import { PlaneMoves } from './planes';
import type { Blueprint, RolloutDraft, Strategy } from './types';

// Breaks says which clusters would lose what they require, and asks to go on all the same.
export const Breaks = (props: {
  breaks: ReturnType<typeof breaksOf>;
  anyway: boolean;
  onChange: (anyway: boolean) => void;
}) =>
  props.breaks.length ? (
    <div className="op-notice tone-failed ci-breaks">
      <strong>
        <Translation>Other clusters rely on the version these are on</Translation>
      </strong>
      <ul>
        {props.breaks.map((x) => (
          <li key={`${x.cluster}/${x.of}/${x.version}`}>
            <strong>{x.cluster}</strong> ({x.blueprint}) <Translation>needs</Translation> {x.of} {x.version}
          </li>
        ))}
      </ul>
      <Checkbox checked={props.anyway} onChange={props.onChange}>
        <Translation>Move them anyway. This is recorded on the rollout.</Translation>
      </Checkbox>
    </div>
  ) : null;

const Start = (props: { b: Blueprint; onClose: () => void; dispatch?: (a: any) => void }) => {
  const { b, onClose, dispatch } = props;
  const [revision, setRevision] = useState(b.latest);
  const [strategies, setStrategies] = useState<Strategy[]>([]);
  const [strategy, setStrategy] = useState('');
  const [starting, setStarting] = useState(false);
  const [anyway, setAnyway] = useState(false);
  useEffect(() => {
    listStrategies()
      .then((r) => setStrategies(r?.strategies || []))
      .catch(unread);
  }, []);
  const breaks = breaksOf([{ b, revision }]);
  const held = breaks.length > 0 && !anyway;
  const moved = b.clusters.filter((c) => !c.pinned && c.revision !== revision);
  const pinned = b.clusters.filter((c) => c.pinned).length;
  const plan = strategies.find((s) => s.metadata.name === strategy);
  const start = () => {
    setStarting(true);
    startRollout({
      targetBlueprint: { name: b.metadata.name, revision },
      namespace: b.metadata.namespace,
      strategy: strategy || undefined,
      breakRequirements: (breaks.length > 0 && anyway) || undefined,
    })
      .then((r: any) => {
        onClose();
        r?.name && dispatch?.(routerRedux.push(rolloutLink(r.name, namespaceOf(b.metadata))));
      })
      .catch((e: any) => Message.error(e?.Message || t('The hub refused the rollout')))
      .finally(() => setStarting(false));
  };
  const editSteps = () => {
    const draft: RolloutDraft = {
      targets: [{ name: b.metadata.name, revision }],
      namespace: b.metadata.namespace,
      strategy: strategy || undefined,
      breakRequirements: (breaks.length > 0 && anyway) || undefined,
      steps: plan?.steps || [],
    };
    onClose();
    dispatch?.(routerRedux.push({ pathname: '/cluster-rollouts/new', state: draft }));
  };
  return (
    <Dialog
      v2
      visible
      width={560}
      title={`${t('Roll Out')} ${b.metadata.name}`}
      locale={locale().Dialog}
      onClose={onClose}
      onCancel={onClose}
      onOk={start}
      okProps={{
        children: t('Start Rollout'),
        loading: starting,
        disabled: !moved.length || held,
      }}
    >
      <Form labelAlign="top" className="ci-dialog">
        <Form.Item label={t('Version')}>
          <Select
            value={revision}
            style={{ width: '100%' }}
            dataSource={b.revisions.map((r) => ({
              value: r.name,
              label: r.name === b.latest ? `${versionOf(r.name)} (${t('Newest')})` : versionOf(r.name),
            }))}
            onChange={(v: string) => {
              setRevision(v);
              setAnyway(false);
            }}
          />
        </Form.Item>
        <Form.Item label={t('Strategy')}>
          <Select
            value={strategy}
            style={{ width: '100%' }}
            dataSource={[
              { value: '', label: t('All at Once') },
              ...strategies.map((s) => ({ value: s.metadata.name, label: s.metadata.name })),
            ]}
            onChange={(v: string) => setStrategy(v)}
            aria-label="Strategy"
          />
          <Button text type="primary" className="ci-edit-steps" disabled={!moved.length || held} onClick={editSteps}>
            <Translation>Edit Steps for This Rollout</Translation>
          </Button>
          <div className="op-help">
            {plan
              ? plan.description
              : t('Every cluster moves together, and all are put back if one is not healthy in time')}
          </div>
        </Form.Item>
      </Form>
      {plan && (
        <ol className="op-plan">
          {plan.steps.map((s) => (
            <li key={s.name}>{s.alias || s.name}</li>
          ))}
        </ol>
      )}
      <div className="op-notice tone-progressing">
        <strong>{moved.length}</strong> {t(moved.length === 1 ? 'cluster moves' : 'clusters move')}:{' '}
        {moved.map((c) => c.name).join(', ')}
        <PlaneMoves b={b} from={moved.map((c) => c.revision)} to={revision} />
        {pinned > 0 && (
          <div>
            {pinned} {t(pinned === 1 ? 'pinned cluster stays' : 'pinned clusters stay')}.
          </div>
        )}
      </div>
      <Breaks breaks={breaks} anyway={anyway} onChange={setAnyway} />
    </Dialog>
  );
};

// StartRollout moves a blueprint's clusters to one of its versions.
export const StartRollout = connect()(Start) as unknown as (props: {
  b: Blueprint;
  onClose: () => void;
}) => JSX.Element;
