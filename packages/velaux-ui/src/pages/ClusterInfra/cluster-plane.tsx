import { Link } from 'dva/router';
import React from 'react';

import { getFleetCluster, getPlane, getPlaneOn, getShared } from '../../api/clusterInfra';
import { PageHeader } from '../../components/PageHeader';
import { PageTab, PageTabs } from '../../components/PageTabs';
import { PropertyList } from '../../components/RowList';
import { StatusBadge } from '../../components/StatusBadge';
import { failureOf } from '../../utils/polling';
import { SourcesOf } from './cluster-planes';
import { MapOf, ResourceMapOf } from './map';
import { planeTree } from './maps';
import {
  blueprintLink,
  inOrder,
  namespaceOf,
  placed,
  placeLink,
  planeLink,
  planeTone,
  planeWorkflowState,
  versionOf,
} from './model';
import { PlaneWorkflowOf } from './plane-workflow';
import { Badge, Fact, Heads, Loaded, Section, t } from './shared';
import { TriggersOf } from './triggers';
import type { FleetCluster, Plane, PlaneComponent, PlaneDetail } from './types';

type View = 'overview' | 'workflow' | 'graph' | 'resources' | 'triggers';

const none = <span className="row-list-muted">-</span>;

// ComponentsOf is what a plane is made of and how each is on the cluster, with the traits on it.
const ComponentsOf = ({ components }: { components: PlaneComponent[] }) => (
  <div className="row-list ci-plane-components">
    <Heads of={['Component', 'Type', 'Status', 'After', 'Traits', 'Message']} />
    {inOrder(components, (c) => c.dependsOn || []).map((c) => (
      <div className="row-list-row" key={c.name} data-component={c.name}>
        <div className="row-list-main">
          <span className="row-list-title">{c.name}</span>
          <span className="row-list-type">{c.type}</span>
          <span>{c.phase ? <StatusBadge tone={planeTone[c.phase]} label={c.phase} /> : none}</span>
          <span>{(c.dependsOn || []).join(', ') || none}</span>
          <span className="op-chips">
            {(c.traits || []).map((x) => (
              <StatusBadge
                key={x.type}
                tone={x.healthy ? 'healthy' : 'unhealthy'}
                label={x.type}
                title={x.message || t(x.healthy ? 'Healthy' : 'Unhealthy')}
              />
            ))}
            {!c.traits?.length && none}
          </span>
          <span className={c.phase === 'Degraded' || c.phase === 'Failed' ? 'op-error' : 'row-list-type'}>
            {c.message}
          </span>
        </div>
      </div>
    ))}
  </div>
);

type Read = { c: FleetCluster; def?: Plane; detail?: PlaneDetail };

