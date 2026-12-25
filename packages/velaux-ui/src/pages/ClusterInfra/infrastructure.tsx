import { Button } from '@alifd/next';
import { Link } from 'dva/router';
import React, { useState } from 'react';

import { listShared } from '../../api/clusterInfra';
import Empty from '../../components/Empty';
import { ListTitle } from '../../components/ListTitle';
import { Translation } from '../../components/Translation';
import { ago } from '../Operations/model';
import { ClusterTabs, OnBlueprint } from './clusters';
import { clusterState, rolloutLink, sharedLink, versionOf } from './model';
import { asPerson, Deleting, may } from './setup';
import type { Person } from './setup';
import { Badge, Loaded, t, Tag } from './shared';
import { NewShared } from './shared-editor';
import type { FleetCluster } from './types';

const Row = ({ c }: { c: FleetCluster }) => {
  const { health, rollout } = c.status;
  const by = c.shared?.requiredBy || [];
  return (
    <div className="row-list-row" data-shared={c.metadata.name}>
      <div className="row-list-main">
        <span className="ci-stack">
          <Link className="row-list-title" to={sharedLink(c.metadata.name, c.metadata.namespace)}>
            {c.metadata.name}
          </Link>
          <span className="row-list-type">{c.metadata.labels?.region}</span>
        </span>
        <span>
          <Badge state={clusterState(c)} title={health?.message} />
          <Deleting of={c.metadata} />
        </span>
        <OnBlueprint c={c} />
        <span>
          {health?.planesTotal ? (
            `${health.planesHealthy || 0} ${t('of')} ${health.planesTotal}`
          ) : (
            <span className="row-list-muted">-</span>
          )}
        </span>
        <span>
          {c.rolling && rollout ? (
            <Link to={rolloutLink(rollout.name, c.metadata.namespace)}>
              {rollout.putBack ? t('Rolled Back') : `${t('To')} ${versionOf(rollout.to)}`}
            </Link>
          ) : (
            <span className="row-list-muted">-</span>
          )}
        </span>
        <span className="op-chips">
          {by.map((x) => (
            <Tag key={`${x.kind || ''}/${x.cluster}/${x.version || ''}`}>
              {x.kind === 'ClusterPool' ? `${t('Pool')} ${x.cluster}` : x.cluster}
            </Tag>
          ))}
          {!by.length && <span className="row-list-muted">-</span>}
        </span>
        <span className="row-list-muted">{ago(c.metadata.creationTimestamp)}</span>
      </div>
    </div>
  );
};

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
          <div className="row-list-head">
            {['Name', 'Status', 'Blueprint', 'Planes Healthy', 'Rollout', 'Required By', 'Created'].map((h) => (
              <span key={h}>
                <Translation>{h}</Translation>
              </span>
            ))}
          </div>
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

// SharedInfrastructureList is the infrastructure that clusters share, with what requires each.
export const SharedInfrastructureList = () => (
  <Loaded of="shared" load={listShared}>
    {({ sharedInfrastructure: all }) => <SharedList all={all} />}
  </Loaded>
);
