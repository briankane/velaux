import { Link } from 'dva/router';
import React, { useState } from 'react';

import { getFleetCluster } from '../../api/clusterInfra';
import { PageHeader } from '../../components/PageHeader';
import { PageTab, PageTabs } from '../../components/PageTabs';
import { PropertyList } from '../../components/RowList';
import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import { ago } from '../Operations/model';
import { BlueprintActions } from './blueprint';
import { OnBlueprint } from './clusters';
import { ClusterMapOf, ResourceMapOf } from './map';
import {
  blueprintLink,
  clusterLink,
  clusterState,
  inOrder,
  lost,
  planeTone,
  requirementState,
  rolloutLink,
  unmet,
  versionOf,
} from './model';
import { Badge, Fact, Loaded, PlaneGraph, Section, t, Tag } from './shared';
import type { ClusterPlaneStatus, FleetCluster } from './types';

const PlaneRow = (props: { p: ClusterPlaneStatus; after: string[]; selected: boolean }) => {
  const { p, after } = props;
  return (
    <div className={`row-list-row ${props.selected ? 'expanded' : ''}`} data-plane={p.name}>
      <div className="row-list-main">
        <span className="row-list-title">{p.name}</span>
        <span>{versionOf(p.revision)}</span>
        <span>
          <StatusBadge tone={planeTone[p.phase]} label={p.phase} />
        </span>
        <span>{after.join(', ') || <span className="row-list-muted">-</span>}</span>
        <span className={p.phase === 'Degraded' || p.phase === 'Failed' ? 'op-error' : 'row-list-type'}>
          {p.message}
        </span>
      </div>
      {props.selected && p.outputs && (
        <div className="row-list-detail ci-outputs">
          <div className="row-list-detail-title">
            <Translation>Outputs</Translation>
          </div>
          <PropertyList properties={p.outputs} />
        </div>
      )}
    </div>
  );
};

// Requirements are the clusters this one needs, for the version it is on and the one it goes to, and whether each is as it
// has to be.
const Requirements = ({ c }: { c: FleetCluster }) => (
  <Section title="Requires">
    <div className="row-list ci-requires">
      <div className="row-list-head">
        {['Name', 'For', 'Blueprint', 'Version', 'Status', 'Clusters', 'Message'].map((h) => (
          <span key={h}>
            <Translation>{h}</Translation>
          </span>
        ))}
      </div>
      {(c.status.requirements || []).map((r) => {
        const { of, ...state } = requirementState(c, r);
        return (
          <div className="row-list-row" key={`${r.revision}/${r.name}`} data-requires={`${r.revision}/${r.name}`}>
            <div className="row-list-main">
              <span className="row-list-title">{r.name}</span>
              <span className="ci-stack">
                <span>{versionOf(r.revision)}</span>
                <span className="row-list-muted">{t(of)}</span>
              </span>
              <Link to={blueprintLink(r.blueprint, c.metadata.namespace)}>{r.blueprint}</Link>
              <span className="row-list-code">{r.version}</span>
              <span>
                <StatusBadge {...state} label={t(state.label)} />
              </span>
              <span className="ci-stack">
                {(r.clusters || []).map((x) => (
                  <span key={x.name}>
                    <Link to={clusterLink(x.name)}>{x.name}</Link>{' '}
                    <span className="row-list-muted">{versionOf(x.revision)}</span>
                  </span>
                ))}
                {!r.clusters?.length && <span className="row-list-muted">-</span>}
              </span>
              <span className="row-list-type">{r.message}</span>
            </div>
          </div>
        );
      })}
    </div>
  </Section>
);

type ClusterView = 'overview' | 'graph' | 'resources';

