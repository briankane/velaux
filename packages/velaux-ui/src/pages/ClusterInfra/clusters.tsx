import { Input, Select } from '@alifd/next';
import { Link } from 'dva/router';
import React, { useState } from 'react';

import { listFleet } from '../../api/clusterInfra';
import kubernetesSvg from '../../assets/kubernetes.svg';
import Empty from '../../components/Empty';
import { PageTab, PageTabs } from '../../components/PageTabs';
import { Translation } from '../../components/Translation';
import { ago } from '../Operations/model';
import { clusterLink, clusterState, blueprintLink, rolloutLink, unmet, versionOf } from './model';
import { Badge, Loaded, t, Tag } from './shared';
import type { FleetCluster } from './types';

export const ClusterTabs = (props: { active: 'clusters' | 'pools' | 'graph' }) => (
  <PageTabs>
    <PageTab label="Clusters" to="/clusters" active={props.active === 'clusters'} />
    <PageTab label="Pools" to="/cluster-pools" active={props.active === 'pools'} />
    <PageTab label="Cluster Graph" to="/cluster-graph" active={props.active === 'graph'} />
  </PageTabs>
);

// OnBlueprint is the blueprint a cluster is on: which revision, and what is unusual about it.
export const OnBlueprint = ({ c }: { c: FleetCluster }) => {
  const ref = c.spec.blueprintRef;
  if (!ref) {
    return <span className="row-list-muted">-</span>;
  }
  const at = ref.revision || c.status.assignedBlueprint?.revision;
  const behind = c.newest && at !== c.newest;
  return (
    <span className="ci-stack">
      <Link to={blueprintLink(ref.name)}>{ref.name}</Link>
      <span className="row-list-type">
        {versionOf(at) || <Translation>Not assigned yet</Translation>}
        {ref.revision && <Tag title={t('Rollouts leave it where it is')}>{t('Pinned')}</Tag>}
        {behind && !ref.revision && !c.status.rollout && (
          <Tag title={`${t('Newest')}: ${versionOf(c.newest)}`}>{t('Behind')}</Tag>
        )}
      </span>
    </span>
  );
};

const Row = ({ c }: { c: FleetCluster }) => {
  const { clusterInfo: info, health, rollout } = c.status;
  const s = clusterState(c);
  const name = c.metadata.name;
  return (
    <div className="row-list-row" data-cluster={name}>
      <div className="row-list-main">
        <span className="row-list-name ci-plain">
          <img src={kubernetesSvg} />
          <span>
            {c.unmanaged ? (
              <span className="row-list-title">{c.alias || name}</span>
            ) : (
              <Link className="row-list-title" to={clusterLink(name)}>
                {c.alias || name}
              </Link>
            )}
            <span className="row-list-type">{[info?.platform, info?.region].filter(Boolean).join(' · ')}</span>
          </span>
        </span>
        <span className="ci-stack">
          <span>
            <Badge state={s} title={health?.message} />
            {unmet(c).length > 0 && <Tag title={unmet(c)[0].message}>{`${t('Needs')} ${unmet(c)[0].blueprint}`}</Tag>}
          </span>
        </span>
        <OnBlueprint c={c} />
        <span>
          {health?.planesTotal ? (
            <span
              className={
                c.status.connection !== 'Connected'
                  ? 'row-list-muted'
                  : health.planesHealthy === health.planesTotal
                  ? ''
                  : 'ci-short'
              }
              title={
                c.status.connection !== 'Connected' ? `${t('As last read')} ${ago(c.status.lastProbeTime)}` : undefined
              }
            >
              {health.planesHealthy || 0} <Translation>of</Translation> {health.planesTotal}
            </span>
          ) : (
            <span className="row-list-muted">-</span>
          )}
        </span>
        <span>
          {rollout ? (
            <Link to={rolloutLink(rollout.name)}>{`${t('To')} ${versionOf(rollout.to)}`}</Link>
          ) : (
            <span className="row-list-muted">-</span>
          )}
        </span>
        <span>{c.pool ? c.pool.name : <span className="row-list-muted">-</span>}</span>
        <span>{info?.kubernetesVersion || <span className="row-list-muted">-</span>}</span>
        <span className="row-list-muted">{ago(c.metadata.creationTimestamp)}</span>
      </div>
    </div>
  );
};

const every = '';

// FleetList is every cluster joined to the hub, with the blueprint each is on.
export const FleetList = () => {
  const [query, setQuery] = useState('');
  const [blueprint, setBlueprint] = useState(every);
  const [status, setStatus] = useState(every);
  return (
    <Loaded of="fleet" load={listFleet}>
      {({ clusters }) => {
        const names = Array.from(new Set(clusters.map((c) => c.spec.blueprintRef?.name).filter(Boolean))) as string[];
        const states = Array.from(new Set(clusters.map((c) => clusterState(c).label)));
        const shown = clusters.filter(
          (c) =>
            [c.metadata.name, c.alias, c.status.clusterInfo?.region].some((x) => (x || '').includes(query)) &&
            (!blueprint || c.spec.blueprintRef?.name === blueprint) &&
            (!status || clusterState(c).label === status)
        );
        return (
          <>
            <div className="app-tab-toolbar ci-toolbar">
              <Input hasClear placeholder={t('Search')} value={query} onChange={(v: string) => setQuery(v)} />
              <Select
                value={status}
                dataSource={[
                  { value: every, label: t('Every Status') },
                  ...states.map((x) => ({ value: x, label: t(x) })),
                ]}
                onChange={(v: string) => setStatus(v)}
                aria-label="Status"
              />
              <Select
                value={blueprint}
                dataSource={[
                  { value: every, label: t('Every Blueprint') },
                  ...names.map((x) => ({ value: x, label: x })),
                ]}
                onChange={(v: string) => setBlueprint(v)}
                aria-label="Blueprint"
              />
            </div>
            {shown.length ? (
              <div className="row-list ci-clusters">
                <div className="row-list-head">
                  {['Cluster', 'Status', 'Blueprint', 'Planes Healthy', 'Rollout', 'Pool', 'Kubernetes', 'Joined'].map(
                    (h) => (
                      <span key={h}>
                        <Translation>{h}</Translation>
                      </span>
                    )
                  )}
                </div>
                {shown.map((c) => (
                  <Row key={c.metadata.name} c={c} />
                ))}
              </div>
            ) : (
              <Empty message={<Translation>No clusters match</Translation>} />
            )}
          </>
        );
      }}
    </Loaded>
  );
};
