import { Button, Select } from '@alifd/next';
import React, { useState } from 'react';

import Empty from '../../components/Empty';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { matching } from './fold';
import { OperationList } from './list';
import { isOver, state } from './model';
import type { ListedOperations, Operation } from './types';

const everyStatus = 'All Statuses';
const everyEnvironment = 'All Environments';
const statuses = [everyStatus, 'Needs You', 'Not Finished', 'Failed', 'Succeeded', 'Cancelled'];

const named = (value: string) => ({ value, label: i18n.t(value) });

// needsYou is whether o is held for something the signed-in person may do.
export const needsYou = (o: Operation) =>
  o.status.phase === 'Suspended' && (o.may.includes('approve') || o.may.includes('resume'));

// matches is whether o is one the status and environment filters ask for.
export const matches = (o: Operation, status: string, env: string) => {
  if (env !== everyEnvironment && o.env !== env) {
    return false;
  }
  switch (status) {
    case everyStatus:
      return true;
    case 'Needs You':
      return needsYou(o);
    case 'Not Finished':
      return !isOver(o);
    default:
      return o.status.phase === status;
  }
};

// NeedsYou counts what waits for the signed-in person, by what it waits for.
export const NeedsYou = (props: { operations: Operation[]; onShow: () => void }) => {
  const waiting = props.operations.filter(needsYou);
  if (waiting.length === 0) {
    return null;
  }
  const by = new Map<string, number>();
  waiting.forEach((o) => by.set(state(o).label, (by.get(state(o).label) || 0) + 1));
  return (
    <div className="op-needs">
      <strong>
        {waiting.length} <Translation>{waiting.length === 1 ? 'needs you' : 'need you'}</Translation>
      </strong>
      {Array.from(by).map(([label, n]) => (
        <span key={label}>
          {n} <Translation>{label}</Translation>
        </span>
      ))}
      <Button text type="primary" onClick={props.onShow}>
        <Translation>Show</Translation>
      </Button>
    </div>
  );
};

// Listed is a list of Operations with its filters.
export const Listed = (props: {
  listed: ListedOperations;
  showApplication?: boolean;
  empty: string;
  action?: React.ReactNode;
}) => {
  const { operations, unreadable } = props.listed;
  const [status, setStatus] = useState(everyStatus);
  const [env, setEnv] = useState(everyEnvironment);
  const envs = [everyEnvironment, ...Array.from(new Set(operations.map((o) => o.env).filter(Boolean))).sort()];
  const shown = matching(operations, (o) => matches(o, status, env));
  return (
    <>
      {unreadable.length > 0 && (
        <div className="op-line tone-suspended">
          <Translation>Couldn&apos;t read the Operations in</Translation> {unreadable.join(', ')}.
        </div>
      )}
      {operations.length === 0 ? (
        <Empty
          message={
            <div className="op-empty">
              <Translation>{props.empty}</Translation>
              {props.action}
            </div>
          }
        />
      ) : (
        <>
          <NeedsYou operations={operations} onShow={() => setStatus('Needs You')} />
          <div className="app-tab-toolbar op-toolbar">
            <Select
              dataSource={statuses.map(named)}
              value={status}
              onChange={(v: string) => setStatus(v)}
              aria-label="Status"
            />
            <Select
              dataSource={envs.map(named)}
              value={env}
              onChange={(v: string) => setEnv(v)}
              aria-label="Environment"
            />
            {props.action && <div className="op-toolbar-end">{props.action}</div>}
          </div>
          {shown.length > 0 ? (
            <OperationList rows={shown} showApplication={props.showApplication} />
          ) : (
            <Empty message={<Translation>No Operations match</Translation>} />
          )}
        </>
      )}
    </>
  );
};
