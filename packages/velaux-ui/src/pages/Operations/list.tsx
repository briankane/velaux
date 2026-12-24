import { Link } from 'dva/router';
import React from 'react';

import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import { ago, environmentOf, operationLink, person, state, took, workflowState } from './model';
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
      <span>{t.name}</span>
      <span className="row-list-type">
        <Translation>{t.kind}</Translation>
      </span>
    </span>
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

// OperationList lists Operations in the order given.
export const OperationList = (props: { operations: Operation[]; showApplication?: boolean }) => (
  <div className={`row-list operation-list ${props.showApplication ? 'with-app' : ''}`}>
    <div className="row-list-head">
      {[
        'Operation',
        ...(props.showApplication ? ['Application'] : []),
        'Target',
        'Environment',
        'Clusters',
        'Status',
        'Created',
        'By',
      ].map((h) => (
        <span key={h}>
          <Translation>{h}</Translation>
        </span>
      ))}
    </div>
    {props.operations.map((op) => {
      const s = state(op);
      const t = op.spec.target;
      return (
        <div key={`${op.metadata.namespace}/${op.metadata.name}`} className="row-list-row" data-op={op.metadata.name}>
          <div className="row-list-main">
            <span className="row-list-name">
              <span>
                <Link className="row-list-title" to={operationLink(op, op.metadata.name)}>
                  {op.spec.template}
                </Link>
                <span className="row-list-type op-name" title={op.metadata.name}>
                  {op.metadata.name}
                </span>
              </span>
            </span>
            {props.showApplication && <span>{op.appName || t?.application || t?.name || '-'}</span>}
            <TargetName op={op} />
            <span title={op.sharedNamespace ? 'Several environments share its namespace' : undefined}>
              {environmentOf(op)}
            </span>
            <ClusterChips op={op} />
            <span>
              <StatusBadge tone={s.tone} label={s.label} title={op.status.message} />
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
            <span>{person(op.spec.invoker?.user)}</span>
          </div>
        </div>
      );
    })}
  </div>
);
