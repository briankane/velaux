import { Link } from 'dva/router';
import React from 'react';

import { getPlaneOn, getShared } from '../../api/clusterInfra';
import { PageHeader } from '../../components/PageHeader';
import { PageTab, PageTabs } from '../../components/PageTabs';
import { failureOf } from '../../utils/polling';
import { PlacedOperation, PlacedOperations } from '../Operations';
import { ago } from '../Operations/model';
import { ComponentsOf, notOnCluster } from './cluster-plane';
import { ClusterMapOf, MapOf, ResourceMapOf } from './map';
import { planeTree } from './maps';
import { clusterState, placed, placeLink, planeWorkflowState, poolLink, sharedLink, unready } from './model';
import { PlaneWorkflowOf } from './plane-workflow';
import { asPerson, Deleting, may } from './setup';
import type { Person } from './setup';
import { Badge, Fact, Heads, Loaded, Section, t } from './shared';
import { DeleteShared, policyLabel, SharedSetup } from './shared-editor';
import { TriggersOf } from './triggers';
import type { FleetCluster, PlaneComponent, PlaneDetail, SharedUser } from './types';
import { YamlOf } from './yaml';

type SharedView =
  | 'overview'
  | 'setup'
  | 'workflow'
  | 'components'
  | 'graph'
  | 'resources'
  | 'triggers'
  | 'operations'
  | 'yaml';

const madeOf = { ClusterPool: 'Pool', SharedInfrastructure: 'Shared Infrastructure' };

const Users = ({ by, namespace }: { by: SharedUser[]; namespace?: string }) =>
  by.length ? (
    <div className="row-list ci-used-by">
      <Heads of={['Name', 'Type']} />
      {by.map((x) => (
        <div className="row-list-row" key={`${x.kind || ''}/${x.name}`} data-by={x.name}>
          <div className="row-list-main">
            <Link
              className="row-list-title"
              to={
                x.kind === 'ClusterPool'
                  ? poolLink(x.name, namespace)
                  : placeLink({ name: x.name, kind: x.kind }, namespace)
              }
            >
              {x.name}
            </Link>
            <span className="row-list-type">{t(x.kind ? madeOf[x.kind] : 'Cluster')}</span>
          </div>
        </div>
      ))}
    </div>
  ) : (
    <div className="ci-none">{t('Not used yet')}</div>
  );

const Outputs = ({ c }: { c: FleetCluster }) => {
  const given = c.status.planes?.[0]?.outputs || {};
  const all = c.shared?.plane.outputs || [];
  return all.length ? (
    <div className="row-list ci-outputs">
      <Heads of={['Output', 'Value']} />
      {all.map((o) => (
        <div className="row-list-row" key={o.name} data-output={o.name}>
          <div className="row-list-main">
            <span className="row-list-title">{o.name}</span>
            <span className="row-list-code">{given[o.name] ?? '-'}</span>
          </div>
        </div>
      ))}
    </div>
  ) : (
    <div className="ci-none">{t('No outputs')}</div>
  );
};

type Read = { c: FleetCluster; detail?: PlaneDetail };
type Shown = { view?: SharedView; operationName?: string };

