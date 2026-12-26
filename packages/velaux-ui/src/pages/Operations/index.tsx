import { Button, Loading } from '@alifd/next';
import { connect } from 'dva';
import React, { useState } from 'react';

import { listApplicationOperations, listOperations } from '../../api/operation';
import { ListTitle } from '../../components/ListTitle';
import { Translation } from '../../components/Translation';
import { usePolled } from '../../utils/polling';
import { useCapabilities } from '../../utils/useCapabilities';
import { RunOperation } from './drawer';
import { Listed } from './listed';
import { going } from './model';
import { useOffers } from './run';
import { lost, OutOfDate, Unavailable, Unread } from './state';
import type { ListedOperations } from './types';
import './index.less';

export { OperationDetail } from './detail';

const refreshEvery = 10 * 1000;

const Polled = (props: {
  of?: string;
  load: () => Promise<ListedOperations>;
  showApplication?: boolean;
  empty: string;
  action?: React.ReactNode;
}) => {
  const { operations } = useCapabilities();
  const { data, failure, reload } = usePolled(operations ? props.of : undefined, {
    load: props.load,
    every: refreshEvery,
    going: (l) => l.operations.some(going),
    gone: lost,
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
      <Listed listed={data} showApplication={props.showApplication} empty={props.empty} action={props.action} />
    </>
  );
};

// ApplicationOperations is an application's Operations tab.
export const ApplicationOperations = (props: { match: { params: { appName: string } } }) => {
  const { appName } = props.match.params;
  const listed = useOffers(appName);
  const [running, setRunning] = useState(false);
  return (
    <>
      <Polled
        key={appName}
        of={appName}
        load={() => listApplicationOperations(appName)}
        empty="Nothing has been run on this application yet"
        action={
          listed.offers.length > 0 && (
            <Button type="primary" onClick={() => setRunning(true)}>
              <Translation>Run Operation</Translation>
            </Button>
          )
        }
      />
      {running && <RunOperation appName={appName} listed={listed} onClose={() => setRunning(false)} />}
    </>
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
