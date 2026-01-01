import { Button, Loading } from '@alifd/next';
import { connect } from 'dva';
import React, { useState } from 'react';

import type { Placed } from '../../api/clusterInfra';
import { listApplicationOperations, listOperations, listPlacedOperations } from '../../api/operation';
import { ListTitle } from '../../components/ListTitle';
import { Translation } from '../../components/Translation';
import { usePolled } from '../../utils/polling';
import { useCapabilities } from '../../utils/useCapabilities';
import { RunOperation } from './drawer';
import { Listed } from './listed';
import { going } from './model';
import { keyOf } from './place';
import { useOffers } from './run';
import { lost, OutOfDate, Unavailable, Unread } from './state';
import type { ListedOperations } from './types';
import './index.less';

export { OperationDetail, PlacedOperation } from './detail';

const refreshEvery = 10 * 1000;

const Polled = (props: {
  of?: string;
  load: () => Promise<ListedOperations>;
  showApplication?: boolean;
  on?: Placed;
  empty: string;
  hint?: string;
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
      <Listed
        listed={data}
        on={props.on}
        showApplication={props.showApplication}
        empty={props.empty}
        hint={props.hint}
        action={props.action}
      />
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
      {running && <RunOperation on={appName} listed={listed} onClose={() => setRunning(false)} />}
    </>
  );
};

const nothingRun = {
  clusters: 'Nothing has been run on this cluster yet',
  pools: 'Nothing has been run on this pool yet',
  shared: 'Its triggers have not run anything yet',
};

const nothingOffered = {
  clusters: 'Operation Templates whose clusterSelector matches this cluster can be run here',
  pools: "Operation Templates whose clusterSelector matches this pool's clusters can be run here",
};

// PlacedOperations are the Operations run on a cluster, on a pool or on shared infrastructure. mayRun is whether VelaUX's
// roles let the person run them there.
export const PlacedOperations = ({ on, mayRun }: { on: Placed; mayRun: boolean }) => {
  const listed = useOffers(mayRun && on.of !== 'shared' ? on : undefined);
  const [running, setRunning] = useState(false);
  return (
    <>
      <Polled
        of={keyOf(on)}
        load={() => listPlacedOperations(on)}
        on={on}
        empty={nothingRun[on.of]}
        hint={on.of !== 'shared' && listed.known && listed.offers.length === 0 ? nothingOffered[on.of] : undefined}
        action={
          listed.offers.length > 0 && (
            <Button type="primary" onClick={() => setRunning(true)}>
              <Translation>Run Operation</Translation>
            </Button>
          )
        }
      />
      {running && <RunOperation on={on} listed={listed} onClose={() => setRunning(false)} />}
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
