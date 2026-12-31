import { Link } from 'dva/router';
import React from 'react';

import { Translation } from '../../components/Translation';
import { operationLink } from './model';

import './index.less';

type Condition = { type: string; status: string; message?: string };

// Pause is what an Operation has an application leave as it is: one component, or all of it where none is named.
export interface Pause {
  component?: string;
  // clusters are where, or none where it is everywhere.
  clusters: string[];
  operation: string;
}

const said = /^(?:component (\S+)|the Application)(?: in (.+))? is left as it is until Operation (\S+) is over$/;

const messageIn = (conditions?: Condition[]) =>
  conditions?.find((c) => c.type === 'TargetReconciliationSuspended' && c.status === 'True')?.message || '';

// pausesOf are what an application's conditions say is left as it is.
export const pausesOf = (conditions?: Condition[]): Pause[] =>
  messageIn(conditions)
    .split('; ')
    .map((one) => said.exec(one))
    .filter((m): m is RegExpExecArray => !!m)
    .map(([, component, clusters, operation]) => ({
      ...(component ? { component } : {}),
      clusters: clusters ? clusters.split(', ') : [],
      operation,
    }));

// Paused says what of an application is left as it is, and by which Operations.
export const Paused = (props: { appName: string; env: string; conditions?: Condition[] }) => {
  const { appName, env, conditions } = props;
  const message = messageIn(conditions);
  if (!message) {
    return null;
  }
  const pauses = pausesOf(conditions);
  return (
    <div className="op-paused op-notice tone-suspended">
      <strong>
        <Translation>Paused for an Operation</Translation>
      </strong>
      {pauses.length === 0 && <div>{message}</div>}
      {pauses.map((p) => (
        <div key={`${p.operation}/${p.component || ''}`}>
          {p.component || <Translation>The whole application</Translation>}
          {p.clusters.length > 0 && (
            <>
              {' '}
              <Translation>in</Translation> {p.clusters.join(', ')}
            </>
          )}{' '}
          <Translation>is left as it is until this Operation is over:</Translation>{' '}
          <Link to={operationLink({ appName, env }, p.operation)}>{p.operation}</Link>
        </div>
      ))}
      <div className="op-paused-more">
        <Translation>
          Changes made by hand aren&apos;t undone there meanwhile. A deployment still goes ahead.
        </Translation>
      </div>
    </div>
  );
};