const View = ({ c, view, reload }: { c: FleetCluster; view: ClusterView; reload: () => void }) => {
  const [picked, setPicked] = useState<string>();
  const { clusterInfo: info, health, cloud, conditions, rollout } = c.status;
  const planes = c.blueprint?.planes || [];
  const after = (name: string) => planes.find((p) => p.name === name)?.dependsOn || [];
  const status = inOrder(c.status.planes || [], (p) => after(p.name));
  const failing = (conditions || []).filter((x) => x.status !== 'True');
  const waits = unmet(c);
  const link = clusterLink(c.metadata.name);
  return (
    <>
      <PageHeader
        breadcrumb={[{ to: '/clusters', title: t('Clusters') }, { title: c.metadata.name }]}
        title={c.alias || c.metadata.name}
        actions={<BlueprintActions c={c} onSaved={reload} />}
      >
        <Badge state={clusterState(c)} title={health?.message} />
        {c.pool && <Tag>{`${t('Pool')}: ${c.pool.name}`}</Tag>}
      </PageHeader>
      <PageTabs>
        <PageTab label="Overview" to={link} active={view === 'overview'} />
        <PageTab label="Cluster Graph" to={`${link}/graph`} active={view === 'graph'} />
        <PageTab label="Resource Graph" to={`${link}/resources`} active={view === 'resources'} />
      </PageTabs>
      {waits.map((r) => (
        <div key={`${r.revision}/${r.name}`} className="op-line tone-suspended">
          <strong>{versionOf(r.revision)}</strong> <Translation>is waiting for</Translation>{' '}
          <strong>{r.blueprint}</strong> {r.version}
          {r.message && `: ${r.message}`}
        </div>
      ))}
      {lost(c).map((r) => (
        <div key={`${r.revision}/${r.name}`} className="op-line tone-unhealthy">
          <Translation>It still runs on what it was given, but no longer has</Translation>{' '}
          <strong>{r.blueprint}</strong> {r.version}
          {r.message && `: ${r.message}`}
        </div>
      ))}
      {c.rolling && rollout && (
        <div className={`op-line tone-${rollout.putBack ? 'unhealthy' : 'progressing'}`}>
          <Translation>{rollout.putBack ? 'Put back on' : 'Moving to'}</Translation>{' '}
          <strong>{versionOf(rollout.putBack ? rollout.from : rollout.to)}</strong>{' '}
          <Translation>in the rollout</Translation>{' '}
          <Link to={rolloutLink(rollout.name, c.metadata.namespace)}>{rollout.name}</Link>
        </div>
      )}
      {c.status.connection !== 'Connected' && (
        <div className="op-line tone-failed">
          {(conditions || []).find((x) => x.type === 'Connected')?.message || t('The hub cannot reach it')}.{' '}
          <Translation>Everything below is as last read</Translation> {ago(c.status.lastProbeTime)}.
        </div>
      )}
      {health?.message && health.status === 'Degraded' && (
        <div className="op-line tone-unhealthy">{health.message}</div>
      )}
      {view === 'graph' && <ClusterMapOf c={c} />}
      {view === 'resources' && <ResourceMapOf c={c} />}
      {view === 'overview' && (
        <>
          <div className="environment-bar">
            <dl className="op-facts ci-facts">
              <Fact label="Blueprint">
                <OnBlueprint c={c} />
              </Fact>
              <Fact label="Kubernetes">{info?.kubernetesVersion || '-'}</Fact>
              <Fact label="Platform">{[info?.platform, info?.region].filter(Boolean).join(' · ') || '-'}</Fact>
              <Fact label="Nodes Ready">
                {info?.nodes ? `${info.nodes.ready || 0} ${t('of')} ${info.nodes.total || 0}` : '-'}
              </Fact>
              {cloud && <Fact label="Cloud">{[cloud.phase, cloud.version].filter(Boolean).join(' · ')}</Fact>}
              <Fact label="Last Checked">{ago(c.status.lastProbeTime)}</Fact>
            </dl>
          </div>
          <Section title="Planes">
            {status.length ? (
              <div className="row-list ci-planes">
                {!!planes.length && (
                  <PlaneGraph
                    planes={planes}
                    status={c.status.planes}
                    selected={picked}
                    onPick={(n) => setPicked(n === picked ? undefined : n)}
                  />
                )}
                <div className="row-list-head">
                  {['Plane', 'Version', 'Status', 'After', 'Message'].map((h) => (
                    <span key={h}>
                      <Translation>{h}</Translation>
                    </span>
                  ))}
                </div>
                {status.map((p) => (
                  <PlaneRow key={p.name} p={p} after={after(p.name)} selected={p.name === picked} />
                ))}
              </div>
            ) : (
              <div className="ci-none">
                <Translation>
                  {c.spec.blueprintRef
                    ? 'Nothing of its blueprint is set up yet.'
                    : 'No blueprint sets this cluster up yet.'}
                </Translation>
              </div>
            )}
          </Section>
          {!!c.status.requirements?.length && <Requirements c={c} />}
          <Section title="Checks">
            <div className="op-panel ci-checks">
              {(conditions || []).map((x) => (
                <div
                  key={x.type}
                  className={`tone-${x.status === 'True' ? 'healthy' : x.status === 'False' ? 'failed' : 'neutral'}`}
                >
                  <span className="status-dot" />
                  <strong>{x.type.replace(/([a-z])([A-Z])/g, '$1 $2')}</strong>
                  <span>{x.message}</span>
                  <span className="row-list-muted">{ago(x.lastTransitionTime)}</span>
                </div>
              ))}
              {!failing.length && !conditions?.length && <span className="row-list-muted">-</span>}
              {(cloud?.issues || []).map((i) => (
                <div key={i.code} className="tone-unhealthy">
                  <span className="status-dot" />
                  <strong>{i.code}</strong>
                  <span>{i.message}</span>
                  <span className="row-list-muted">{t('Cloud')}</span>
                </div>
              ))}
            </div>
          </Section>
        </>
      )}
    </>
  );
};

// ClusterDetail is one cluster: what its blueprint set up there, plane by plane.
export const ClusterDetail = (props: { match: { params: { clusterName: string; view?: 'graph' | 'resources' } } }) => {
  const { clusterName, view } = props.match.params;
  return (
    <Loaded key={clusterName} of={clusterName} load={() => getFleetCluster(clusterName)}>
      {(c, reload) => <View c={c} view={view || 'overview'} reload={reload} />}
    </Loaded>
  );
};
