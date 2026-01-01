import { Link } from 'dva/router';
import React from 'react';

import { listClusterBlueprints, listFleet, listPools, listRollouts, listShared } from '../../api/clusterInfra';
import { ListTitle } from '../../components/ListTitle';
import { StatusBadge } from '../../components/StatusBadge';
import type { Tone } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import { ago } from '../Operations/model';
import { attention } from './attention';
import { Spread } from './blueprints';
import { blueprintLink, clusterState, isOver, rolloutLink, rolloutState, versionOf } from './model';
import { parentOf, targetsOf } from './nesting';
import { Progress } from './rollouts';
import { Badge, Loaded, Section, t } from './shared';
import type { Blueprint, FleetCluster, Pool, Rollout } from './types';

interface Everything {
  clusters: FleetCluster[];
  shared: FleetCluster[];
  pools: Pool[];
  blueprints: Blueprint[];
  rollouts: Rollout[];
}

const load = async (): Promise<Everything> => {
  const [{ clusters }, { sharedInfrastructure }, { pools }, { blueprints }, { rollouts }] = await Promise.all([
    listFleet(),
    listShared(),
    listPools(),
    listClusterBlueprints(),
    listRollouts(),
  ]);
  return { clusters, shared: sharedInfrastructure, pools, blueprints, rollouts };
};

const Heads = ({ of }: { of: string[] }) => (
  <div className="row-list-head">
    {of.map((h) => (
      <span key={h}>
        <Translation>{h}</Translation>
      </span>
    ))}
  </div>
);

// tally counts by state, the most common first.
const tally = (states: Array<{ tone: Tone; label: string }>) => {
  const by = new Map<string, { tone: Tone; label: string; n: number }>();
  states.forEach((s) => by.set(s.label, { ...s, n: (by.get(s.label)?.n || 0) + 1 }));
  return Array.from(by.values()).sort((a, b) => b.n - a.n);
};

const Count = (props: { label: string; to: string; n: number; states: Array<{ tone: Tone; label: string }> }) => (
  <Link className="ci-count" to={props.to}>
    <span className="ci-count-label">{t(props.label)}</span>
    <strong>{props.n}</strong>
    <span className="ci-count-states">
      {tally(props.states).map((s) => (
        <span key={s.label} className={`tone-${s.tone}`}>
          <span className="status-dot" />
          {s.n} {t(s.label)}
        </span>
      ))}
    </span>
  </Link>
);

const Shown = ({ all }: { all: Everything }) => {
  const { clusters, shared, pools, blueprints, rollouts } = all;
  const issues = attention(all);
  const going = rollouts.filter((r) => !isOver(r) && !parentOf(r));
  return (
    <>
      <div className="ci-counts">
        <Count label="Clusters" to="/clusters" n={clusters.length} states={clusters.map(clusterState)} />
        <Count
          label="Pools"
          to="/cluster-pools"
          n={pools.length}
          states={pools.map(({ status: s }) =>
            s.readyReplicas < s.desiredReplicas || s.replicas !== s.desiredReplicas
              ? { tone: 'progressing', label: 'Scaling' }
              : { tone: 'healthy', label: 'Ready' }
          )}
        />
        <Count
          label="Shared Infrastructure"
          to="/shared-infrastructure"
          n={shared.length}
          states={shared.map(clusterState)}
        />
        <Count
          label="Active Rollouts"
          to="/cluster-rollouts"
          n={going.length}
          states={going.map((r) => rolloutState(r.status.phase))}
        />
      </div>
      <Section title="Needs Attention">
        {issues.length ? (
          <div className="row-list ci-attention">
            <Heads of={['Status', 'Name', 'Type', 'Message']} />
            {issues.map((x) => (
              <div
                className="row-list-row"
                key={`${x.type}/${x.name}/${x.label}/${x.message || ''}`}
                data-issue={x.name}
              >
                <div className="row-list-main">
                  <span>
                    <StatusBadge tone={x.tone} label={t(x.label)} />
                  </span>
                  <Link className="row-list-title" to={x.to}>
                    {x.name}
                  </Link>
                  <span>{t(x.type)}</span>
                  <span className="row-list-type">{x.message}</span>
                </div>
              </div>
            ))}
          </div>
        ) : (
          <div className="ci-none">{t('Everything is healthy')}</div>
        )}
      </Section>
      <Section title="Active Rollouts">
        {going.length ? (
          <div className="row-list ci-active">
            <Heads of={['Rollout', 'Status', 'Blueprint', 'Clusters Updated', 'Started', 'Message']} />
            {going.map((r) => {
              const to = r.spec.targetBlueprint ? [r.spec.targetBlueprint] : targetsOf(r);
              return (
                <div className="row-list-row" key={r.metadata.name} data-rollout={r.metadata.name}>
                  <div className="row-list-main">
                    <Link className="row-list-title" to={rolloutLink(r.metadata.name, r.metadata.namespace)}>
                      {r.metadata.name}
                    </Link>
                    <span>
                      <Badge state={rolloutState(r.status.phase)} />
                    </span>
                    <span>{to.map((b) => `${b.name} ${versionOf(b.revision)}`.trim()).join(', ')}</span>
                    <Progress counts={r.status.counts} />
                    <span className="row-list-muted">{ago(r.status.startTime)}</span>
                    <span className="row-list-type">{r.status.message}</span>
                  </div>
                </div>
              );
            })}
          </div>
        ) : (
          <div className="ci-none">{t('No rollouts in progress')}</div>
        )}
      </Section>
      <Section title="Blueprint Versions">
        <div className="row-list ci-adoption">
          <Heads of={['Blueprint', 'Latest', 'Up to Date', 'Clusters by Version']} />
          {blueprints
            .filter((b) => b.clusters.length)
            .map((b) => (
              <div className="row-list-row" key={b.metadata.name} data-blueprint={b.metadata.name}>
                <div className="row-list-main">
                  <Link className="row-list-title" to={blueprintLink(b.metadata.name, b.metadata.namespace)}>
                    {b.metadata.name}
                  </Link>
                  <span>{versionOf(b.latest)}</span>
                  <span>
                    {b.clusters.filter((c) => c.revision === b.latest).length} {t('of')} {b.clusters.length}
                  </span>
                  <Spread b={b} />
                </div>
              </div>
            ))}
        </div>
      </Section>
    </>
  );
};

// ProvisioningOverview is everything the platform's clusters need somebody to look at, and how far new versions have got.
export const ProvisioningOverview = () => (
  <div>
    <ListTitle title="Provisioning" />
    <Loaded of="provisioning" load={load}>
      {(all) => <Shown all={all} />}
    </Loaded>
  </div>
);
