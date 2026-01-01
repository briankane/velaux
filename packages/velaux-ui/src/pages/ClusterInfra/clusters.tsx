import { Input, Select } from '@alifd/next';
import { Link } from 'dva/router';
import React, { useState } from 'react';

import { listFleet } from '../../api/clusterInfra';
import kubernetesSvg from '../../assets/kubernetes.svg';
import Empty from '../../components/Empty';
import { PageTab, PageTabs } from '../../components/PageTabs';
import { Translation } from '../../components/Translation';
import { ago } from '../Operations/model';
import { BlueprintActions } from './blueprint';
import {
  assigned,
  blueprintLink,
  clusterLink,
  clusterState,
  heldState,
  poolLink,
  revisionOn,
  rolloutLink,
  unmet,
  versionOf,
} from './model';
import { Badge, Loaded, t, Tag } from './shared';
import type { FleetCluster } from './types';

export const ClusterTabs = (props: { active: 'clusters' | 'pools' | 'shared' | 'graph' }) => (
  <PageTabs>
    <PageTab label="Clusters" to="/clusters" active={props.active === 'clusters'} />
    <PageTab label="Pools" to="/cluster-pools" active={props.active === 'pools'} />
    <PageTab label="Shared Infrastructure" to="/shared-infrastructure" active={props.active === 'shared'} />
    <PageTab label="Cluster Graph" to="/cluster-graph" active={props.active === 'graph'} />
  </PageTabs>
);

// OnBlueprint is the blueprint a cluster is on: which revision, and what is unusual about it. rollout is whether to link the
// rollout that is moving it.
export const OnBlueprint = ({ c, rollout }: { c: FleetCluster; rollout?: boolean }) => {
  const ref = c.spec.blueprintRef;
  if (!ref) {
    return <span className="row-list-muted">-</span>;
  }
  const at = revisionOn(c);
  const to = assigned(c);
  const behind = c.newest && to !== c.newest;
  const moving = c.status.rollout;
  return (
    <span className="ci-stack">
      <Link to={blueprintLink(ref.name, c.metadata.namespace)}>{ref.name}</Link>
      <span className="row-list-type">
        {versionOf(at) || <Translation>Not Assigned</Translation>}
        {ref.revision && <Tag>{t('Pinned')}</Tag>}
        {to && to !== at && !c.rolling && <Tag>{`${t('To')} ${versionOf(to)}`}</Tag>}
        {behind && !ref.revision && !c.rolling && (
          <Tag title={`${t('Latest')}: ${versionOf(c.newest)}`}>{t('Outdated')}</Tag>
        )}
      </span>
      {rollout && c.rolling && moving && (
        <Link className="ci-rolling" to={rolloutLink(moving.name, c.metadata.namespace)}>
          {moving.putBack
            ? t('Rolled Back')
            : moving.to === at
            ? t('Updating')
            : `${t('Updating to')} ${versionOf(moving.to)}`}
        </Link>
      )}
    </span>
  );
};

const Row = ({ c, reload }: { c: FleetCluster; reload: () => void }) => {
  const { clusterInfo: info, health } = c.status;
  const s = clusterState(c);
  const held = heldState(c);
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
            {c.pool && (
              <span className="row-list-type">
                {t('Pool')}: <Link to={poolLink(c.pool.name, c.pool.namespace)}>{c.pool.name}</Link>
              </span>
            )}
            <span className="row-list-type">{[info?.platform, info?.region].filter(Boolean).join(' · ')}</span>
          </span>
        </span>
        <span className="ci-stack">
          <span>
            <Badge state={s} title={health?.message} />
            {held && <Badge state={held} title={c.upgrade?.reason} />}
            {unmet(c).length > 0 && <Tag title={unmet(c)[0].message}>{`${t('Needs')} ${unmet(c)[0].blueprint}`}</Tag>}
          </span>
        </span>
        <OnBlueprint c={c} rollout />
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
                c.status.connection !== 'Connected' ? `${t('Last updated')} ${ago(c.status.lastProbeTime)}` : undefined
              }
            >
              {health.planesHealthy || 0} <Translation>of</Translation> {health.planesTotal}
            </span>
          ) : (
            <span className="row-list-muted">-</span>
          )}
        </span>
        <span>{info?.kubernetesVersion || <span className="row-list-muted">-</span>}</span>
        <span className="row-list-muted">{ago(c.metadata.creationTimestamp)}</span>
        <span className="row-list-actions">{!c.unmanaged && <BlueprintActions c={c} onSaved={reload} small />}</span>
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
      {({ clusters }, reload) => {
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
                  { value: every, label: t('All Statuses') },
                  ...states.map((x) => ({ value: x, label: t(x) })),
                ]}
                onChange={(v: string) => setStatus(v)}
                aria-label="Status"
              />
              <Select
                value={blueprint}
                dataSource={[
                  { value: every, label: t('All Blueprints') },
                  ...names.map((x) => ({ value: x, label: x })),
                ]}
                onChange={(v: string) => setBlueprint(v)}
                aria-label="Blueprint"
              />
            </div>
            {shown.length ? (
              <div className="row-list ci-clusters">
                <div className="row-list-head">
                  {['Cluster', 'Status', 'Blueprint', 'Planes Healthy', 'Kubernetes', 'Joined'].map((h) => (
                    <span key={h}>
                      <Translation>{h}</Translation>
                    </span>
                  ))}
                  <span />
                </div>
                {shown.map((c) => (
                  <Row key={c.metadata.name} c={c} reload={reload} />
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
