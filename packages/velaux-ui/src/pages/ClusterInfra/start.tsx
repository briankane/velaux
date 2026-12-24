import { Dialog, Form, Message, Select } from '@alifd/next';
import { routerRedux } from 'dva/router';
import React, { useEffect, useState } from 'react';

import { listStrategies, startRollout } from '../../api/clusterInfra';
import { locale } from '../../utils/locale';
import { connect } from 'dva';
import { namespaceOf, rolloutLink } from './model';
import { t } from './shared';
import type { Blueprint } from './types';

type Strategy = { name: string; description?: string; steps: string[] };

const Start = (props: { b: Blueprint; onClose: () => void; dispatch?: (a: any) => void }) => {
  const { b, onClose, dispatch } = props;
  const [revision, setRevision] = useState(b.latest);
  const [strategies, setStrategies] = useState<Strategy[]>([]);
  const [strategy, setStrategy] = useState('');
  const [starting, setStarting] = useState(false);
  useEffect(() => {
    listStrategies().then((r) => setStrategies(r?.strategies || []));
  }, []);
  const moved = b.clusters.filter((c) => !c.pinned && c.revision !== revision);
  const pinned = b.clusters.filter((c) => c.pinned).length;
  const plan = strategies.find((s) => s.name === strategy);
  const start = () => {
    setStarting(true);
    startRollout({
      blueprint: b.metadata.name,
      namespace: b.metadata.namespace,
      revision,
      strategy: strategy || undefined,
    })
      .then((r: any) => {
        onClose();
        r?.name && dispatch?.(routerRedux.push(rolloutLink(r.name, namespaceOf(b.metadata))));
      })
      .catch((e: any) => Message.error(e?.Message || t('The hub refused the rollout')))
      .finally(() => setStarting(false));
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
      okProps={{ children: t('Start Rollout'), loading: starting, disabled: !moved.length }}
    >
      <Form labelAlign="top" className="ci-dialog">
        <Form.Item label={t('Version')}>
          <Select
            value={revision}
            style={{ width: '100%' }}
            dataSource={b.revisions.map((r) => ({
              value: r.name,
              label: r.name === b.latest ? `${r.version} (${t('Newest')})` : r.version,
            }))}
            onChange={(v: string) => setRevision(v)}
          />
        </Form.Item>
        <Form.Item label={t('Strategy')}>
          <Select
            value={strategy}
            style={{ width: '100%' }}
            dataSource={[
              { value: '', label: t('All at Once') },
              ...strategies.map((s) => ({ value: s.name, label: s.name })),
            ]}
            onChange={(v: string) => setStrategy(v)}
            aria-label="Strategy"
          />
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
            <li key={s}>{s}</li>
          ))}
        </ol>
      )}
      <div className="op-notice tone-progressing">
        <strong>{moved.length}</strong> {t(moved.length === 1 ? 'cluster moves' : 'clusters move')}:{' '}
        {moved.map((c) => c.name).join(', ')}
        {pinned > 0 && (
          <div>
            {pinned} {t(pinned === 1 ? 'pinned cluster stays' : 'pinned clusters stay')}.
          </div>
        )}
      </div>
    </Dialog>
  );
};

// StartRollout moves a blueprint's clusters to one of its versions.
export const StartRollout = connect()(Start) as unknown as (props: {
  b: Blueprint;
  onClose: () => void;
}) => JSX.Element;
