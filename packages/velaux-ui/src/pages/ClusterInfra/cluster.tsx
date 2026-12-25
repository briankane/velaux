import { Link } from 'dva/router';
import React from 'react';

import { getFleetCluster, getShared } from '../../api/clusterInfra';
import { PageHeader } from '../../components/PageHeader';
import { PageTab, PageTabs } from '../../components/PageTabs';
import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import { PlacedOperation, PlacedOperations } from '../Operations';
import { ago } from '../Operations/model';
import { ApplicationsOf } from './applications';
import { BlueprintActions } from './blueprint';
import { OnBlueprint } from './clusters';
import { HistoryOf } from './history';
import { ClusterMapOf, ResourceMapOf } from './map';
import {
  blueprintLink,
  clusterState,
  lost,
  placed,
  placeLink,
  poolLink,
  requirementState,
  rolloutLink,
  unmet,
  versionOf,
} from './model';
import { PlanesOf, PlanesSummary } from './cluster-planes';
import { asPerson, Deleting, may } from './setup';
import type { Person } from './setup';
import { Badge, Fact, Loaded, Section, t, Tag } from './shared';
import { SharedActions } from './shared-editor';
import { TriggersOf } from './triggers';
import type { Break, FleetCluster } from './types';
import { YamlOf } from './yaml';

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
                    <Link to={placeLink(x, c.metadata.namespace)}>{x.name}</Link>{' '}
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

const SharedFacts = ({ shared }: { shared: NonNullable<FleetCluster['shared']> }) => (
  <>
    <Fact label="Settings">
      {Object.entries(shared.settings || {})
        .map(([plane, names]) => `${plane}: ${names.join(', ')}`)
        .join(' · ') || t('Default')}
    </Fact>
    <Fact label="When Deleted">{t(shared.deletionPolicy === 'orphan' ? 'Keep Resources' : 'Delete Resources')}</Fact>
  </>
);

const madeOf = { ClusterPool: 'Pool', SharedInfrastructure: 'Shared Infrastructure' };

// RequiredBy is the clusters and pools that use shared infrastructure, which can't be deleted while there are any.
const RequiredBy = ({ c, by }: { c: FleetCluster; by: Break[] }) => (
  <Section title="Required By">
    {by.length ? (
      <div className="row-list ci-required-by">
        <div className="row-list-head">
          {['Name', 'Type', 'Blueprint', 'Version Required'].map((h) => (
            <span key={h}>
              <Translation>{h}</Translation>
            </span>
          ))}
        </div>
        {by.map((x) => (
          <div className="row-list-row" key={`${x.kind || ''}/${x.cluster}/${x.version || ''}`} data-by={x.cluster}>
            <div className="row-list-main">
              <Link
                className="row-list-title"
                to={
                  x.kind === 'ClusterPool'
                    ? poolLink(x.cluster, c.metadata.namespace)
                    : placeLink({ name: x.cluster, kind: x.kind }, c.metadata.namespace)
                }
              >
                {x.cluster}
              </Link>
              <span>{t(x.kind ? madeOf[x.kind] : 'Cluster')}</span>
              <span>
                {x.blueprint ? (
                  <Link to={blueprintLink(x.blueprint, c.metadata.namespace)}>{x.blueprint}</Link>
                ) : (
                  <span className="row-list-muted">-</span>
                )}
              </span>
              <span className="row-list-code">{x.version || '-'}</span>
            </div>
          </div>
        ))}
      </div>
    ) : (
      <div className="ci-none">
        <Translation>Nothing requires this yet</Translation>
      </div>
    )}
  </Section>
);

type ClusterView =
  | 'overview'
  | 'planes'
  | 'applications'
  | 'graph'
  | 'resources'
  | 'triggers'
  | 'operations'
  | 'history'
  | 'yaml';

type Shown = { view?: ClusterView; operationName?: string };