const View = asPerson((props: Read & Shown & { reload: () => Promise<void> } & Person) => {
  const { c, detail, view = 'overview', operationName, reload, userInfo } = props;
  const { name, namespace } = c.metadata;
  const link = sharedLink(name, namespace);
  const plane = c.status.planes?.[0];
  // One that waits may have nothing on the hub yet: its components are then those it is written with.
  const components: PlaneComponent[] =
    detail?.components || (c.shared?.plane.components || []).map(({ traits, ...x }) => x);
  const workflow = detail?.workflow;
  const uses = Object.values(c.spec.shared || {}).map((x) => x.name);
  const edits = may('update', userInfo) && !c.metadata.deleting;
  const message = plane?.message || c.status.health?.message;
  return (
    <>
      <PageHeader
        breadcrumb={[{ to: '/shared-infrastructure', title: t('Shared Infrastructure') }, { title: name }]}
        title={name}
        actions={<DeleteShared c={c} />}
      >
        <Badge state={clusterState(c)} title={c.status.health?.message} />
        <Deleting of={c.metadata} />
      </PageHeader>
      <PageTabs>
        <PageTab label="Overview" to={link} active={view === 'overview'} />
        {(edits || view === 'setup') && <PageTab label="Setup" to={`${link}/setup`} active={view === 'setup'} />}
        <PageTab label="Workflow" to={`${link}/workflow`} active={view === 'workflow'} />
        <PageTab label="Component Graph" to={`${link}/components`} active={view === 'components'} />
        <PageTab label="Cluster Graph" to={`${link}/graph`} active={view === 'graph'} />
        <PageTab label="Resource Graph" to={`${link}/resources`} active={view === 'resources'} />
        <PageTab label="Triggers" to={`${link}/triggers`} active={view === 'triggers'} />
        <PageTab label="Operations" to={`${link}/operations`} active={view === 'operations'} />
        <PageTab label="YAML" to={`${link}/yaml`} active={view === 'yaml'} />
      </PageTabs>
      {unready(c).map((s) => (
        <div key={s.name} className="op-line tone-suspended">
          {t('Waiting for')} <Link to={sharedLink(s.infrastructure, namespace)}>{s.infrastructure}</Link>
          {s.message && `: ${s.message}`}
        </div>
      ))}
      {message && (plane?.phase === 'Degraded' || plane?.phase === 'Failed') && (
        <div className="op-line tone-unhealthy">{message}</div>
      )}
      {view === 'setup' &&
        (edits ? (
          <SharedSetup c={c} reload={reload} />
        ) : (
          <div className="ci-none">{t('You need permission to change clusters.')}</div>
        ))}
      {view === 'workflow' && (
        <PlaneWorkflowOf at={placed(c)} plane={plane?.name || 'plane'} workflow={workflow} reload={reload} />
      )}
      {view === 'components' && (
        <MapOf
          root={planeTree(
            {
              name,
              phase: plane?.phase,
              message: plane?.message,
              components,
              reads: detail?.reads || c.shared?.plane.reads,
            },
            c
          )}
          nodesep={36}
          whole
        />
      )}
      {view === 'graph' && <ClusterMapOf c={c} />}
      {view === 'resources' && <ResourceMapOf c={c} />}
      {view === 'triggers' && <TriggersOf c={c} />}
      {view === 'operations' && !operationName && <PlacedOperations on={placed(c)} mayRun={may('operate', userInfo)} />}
      {view === 'operations' && operationName && <PlacedOperation on={placed(c)} name={operationName} />}
      {view === 'yaml' && <YamlOf at={placed(c)} />}
      {view === 'overview' && (
        <>
          <div className="environment-bar">
            <dl className="op-facts ci-facts">
              {!!uses.length && (
                <Fact label="Shared">
                  {uses.map((x) => (
                    <Link key={x} className="ci-each" to={sharedLink(x, namespace)}>
                      {x}
                    </Link>
                  ))}
                </Fact>
              )}
              {workflow && (
                <Fact label="Workflow">
                  <Link to={`${link}/workflow`}>
                    <Badge state={planeWorkflowState(workflow)} />
                  </Link>
                </Fact>
              )}
              <Fact label="When Deleted">{t(policyLabel(c.shared?.deletionPolicy))}</Fact>
              <Fact label="Created">{ago(c.metadata.creationTimestamp)}</Fact>
            </dl>
          </div>
          <Section title="Outputs">
            <Outputs c={c} />
          </Section>
          <Section title="Components">
            <ComponentsOf components={components} />
          </Section>
          <Section title="Used By">
            <Users by={c.shared?.usedBy || []} namespace={namespace} />
          </Section>
        </>
      )}
    </>
  );
});

const load = async (namespace: string, name: string): Promise<Read> => {
  const c = await getShared(namespace, name);
  const plane = c.status.planes?.[0]?.name;
  const detail =
    plane &&
    (await getPlaneOn(placed(c), plane).catch((e) =>
      failureOf(e).code === notOnCluster ? undefined : Promise.reject(e)
    ));
  return { c, detail: detail || undefined };
};

// SharedInfrastructureDetail is infrastructure that clusters share: what it gives them, what it is made of and what uses it.
export const SharedInfrastructureDetail = (props: {
  match: { params: { namespace: string; name: string } & Shown };
}) => {
  const { namespace, name, view, operationName } = props.match.params;
  const of = `${namespace}/${name}`;
  return (
    <Loaded key={of} of={of} load={() => load(namespace, name)}>
      {(read, reload) => <View {...read} view={view} operationName={operationName} reload={reload} />}
    </Loaded>
  );
};
