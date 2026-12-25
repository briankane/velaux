import { Link } from 'dva/router';
import React from 'react';

import { getHistory } from '../../api/clusterInfra';
import { Translation } from '../../components/Translation';
import { person, when } from '../Operations/model';
import { isOver, namespaceOf, placed, planeChanges, rolloutClusterState, rolloutLink, versionOf } from './model';
import { Moves } from './planes';
import { Badge, Loaded, t } from './shared';
import type { FleetCluster, History, HistoryEntry } from './types';

const Entry = ({ e, h, namespace }: { e: HistoryEntry; h: History; namespace: string }) => {
  const { rollout } = e;
  const known = e.from && h.revisions[e.from] && h.revisions[e.to];
  const changes = known
    ? planeChanges(h.revisions[e.from!], h.revisions[e.to]).filter((x) => x.kind !== 'same')
    : undefined;
  const error = e.putBack || e.status === 'Failed' ? e.message : undefined;
  return (
    <div className="row-list-row" data-rollout={rollout.name}>
      <div className="row-list-main">
        <span className="row-list-muted">{when(e.movedAt || rollout.startTime)}</span>
        <span>{e.from ? `${versionOf(e.from)} → ${versionOf(e.to)}` : versionOf(e.to)}</span>
        <span>
          <Badge state={rolloutClusterState(e, isOver({ status: rollout }))} />
        </span>
        <span className="ci-stack">
          {!!changes?.length && <Moves changes={changes} />}
          {error && <span className="op-error">{error}</span>}
          {!changes?.length && !error && <span className="row-list-muted">-</span>}
        </span>
        <Link to={rolloutLink(rollout.name, namespace)}>{rollout.name}</Link>
        <span>{person(rollout.by)}</span>
      </div>
    </div>
  );
};

// HistoryOf is the rollouts that had a cluster, or shared infrastructure, and what each did to it.
export const HistoryOf = ({ c }: { c: FleetCluster }) => (
  <Loaded of={`${c.metadata.name}/history`} load={() => getHistory(placed(c))}>
    {(h) =>
      h.entries.length ? (
        <div className="row-list ci-history">
          <div className="row-list-head">
            {['Date', 'Version', 'Status', 'Plane Changes', 'Rollout', 'Started By'].map((x) => (
              <span key={x}>
                <Translation>{x}</Translation>
              </span>
            ))}
          </div>
          {h.entries.map((e) => (
            <Entry key={e.rollout.name} e={e} h={h} namespace={namespaceOf(c.metadata)} />
          ))}
        </div>
      ) : (
        <div className="ci-none">{t('No rollouts yet')}</div>
      )
    }
  </Loaded>
);
