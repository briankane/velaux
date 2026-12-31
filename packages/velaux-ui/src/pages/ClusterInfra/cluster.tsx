import { Link } from 'dva/router';
import React from 'react';

import { getFleetCluster } from '../../api/clusterInfra';
import { PageHeader } from '../../components/PageHeader';
import { PageTab, PageTabs } from '../../components/PageTabs';
import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import { PlacedOperation, PlacedOperations } from '../Operations';
import { ago } from '../Operations/model';
import { ApplicationsOf } from './applications';
import { BlueprintActions } from './blueprint';
import { OnBlueprint } from './clusters';
import { HeldBanner } from './held';
import { HistoryOf } from './history';
import { ClusterMapOf, ResourceMapOf } from './map';
import {
  blueprintLink,
  blockedBy,
  checksOf,
  clusterState,
  heldState,
  isBeingMade,
  lost,
  clusterLink,
  placed,
  poolLink,
  requirementState,
  rolloutLink,
  sharedLink,
  unmet,
  unready,
  versionOf,
  waitedFor,
} from './model';
import { PlanesOf, PlanesSummary } from './cluster-planes';
import { DeleteCluster } from './delete-cluster';
import { WaitsFor } from './pool-operations';
import { asPerson, Deleting, may } from './setup';
import type { Person } from './setup';
import { Badge, Fact, Loaded, Section, t, Tag } from './shared';
import { TriggersOf } from './triggers';
import type { FleetCluster } from './types';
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

const Uses = ({ c }: { c: FleetCluster }) => {
  const all = Object.values(c.spec.shared || {});
  return all.length ? (
    <Fact label="Shared">
      <span className="ci-stack">
        {all.map(({ name }) => (
          <Link key={name} to={sharedLink(name, c.metadata.namespace)}>
            {name}
          </Link>
        ))}
      </span>
    </Fact>
  ) : null;
};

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
  const waits = unmet(c);
  const held = heldState(c);
  const checks = checksOf(c);
  const blocked = blockedBy(c);
  const link = clusterLink(c.metadata.name);
  return (
    <>
      <PageHeader
        breadcrumb={[{ to: '/clusters', title: t('Clusters') }, { title: c.metadata.name }]}
        title={c.alias || c.metadata.name}
        actions={
          c.metadata.deleting ? undefined : (
            <>
              <BlueprintActions c={c} onSaved={reload} />
              <DeleteCluster c={c} />
            </>
          )
        }
      >
        <Badge state={clusterState(c)} title={health?.message} />
        {held && <Badge state={held} />}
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
        <PageTab label="Applications" to={`${link}/applications`} active={view === 'applications'} />
        <PageTab label="Cluster Graph" to={`${link}/graph`} active={view === 'graph'} />
        <PageTab label="Resource Graph" to={`${link}/resources`} active={view === 'resources'} />
        <PageTab label="Triggers" to={`${link}/triggers`} active={view === 'triggers'} />
        <PageTab label="Operations" to={`${link}/operations`} active={view === 'operations'} />
        <PageTab label="History" to={`${link}/history`} active={view === 'history'} />
        <PageTab label="YAML" to={`${link}/yaml`} active={view === 'yaml'} />
      </PageTabs>
      <HeldBanner c={c} showing={operationName} />
      {blocked && <div className="op-line tone-suspended">{blocked}</div>}
      {waits.map((r) => (
        <div key={`${r.revision}/${r.name}`} className="op-line tone-suspended">
          <strong>{versionOf(r.revision)}</strong> <Translation>is waiting for</Translation>{' '}
          <strong>{r.blueprint}</strong> {r.version}
          {r.message && `: ${r.message}`}
        </div>
      ))}
      {unready(c).map((s) => (
        <div key={s.name} className="op-line tone-suspended">
          {t('Waiting for')} <Link to={sharedLink(s.infrastructure, c.metadata.namespace)}>{s.infrastructure}</Link>
          {s.message && `: ${s.message}`}
        </div>
      ))}
      {c.status.needsReplacement && (
        <div className="op-line tone-suspended">
          {t('Needs a new cluster:')} {c.status.needsReplacement}
        </div>
      )}
      {waitedFor(c.status.poolOperations) && (
        <div className="op-line tone-suspended">
          <WaitsFor on={placed(c)} runs={c.status.poolOperations} reload={reload} />
        </div>
      )}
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
      {c.status.connection !== 'Connected' && !isBeingMade(c) && (
        <div className="op-line tone-failed">
          {(conditions || []).find((x) => x.type === 'Connected')?.message || t("The hub can't reach this cluster")}.{' '}
          <Translation>Last updated</Translation> {ago(c.status.lastProbeTime)}.
        </div>
      )}
      {view !== 'overview' && view !== 'planes' && !c.removal && health?.message && health.status === 'Degraded' && (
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
              <Uses c={c} />
              <Fact label="Kubernetes">{info?.kubernetesVersion || '-'}</Fact>
              <Fact label="Platform">{[info?.platform, info?.region].filter(Boolean).join(' · ') || '-'}</Fact>
              <Fact label="Nodes Ready">
                {info?.nodes ? `${info.nodes.ready || 0} ${t('of')} ${info.nodes.total || 0}` : '-'}
              </Fact>
              {cloud && <Fact label="Cloud">{[cloud.phase, cloud.version].filter(Boolean).join(' · ')}</Fact>}
              <Fact label="Last Checked">{ago(c.status.lastProbeTime)}</Fact>
            </dl>
          </div>
          <Section title="Planes" aside={<Link to={`${link}/planes`}>{t('View Planes')}</Link>}>
            <PlanesSummary c={c} />
          </Section>
          {!!c.status.requirements?.length && <Requirements c={c} />}
          {(!!checks.length || !!cloud?.issues?.length) && (
            <Section title="Checks">
              <div className="op-panel ci-checks">
                {checks.map((x) => (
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
