import { Button } from '@alifd/next';
import { Link } from 'dva/router';
import React, { useState } from 'react';

import { listShared } from '../../api/clusterInfra';
import Empty from '../../components/Empty';
import { ListTitle } from '../../components/ListTitle';
import { Translation } from '../../components/Translation';
import { ago } from '../Operations/model';
import { ClusterTabs } from './clusters';
import { clusterState, sharedLink } from './model';
import { asPerson, Deleting, may } from './setup';
import type { Person } from './setup';
import { Badge, Heads, Loaded } from './shared';
import { NewShared, outputTexts, UsedBy } from './shared-editor';
import type { FleetCluster } from './types';

const Row = ({ c }: { c: FleetCluster }) => (
  <div className="row-list-row" data-shared={c.metadata.name}>
    <div className="row-list-main">
      <Link className="row-list-title" to={sharedLink(c.metadata.name, c.metadata.namespace)}>
        {c.metadata.name}
      </Link>
      <span>
        <Badge state={clusterState(c)} title={c.status.health?.message} />
        <Deleting of={c.metadata} />
      </span>
      <span className="row-list-code">{outputTexts(c).join(', ') || '-'}</span>
      <UsedBy by={c.shared?.usedBy || []} />
      <span className="row-list-muted">{ago(c.metadata.creationTimestamp)}</span>
    </div>
  </div>
);

const SharedList = asPerson(({ all, userInfo }: { all: FleetCluster[] } & Person) => {
  const [adding, setAdding] = useState(false);
  return (
    <>
      <ListTitle
        title="Clusters"
        extButtons={[
          may('create', userInfo) && (
            <Button key="new" type="primary" onClick={() => setAdding(true)}>
              <Translation>New Shared Infrastructure</Translation>
            </Button>
          ),
        ]}
      />
      <ClusterTabs active="shared" />
      {adding && <NewShared all={all} onClose={() => setAdding(false)} />}
      {all.length ? (
        <div className="row-list ci-shared">
          <Heads of={['Name', 'Status', 'Outputs', 'Used By', 'Created']} />
          {all.map((c) => (
            <Row key={`${c.metadata.namespace}/${c.metadata.name}`} c={c} />
          ))}
        </div>
      ) : (
        <Empty message={<Translation>No shared infrastructure yet</Translation>} />
      )}
    </>
  );
});

// SharedInfrastructureList is the infrastructure that clusters share, with what uses each.
export const SharedInfrastructureList = () => (
  <Loaded of="shared" load={listShared}>
    {({ sharedInfrastructure: all }) => <SharedList all={all} />}
  </Loaded>
);
