import { Button, Loading, Select } from '@alifd/next';
import { connect } from 'dva';
import React, { useState } from 'react';

import { listApplicationOperations, listOperations } from '../../api/operation';
import Empty from '../../components/Empty';
import { ListTitle } from '../../components/ListTitle';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { usePolled } from '../../utils/polling';
import { useCapabilities } from '../../utils/useCapabilities';
import { OperationList } from './list';
import { going, isOver, state } from './model';
import { OutOfDate, Unavailable, Unread } from './state';
import type { ListedOperations, Operation } from './types';
import './index.less';

export { OperationDetail } from './detail';

const refreshEvery = 10 * 1000;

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
export const Listed = (props: { listed: ListedOperations; showApplication?: boolean; empty: string }) => {
  const { operations, unreadable } = props.listed;
  const [status, setStatus] = useState(everyStatus);
  const [env, setEnv] = useState(everyEnvironment);
  const envs = [everyEnvironment, ...Array.from(new Set(operations.map((o) => o.env))).sort()];
  const shown = operations.filter((o) => matches(o, status, env));
  return (
    <>
      {unreadable.length > 0 && (
        <div className="op-line tone-suspended">
          <Translation>Couldn&apos;t read the Operations in</Translation> {unreadable.join(', ')}.
        </div>
      )}
      {operations.length === 0 ? (
        <Empty message={<Translation>{props.empty}</Translation>} />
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
          </div>
          {shown.length > 0 ? (
            <OperationList operations={shown} showApplication={props.showApplication} />
          ) : (
            <Empty message={<Translation>No Operations match</Translation>} />
          )}
        </>
      )}
    </>
  );
};

const Polled = (props: {
  of?: string;
  load: () => Promise<ListedOperations>;
  showApplication?: boolean;
  empty: string;
}) => {
  const { operations } = useCapabilities();
  const { data, failure, reload } = usePolled(operations ? props.of : undefined, {
    load: props.load,
    every: refreshEvery,
    going: (l) => l.operations.some(going),
  });
  if (operations === false) {
    return <Unavailable />;
  }
  if (!data) {
    return failure ? <Unread failure={failure} onRetry={reload} /> : <Loading visible className="op-loading" />;
  }
  return (
    <>
      <OutOfDate failure={failure} />
      <Listed listed={data} showApplication={props.showApplication} empty={props.empty} />
    </>
  );
};

// ApplicationOperations is an application's Operations tab.
export const ApplicationOperations = (props: { match: { params: { appName: string } } }) => {
  const { appName } = props.match.params;
  return (
    <Polled
      key={appName}
      of={appName}
      load={() => listApplicationOperations(appName)}
      empty="Nothing has been run on this application yet"
    />
  );
};

const AllOperationsView = (props: { currentProject?: { current: string; resolved: boolean } }) => {
  const project = props.currentProject?.resolved ? props.currentProject.current : undefined;
  return (
    <div>
      <ListTitle title="Operations" subTitle="What has been run on your applications, and what is waiting" />
      <Polled
        key={project}
        of={project}
        load={() => listOperations(project)}
        showApplication
        empty={project ? 'Nothing has been run in this project yet' : 'Nothing has been run yet'}
      />
    </div>
  );
};

// AllOperations lists the Operations of the project picked in the top bar, or of every project.
export const AllOperations = connect((store: any) => ({ currentProject: store.currentProject }))(AllOperationsView);