const Shown = (props: Read & { name: string; view: View; reload: () => Promise<void> }) => {
  const { c, def, detail, name, view, reload } = props;
  const p = c.status.planes?.find((x) => x.name === name);
  if (!p) {
    return <div className="ci-none">{t('This plane is not on the cluster')}</div>;
  }
  const at = c.blueprint?.planes.find((x) => x.name === name);
  const spec = def?.revisions.find((r) => r.name === p.revision)?.spec;
  // A plane that waits may have nothing on the hub yet: its components are then those of its version.
  const components: PlaneComponent[] = detail?.components || (spec?.components || []).map(({ traits, ...x }) => x);
  const workflow = detail?.workflow;
  const cluster = placeLink({ name: c.metadata.name, kind: c.kind }, c.metadata.namespace);
  const link = `${cluster}/planes/${name}`;
  const ref = c.spec.blueprintRef;
  return (
    <>
      <PageHeader
        breadcrumb={[
          c.shared
            ? { to: '/shared-infrastructure', title: t('Shared Infrastructure') }
            : { to: '/clusters', title: t('Clusters') },
          { to: cluster, title: c.metadata.name },
          { to: `${cluster}/planes`, title: t('Planes') },
          { title: name },
        ]}
        title={name}
        description={spec?.description}
      >
        <StatusBadge tone={planeTone[p.phase]} label={p.phase} />
      </PageHeader>
      <PageTabs>
        <PageTab label="Overview" to={link} active={view === 'overview'} />
        <PageTab label="Workflow" to={`${link}/workflow`} active={view === 'workflow'} />
        <PageTab label="Component Graph" to={`${link}/graph`} active={view === 'graph'} />
        <PageTab label="Resource Graph" to={`${link}/resources`} active={view === 'resources'} />
        <PageTab label="Triggers" to={`${link}/triggers`} active={view === 'triggers'} />
      </PageTabs>
      {view === 'workflow' && <PlaneWorkflowOf at={placed(c)} plane={name} workflow={workflow} reload={reload} />}
      {view === 'graph' && <MapOf root={planeTree({ ...p, components, reads: detail?.reads }, c)} nodesep={36} whole />}
      {view === 'resources' && <ResourceMapOf c={c} plane={name} />}
      {view === 'triggers' && <TriggersOf c={c} plane={name} />}
      {view === 'overview' && (
        <>
          <div className="environment-bar">
            <dl className="op-facts ci-facts">
              <Fact label="Version">
                <Link to={planeLink(at?.ref.name || name, namespaceOf(c.metadata))}>{versionOf(p.revision)}</Link>
              </Fact>
              {def?.latest && def.latest !== p.revision && <Fact label="Newest">{versionOf(def.latest)}</Fact>}
              {ref && (
                <Fact label="Blueprint">
                  <Link to={blueprintLink(ref.name, c.metadata.namespace)}>{ref.name}</Link>
                </Fact>
              )}
              {p.application && <Fact label="Application">{p.application}</Fact>}
              {workflow && (
                <Fact label="Workflow">
                  <Link to={`${link}/workflow`}>
                    <Badge state={planeWorkflowState(workflow)} />
                  </Link>
                </Fact>
              )}
              <Fact label="After">{(at?.dependsOn || []).join(', ') || '-'}</Fact>
              <Fact label="Message">{p.message || '-'}</Fact>
            </dl>
          </div>
          <Section title="Components">
            <ComponentsOf components={components} />
          </Section>
          {!!detail?.policies?.length && (
            <Section title="Policies">
              <div className="row-list ci-plane-policies">
                <Heads of={['Policy', 'Type']} />
                {detail.policies.map((x) => (
                  <div className="row-list-row" key={x.name} data-policy={x.name}>
                    <div className="row-list-main">
                      <span className="row-list-title">{x.name}</span>
                      <span className="row-list-type">{x.type}</span>
                    </div>
                  </div>
                ))}
              </div>
            </Section>
          )}
          {!!p.sources?.length && (
            <Section title="Sources">
              <div className="op-panel ci-planes-summary">
                <SourcesOf p={p} />
              </div>
            </Section>
          )}
          {p.outputs && (
            <Section title="Outputs">
              <div className="op-panel ci-planes-summary">
                <PropertyList properties={p.outputs} />
              </div>
            </Section>
          )}
        </>
      )}
    </>
  );
};

// notOnCluster is the server's code for a plane that has gone from the cluster since the cluster was read.
const notOnCluster = 34026;

const load = async (cluster: Promise<FleetCluster>, name: string): Promise<Read> => {
  const c = await cluster;
  const of = c.blueprint?.planes.find((x) => x.name === name)?.ref.name || name;
  const [def, detail] = await Promise.all([
    getPlane(namespaceOf(c.metadata), of),
    c.status.planes?.some((x) => x.name === name)
      ? getPlaneOn(placed(c), name).catch((e) => (failureOf(e).code === notOnCluster ? undefined : Promise.reject(e)))
      : undefined,
  ]);
  return { c, def, detail };
};

// PlaneOnCluster is one plane on one cluster, shown as an application is.
export const PlaneOnCluster = (props: { match: { params: { clusterName: string; plane: string; view?: View } } }) => {
  const { clusterName, plane, view } = props.match.params;
  const of = `${clusterName}/${plane}`;
  return (
    <Loaded key={of} of={of} load={() => load(getFleetCluster(clusterName), plane)}>
      {(read, reload) => <Shown {...read} name={plane} view={view || 'overview'} reload={reload} />}
    </Loaded>
  );
};

export const PlaneOnShared = (props: {
  match: { params: { namespace: string; name: string; plane: string; view?: View } };
}) => {
  const { namespace, name, plane, view } = props.match.params;
  const of = `${namespace}/${name}/${plane}`;
  return (
    <Loaded key={of} of={of} load={() => load(getShared(namespace, name), plane)}>
      {(read, reload) => <Shown {...read} name={plane} view={view || 'overview'} reload={reload} />}
    </Loaded>
  );
};