const View = asPerson((props: Shown & { c: FleetCluster; reload: () => Promise<void> } & Person) => {
  const { c, view = 'overview', operationName, reload, userInfo } = props;
  const { clusterInfo: info, health, cloud, conditions, rollout } = c.status;
  const failing = (conditions || []).filter((x) => x.status !== 'True');
  const waits = unmet(c);
  const link = placeLink({ name: c.metadata.name, kind: c.kind }, c.metadata.namespace);
  return (
    <>
      <PageHeader
        breadcrumb={[
          c.shared
            ? { to: '/shared-infrastructure', title: t('Shared Infrastructure') }
            : { to: '/clusters', title: t('Clusters') },
          { title: c.metadata.name },
        ]}
        title={c.alias || c.metadata.name}
        actions={c.shared ? <SharedActions c={c} reload={reload} /> : <BlueprintActions c={c} onSaved={reload} />}
      >
        <Badge state={clusterState(c)} title={health?.message} />
        <Deleting of={c.metadata} />
        {c.pool && (
          <Tag>
            {t('Pool')}: <Link to={poolLink(c.pool.name, c.pool.namespace)}>{c.pool.name}</Link>
          </Tag>
        )}
      </PageHeader>
      <PageTabs>
        <PageTab label="Overview" to={link} active={view === 'overview'} />
        <PageTab label="Planes" to={`${link}/planes`} active={view === 'planes'} />
        {!c.shared && <PageTab label="Applications" to={`${link}/applications`} active={view === 'applications'} />}
        <PageTab label="Cluster Graph" to={`${link}/graph`} active={view === 'graph'} />
        <PageTab label="Resource Graph" to={`${link}/resources`} active={view === 'resources'} />
        <PageTab label="Triggers" to={`${link}/triggers`} active={view === 'triggers'} />
        <PageTab label="Operations" to={`${link}/operations`} active={view === 'operations'} />
        <PageTab label="History" to={`${link}/history`} active={view === 'history'} />
        <PageTab label="YAML" to={`${link}/yaml`} active={view === 'yaml'} />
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
          <Translation>Requirement no longer met:</Translation> <strong>{r.blueprint}</strong> {r.version}
          {r.message && `: ${r.message}`}
        </div>
      ))}
      {c.rolling && rollout && (
        <div className={`op-line tone-${rollout.putBack ? 'unhealthy' : 'progressing'}`}>
          <Translation>{rollout.putBack ? 'Rolled back to' : 'Updating to'}</Translation>{' '}
          <strong>{versionOf(rollout.putBack ? rollout.from : rollout.to)}</strong>{' '}
          <Translation>in rollout</Translation>{' '}
          <Link to={rolloutLink(rollout.name, c.metadata.namespace)}>{rollout.name}</Link>
        </div>
      )}
      {c.status.connection !== 'Connected' && (
        <div className="op-line tone-failed">
          {(conditions || []).find((x) => x.type === 'Connected')?.message || t("The hub can't reach this cluster")}.{' '}
          <Translation>Last updated</Translation> {ago(c.status.lastProbeTime)}.
        </div>
      )}
      {view !== 'overview' && view !== 'planes' && health?.message && health.status === 'Degraded' && (
        <div className="op-line tone-unhealthy">{health.message}</div>
      )}
      {view === 'graph' && <ClusterMapOf c={c} />}
      {view === 'resources' && <ResourceMapOf c={c} />}
      {view === 'planes' && <PlanesOf c={c} />}
      {view === 'applications' && <ApplicationsOf c={c} />}
      {view === 'triggers' && <TriggersOf c={c} />}
      {view === 'operations' && !operationName && <PlacedOperations on={placed(c)} mayRun={may('operate', userInfo)} />}
      {view === 'operations' && operationName && <PlacedOperation on={placed(c)} name={operationName} />}
      {view === 'history' && <HistoryOf c={c} />}
      {view === 'yaml' && <YamlOf at={placed(c)} />}
      {view === 'overview' && (
        <>
          <div className="environment-bar">
            <dl className="op-facts ci-facts">
              <Fact label="Blueprint">
                <OnBlueprint c={c} />
              </Fact>
              {c.shared ? (
                <SharedFacts shared={c.shared} />
              ) : (
                <>
                  <Fact label="Kubernetes">{info?.kubernetesVersion || '-'}</Fact>
                  <Fact label="Platform">{[info?.platform, info?.region].filter(Boolean).join(' · ') || '-'}</Fact>
                  <Fact label="Nodes Ready">
                    {info?.nodes ? `${info.nodes.ready || 0} ${t('of')} ${info.nodes.total || 0}` : '-'}
                  </Fact>
                  {cloud && <Fact label="Cloud">{[cloud.phase, cloud.version].filter(Boolean).join(' · ')}</Fact>}
                  <Fact label="Last Checked">{ago(c.status.lastProbeTime)}</Fact>
                </>
              )}
            </dl>
          </div>
          <Section title="Planes" aside={<Link to={`${link}/planes`}>{t('View Planes')}</Link>}>
            <PlanesSummary c={c} />
          </Section>
          {!!c.status.requirements?.length && <Requirements c={c} />}
          {c.shared && <RequiredBy c={c} by={c.shared.requiredBy} />}
          {!c.shared && (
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
          )}
        </>
      )}
    </>
  );
});

// ClusterDetail is one cluster: what its blueprint set up there, plane by plane.
export const ClusterDetail = (props: { match: { params: { clusterName: string } & Shown } }) => {
  const { clusterName, view, operationName } = props.match.params;
  return (
    <Loaded key={clusterName} of={clusterName} load={() => getFleetCluster(clusterName)}>
      {(c, reload) => <View c={c} view={view} operationName={operationName} reload={reload} />}
    </Loaded>
  );
};

// SharedInfrastructureDetail is shared infrastructure, as a cluster is shown.
export const SharedInfrastructureDetail = (props: {
  match: { params: { namespace: string; name: string } & Shown };
}) => {
  const { namespace, name, view, operationName } = props.match.params;
  return (
    <Loaded key={`${namespace}/${name}`} of={`${namespace}/${name}`} load={() => getShared(namespace, name)}>
      {(c, reload) => <View c={c} view={view} operationName={operationName} reload={reload} />}
    </Loaded>
  );
};
