import { Link } from 'dva/router';
import React, { useState } from 'react';
import { AiOutlineDown, AiOutlineRight } from 'react-icons/ai';

import type { Placed } from '../../api/clusterInfra';
import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { inside, keyOf, rowsOf } from './fold';
import type { Folded, Inside } from './fold';
import {
  ago,
  asker,
  environmentOf,
  inNoEnvironment,
  operationLink,
  points,
  skippedLabel,
  state,
  targetName,
  took,
  workflowState,
} from './model';
import { triggerOf } from './place';
import type { StartedBy as By } from './place';
import type { Operation } from './types';
import './index.less';

export const TargetName = (props: { op: Operation }) => {
  const t = props.op.spec.target;
  if (!t) {
    return (
      <span className="row-list-muted">
        <Translation>No target</Translation>
      </span>
    );
  }
  return (
    <span className="op-target">
      <span>{targetName(props.op)}</span>
      <span className="row-list-type">
        <Translation>{t.kind}</Translation>
      </span>
    </span>
  );
};

// TriggerLink is a trigger's name, linked to the triggers of what its plane is on.
export const TriggerLink = ({ by }: { by: By }) => <Link to={`${by.place}/triggers`}>{by.name}</Link>;

// StartedBy is the person, the trigger or the pool that started an Operation on clusters.
const StartedBy = ({ op }: { op: Operation }) => {
  const by = triggerOf(op);
  const { pool } = op.spec;
  if (pool) {
    return (
      <span className="op-target">
        <span>{pool.name}</span>
        <span className="row-list-type">
          {i18n.t('Pool')}, {i18n.t(points[pool.when])}
        </span>
      </span>
    );
  }
  return by ? (
    <span className="op-target">
      <span>
        <TriggerLink by={by} />
      </span>
      <span className="row-list-type">{i18n.t('Trigger, {{plane}} plane', { plane: by.plane })}</span>
    </span>
  ) : (
    <span>{asker(op.spec.invoker)}</span>
  );
};

// ClusterChips are the clusters an Operation runs in, each with how it stands there.
export const ClusterChips = ({ op }: { op: Operation }) => (
  <span className="op-chips">
    {op.spec.clusters.map((c) => {
      const w = op.status.workflows?.find((x) => x.cluster === c);
      const s = w && workflowState(op, w);
      return (
        <span key={c} className={`component-env tone-${s?.tone || 'neutral'}`} title={s?.label}>
          <span className="status-dot" />
          {c}
        </span>
      );
    })}
  </span>
);

// insideOf says how many runs are under a row, and how many are in the worst state.
const insideOf = ({ count, worst, label }: Inside) => {
  const most = worst < count ? `${worst} ` : count > 1 ? `${i18n.t('all')} ` : '';
  return `${count} ${i18n.t(count === 1 ? 'run inside' : 'runs inside')}, ${most}${i18n.t(label)}`;
};

// OperationList lists Operations in the order given, those another one started folded under it.
export const OperationList = (props: { rows: Folded[]; showApplication?: boolean; on?: Placed }) => {
  const { on } = props;
  const [open, setOpen] = useState<Set<string>>(new Set());
  const toggle = (key: string) => {
    const next = new Set(open);
    if (!next.delete(key)) {
      next.add(key);
    }
    setOpen(next);
  };
  return (
    <div className={`row-list operation-list ${props.showApplication ? 'with-app' : ''} ${on ? `on-${on.of}` : ''}`}>
      <div className="row-list-head">
        <span />
        {[
          'Operation',
          ...(on
            ? ['Started By', ...(on.of === 'pools' ? ['Clusters'] : []), 'Status', 'Created']
            : [
                ...(props.showApplication ? ['Application'] : []),
                'Target',
                'Environment',
                'Clusters',
                'Status',
                'Created',
                'By',
              ]),
        ].map((h) => (
          <span key={h}>
            <Translation>{h}</Translation>
          </span>
        ))}
      </div>
      {rowsOf(props.rows, open).map((row) => {
        const { op, depth } = row;
        const key = keyOf(op);
        const all = inside(row);
        const s = state(op);
        const t = op.spec.target;
        return (
          <div key={key} className={`row-list-row ${depth ? 'op-under' : ''}`} data-op={op.metadata.name}>
            <div className="row-list-main">
              {all ? (
                <button
                  type="button"
                  className="row-list-chevron op-fold"
                  onClick={() => toggle(key)}
                  aria-expanded={open.has(key)}
                  aria-label={i18n.t('Runs Inside')}
                >
                  {open.has(key) ? <AiOutlineDown /> : <AiOutlineRight />}
                </button>
              ) : (
                <span />
              )}
              <span className="row-list-name" style={{ paddingLeft: depth * 20 }}>
                <span>
                  <Link className="row-list-title" to={operationLink(op, op.metadata.name)}>
                    {op.spec.template}
                  </Link>
                  <span className="row-list-type op-name" title={op.metadata.name}>
                    {op.metadata.name}
                  </span>
                  {all && (
                    <span className={`op-inside tone-${all.tone}`}>
                      <span className="status-dot" />
                      {insideOf(all)}
                    </span>
                  )}
                </span>
              </span>
              {on && <StartedBy op={op} />}
              {props.showApplication && (
                <span>{op.appName || t?.application || (inNoEnvironment(op) ? '-' : t?.name) || '-'}</span>
              )}
              {!on && (
                <>
                  <TargetName op={op} />
                  <span title={op.sharedNamespace ? 'Several environments share its namespace' : undefined}>
                    {environmentOf(op)}
                  </span>
                </>
              )}
              {(!on || on.of === 'pools') && <ClusterChips op={op} />}
              <span>
                <StatusBadge tone={s.tone} label={s.label} title={op.status.message} />
                {op.status.skipped && (
                  <span className="row-list-type op-hook-skipped">
                    <Translation>{skippedLabel(op)}</Translation>
                  </span>
                )}
              </span>
              <span className="op-time">
                <span>{ago(op.metadata.creationTimestamp)}</span>
                <span className="row-list-type">
                  {op.status.completionTime && (
                    <>
                      <Translation>Took</Translation> {took(op.status.startTime, op.status.completionTime)}
                    </>
                  )}
                </span>
              </span>
              {!on && <span>{asker(op.spec.invoker)}</span>}
            </div>
          </div>
        );
      })}
    </div>
  );
};
