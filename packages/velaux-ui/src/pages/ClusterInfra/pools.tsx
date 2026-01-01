import { Button } from '@alifd/next';
import { Link } from 'dva/router';
import React, { useRef, useState } from 'react';

import { getPool, listPools } from '../../api/clusterInfra';
import Empty from '../../components/Empty';
import { ListTitle } from '../../components/ListTitle';
import { PageHeader } from '../../components/PageHeader';
import { PageTab, PageTabs } from '../../components/PageTabs';
import { Translation } from '../../components/Translation';
import { PlacedOperation, PlacedOperations } from '../Operations';
import { ago } from '../Operations/model';
import { ClusterTabs } from './clusters';
import { PoolMapOf } from './map';
import {
  blueprintLink,
  clusterLink,
  heldRun,
  inOrder,
  memberLabel,
  memberTone,
  namespaceOf,
  planeLink,
  poolLink,
  progress,
  readiness,
  replacement,
  sharedLink,
  stageOf,
  versionOf,
} from './model';
import { Badge, Fact, Heads, Loaded, say, Section, t, Tag } from './shared';
import { NewPool } from './new-pool';
import { useChoices } from './parts';
import { LifecycleOperations, WaitsFor } from './pool-operations';
import { SizeDialog } from './pool-size';
import { ApplyDialog, askDiscard, draftOf, leaving, Pending, Template } from './pool-template';
import { asPerson, Deleting, DeleteSetup, LeaveWarning, may, useSetup } from './setup';
import type { Person } from './setup';
import type { Pool, RequirementStatus, Stage, WrittenPool, WrittenTemplate } from './types';
import { YamlOf } from './yaml';

// PoolBadge is how many of a pool's clusters are ready, or that it is being deleted.
const PoolBadge = ({ pool }: { pool: Pool }) => {
  const { ready, wanted } = readiness(pool);
  if (pool.metadata.deleting) {
    return <Deleting of={pool.metadata} />;
  }
  if (!wanted) {
    return <Badge state={{ tone: 'neutral', label: 'Empty' }} />;
  }
  return ready < wanted ? (
    <Badge state={{ tone: 'progressing', label: `${ready} ${t('of')} ${wanted} ${t('Ready')}` }} />
  ) : (
    <Badge state={{ tone: 'healthy', label: `${ready} ${t('Ready')}` }} />
  );
};

const Replacing = ({ pool }: { pool: Pool }) => {
  const { left } = replacement(pool);
  return left ? <Badge state={{ ...left, label: `${pool.status.outdatedReplicas} ${t(left.label)}` }} /> : null;
};

const sizeOf = ({ spec }: Pool) =>
  spec.autoscaling ? `${spec.autoscaling.minReplicas} ${t('to')} ${spec.autoscaling.maxReplicas}` : spec.replicas;

const OnTemplate = ({ pool }: { pool: Pool }) => {
  const ref = pool.spec.template.spec.blueprintRef;
  return ref ? (
    <span className="ci-stack">
      <Link to={blueprintLink(ref.name, pool.metadata.namespace)}>{ref.name}</Link>
      <span className="row-list-type">
        {versionOf(ref.revision || pool.revision)}
        {ref.revision && <Tag>{t('Pinned')}</Tag>}
      </span>
    </span>
  ) : (
    <span className="row-list-muted">-</span>
  );
};

const Requires = ({ pool, r }: { pool: Pool; r: RequirementStatus }) => (
  <>
    {r.clusters?.length ? (
      r.clusters.map((c) => (
        <span key={c.name} className="ci-each">
          <Link to={clusterLink(c.name)}>{c.name}</Link> {versionOf(c.revision)}
        </span>
      ))
    ) : (
      <>
        <Link to={blueprintLink(r.blueprint, pool.metadata.namespace)}>{r.blueprint}</Link> {r.version}
      </>
    )}
    {!r.met && <Tag title={r.message}>{t('Waiting')}</Tag>}
  </>
);

const Metrics = ({ pool }: { pool: Pool }) => (
  <>
    {(pool.status.metrics || []).map((m) => (
      <div key={m.resource} className={`ci-metric tone-${m.average > m.target ? 'suspended' : 'healthy'}`}>
        <dt>{m.resource === 'cpu' ? 'CPU' : t('Memory')}</dt>
        <dd>
          <span className="ci-meter">
            <i style={{ width: `${Math.min(100, m.average)}%` }} />
            <b style={{ left: `${Math.min(100, m.target)}%` }} />
          </span>
          {m.average}% <span className="row-list-muted">{`${t('Target:')} ${m.target}%`}</span>
        </dd>
      </div>
    ))}
  </>
);

const Row = ({ pool }: { pool: Pool }) => {
  const { metadata, status } = pool;
  return (
    <div className="row-list-row" data-pool={metadata.name}>
      <div className="row-list-main">
        <Link className="row-list-title" to={poolLink(metadata.name, metadata.namespace)}>
          {metadata.name}
        </Link>
        <span className="op-chips">
          <PoolBadge pool={pool} />
          <Replacing pool={pool} />
        </span>
        <OnTemplate pool={pool} />
        <span className="ci-stack">
          <span>{sizeOf(pool)}</span>
          {pool.spec.autoscaling && <span className="row-list-type">{t('Autoscaled')}</span>}
        </span>
        <span>
          {(pool.shared || []).map((s) => (
            <Link key={s.name} className="ci-each" to={sharedLink(s.infrastructure, metadata.namespace)}>
              {s.infrastructure}
            </Link>
          ))}
          {!pool.shared?.length && <span className="row-list-muted">-</span>}
        </span>
        <span className="row-list-type">{status.message}</span>
        <span className="row-list-muted">{ago(metadata.creationTimestamp)}</span>
      </div>
    </div>
  );
};

const Names = ({ of }: { of: Array<{ name: string; to: string }> }) => (
  <p>
    {of.map(({ name, to }, i) => (
      <React.Fragment key={name}>
        {i > 0 && ', '}
        <Link to={to}>{name}</Link>
      </React.Fragment>
    ))}
    {!of.length && <span className="row-list-muted">{t('None')}</span>}
  </p>
);

// Steps is what is shared, what makes each cluster and what is set up on it, and how far each of them is.
const Steps = ({ pool }: { pool: Pool }) => {
  const { namespace } = pool.metadata;
  const shared = pool.shared || [];
  const { all, made, ready } = progress(pool);
  const planes = (stage: Stage) =>
    inOrder(pool.blueprint?.planes || [], (p) => p.dependsOn || [])
      .filter((p) => stageOf(p) === stage)
      .map((p) => ({ name: p.name, to: planeLink(p.ref.name, namespace) }));
  const card = (label: string, names: Array<{ name: string; to: string }>, n: number, of: number, what: string) => (
    <li data-step={label}>
      <div>
        <strong>{t(label)}</strong>
        <Names of={names} />
        {of > 0 && !!names.length && (
          <Badge state={{ tone: n < of ? 'progressing' : 'healthy', label: `${n} ${t('of')} ${of} ${t(what)}` }} />
        )}
      </div>
    </li>
  );
  return (
    <ol className="ci-steps">
      {card(
        'Shared',
        shared.map((s) => ({ name: s.infrastructure, to: sharedLink(s.infrastructure, namespace) })),
        shared.filter((s) => s.ready).length,
        shared.length,
        'Healthy'
      )}
      {card('Provision', planes('provision'), made, all, 'Clusters')}
      {card('Deploy', planes('deploy'), ready, all, 'Clusters')}
    </ol>
  );
};

const SharedOf = ({ pool }: { pool: Pool }) =>
  pool.shared?.length ? (
    <Section title="Shared">
      <div className="row-list ci-pool-shared">
        <Heads of={['Name', 'Status', 'Outputs']} />
        {pool.shared.map((s) => (
          <div className="row-list-row" key={s.name} data-shared={s.infrastructure}>
            <div className="row-list-main">
              <Link className="row-list-title" to={sharedLink(s.infrastructure, pool.metadata.namespace)}>
                {s.infrastructure}
              </Link>
              <span>
                <Badge
                  state={s.ready ? { tone: 'healthy', label: 'Healthy' } : { tone: 'suspended', label: 'Waiting' }}
                  title={s.message}
                />
              </span>
              <span className="row-list-code">
                {Object.entries(s.outputs || {})
                  .map(([k, v]) => `${k}: ${v}`)
                  .join(', ') || '-'}
              </span>
            </div>
          </div>
        ))}
      </div>
    </Section>
  ) : null;

const Members = ({ pool, reload }: { pool: Pool; reload: () => Promise<void> }) => (
  <Section title="Clusters">
    {pool.status.members?.length ? (
      <div className="row-list ci-pool">
        <Heads of={['Cluster', 'Number', 'Status', 'Version', 'Message']} />
        {pool.status.members.map((m) => {
          const held = heldRun(m);
          const namespace = namespaceOf(pool.metadata);
          return (
            <div className="row-list-row" key={m.name} data-member={m.name}>
              <div className="row-list-main">
                <Link className="row-list-title" to={clusterLink(m.name)}>
                  {m.name}
                </Link>
                <span>{m.index ?? '-'}</span>
                <span>
                  <Badge state={{ tone: memberTone[m.phase], label: memberLabel(m.phase) }} />
                  {m.outdated && <span className="row-list-muted ci-old">{t('Outdated')}</span>}
                </span>
                <span className="row-list-type">{versionOf(m.revision) || '-'}</span>
                <span className="row-list-type">{m.message}</span>
              </div>
              <WaitsFor
                on={
                  held
                    ? { of: 'clusters', name: m.name, namespace }
                    : { of: 'pools', name: pool.metadata.name, namespace }
                }
                runs={held ? [held] : m.operations}
                reload={reload}
              />
            </div>
          );
        })}
      </div>
    ) : (
      <div className="ci-none">
        <Translation>No clusters</Translation>
      </div>
    )}
  </Section>
);

type PoolView = 'overview' | 'template' | 'graph' | 'operations' | 'yaml';

const View = asPerson(
  (props: { pool: Pool; view: PoolView; operationName?: string; reload: () => Promise<void> } & Person) => {
    const { pool, view, operationName, reload, userInfo } = props;
    const { spec, status, metadata } = pool;
    const namespace = namespaceOf(metadata);
    const link = poolLink(metadata.name, namespace);
    const updates = replacement(pool);
    const waits = (status.requirements || []).filter((r) => !r.met);
    const [open, setOpen] = useState<'size' | 'apply' | 'delete'>();
    const [changed, setChanged] = useState<WrittenTemplate>();
    const close = () => setOpen(undefined);
    const edits = may('update', userInfo) && !metadata.deleting;
    // What somebody else saves is not read while there are changes here, so that applying these can't undo it unseen.
    const mark = useRef('');
    if (!changed) {
      mark.current = JSON.stringify(spec);
    }
    const { setup, failure } = useSetup<WrittenPool>('pools', metadata, edits, reload, mark.current);
    const template = changed || setup?.edit.spec.template;
    const own = pool.spec.template.spec.blueprintRef;
    const ref = template?.spec.blueprintRef;
    // Clusters are made on the version of the pool's own blueprint that it is on, which need not be the newest yet.
    const at = ref && !ref.revision && ref.name === own?.name ? pool.revision : ref?.revision;
    const choices = useChoices(namespace, ref && { name: ref.name, revision: at }, edits);
    const draft = setup && changed && draftOf(setup.edit.spec, changed, pool, choices.parts);
    const members = (status.members || []).length;
    return (
      <>
        <PageHeader
          breadcrumb={[{ to: '/cluster-pools', title: t('Pools') }, { title: metadata.name }]}
          title={metadata.name}
          actions={
            !metadata.deleting && (
              <>
                {edits && (
                  <Button disabled={!setup} onClick={() => setOpen('size')}>
                    <Translation>Size and Updates</Translation>
                  </Button>
                )}
                {may('delete', userInfo) && (
                  <Button onClick={() => setOpen('delete')}>
                    <Translation>Delete</Translation>
                  </Button>
                )}
                {draft && (
                  <Button type="primary" onClick={() => setOpen('apply')}>
                    <Translation>Apply Changes</Translation>
                  </Button>
                )}
              </>
            )
          }
        >
          <PoolBadge pool={pool} />
          <Replacing pool={pool} />
        </PageHeader>
        <PageTabs>
          <PageTab label="Overview" to={link} active={view === 'overview'} />
          {(edits || view === 'template') && (
            <PageTab label="Setup" to={`${link}/template`} active={view === 'template'} />
          )}
          <PageTab label="Cluster Graph" to={`${link}/graph`} active={view === 'graph'} />
          <PageTab label="Operations" to={`${link}/operations`} active={view === 'operations'} />
          <PageTab label="YAML" to={`${link}/yaml`} active={view === 'yaml'} />
        </PageTabs>
        {draft && open !== 'delete' && (
          <LeaveWarning content={leaving(draft.count)} stays={(to) => to === link || to.startsWith(`${link}/`)} />
        )}
        {status.message && view !== 'template' && (
          <div className={`op-line tone-${waits.length ? 'suspended' : 'progressing'}`}>{status.message}</div>
        )}
        {view === 'template' && (
          <>
            {draft && <Pending of={draft} onDiscard={() => askDiscard(draft.count, () => setChanged(undefined))} />}
            {setup && template ? (
              <Template
                of={{ name: metadata.name, namespace, pool, requirements: status.requirements }}
                template={template}
                choices={choices}
                changes={draft?.changes || []}
                onChange={setChanged}
              />
            ) : (
              <div className="ci-none">
                {failure || t(edits ? 'Loading' : 'You need permission to change clusters.')}
              </div>
            )}
          </>
        )}
        {view === 'graph' && <PoolMapOf pool={pool} />}
        {view === 'operations' && !operationName && (
          <PlacedOperations on={{ of: 'pools', name: metadata.name, namespace }} mayRun={may('operate', userInfo)} />
        )}
        {view === 'operations' && operationName && (
          <PlacedOperation on={{ of: 'pools', name: metadata.name, namespace }} name={operationName} />
        )}
        {view === 'yaml' && <YamlOf at={{ of: 'pools', name: metadata.name, namespace }} />}
        {view === 'overview' && (
          <>
            <div className="environment-bar">
              <dl className="op-facts ci-facts">
                <Fact label="Blueprint">
                  <OnTemplate pool={pool} />
                </Fact>
                <Fact label="Size">
                  {sizeOf(pool)}
                  {spec.autoscaling && `, ${t('Autoscaled')}`}
                </Fact>
                <Fact label="Update Strategy">
                  {updates.byHand
                    ? t('On Delete')
                    : [
                        t('Rolling Update'),
                        ...updates.bounds.map((b) => `${t('at most')} ${b.value} ${t(b.label)}`),
                      ].join(', ')}
                </Fact>
                <Fact label="Clusters with Data">{t(spec.deleteData ? 'Deleted' : 'Kept')}</Fact>
                {spec.maxHeldReplicas !== undefined && (
                  <Fact label="Maximum Held Clusters">{spec.maxHeldReplicas}</Fact>
                )}
                {(status.requirements || []).map((r) => (
                  <Fact key={`${r.revision}/${r.name}`} label="Requires">
                    <Requires pool={pool} r={r} />
                  </Fact>
                ))}
                {status.lastScaleTime && <Fact label="Last Scaled">{ago(status.lastScaleTime)}</Fact>}
                <Metrics pool={pool} />
              </dl>
            </div>
            <Steps pool={pool} />
            <SharedOf pool={pool} />
            <Members pool={pool} reload={reload} />
            <LifecycleOperations
              of={spec.operations}
              written={setup && (setup.edit.spec.operations || [])}
              labels={setup?.edit.spec.template.labels}
              onSave={setup && ((operations) => setup.save({ ...setup.edit.spec, operations }))}
            />
          </>
        )}
        {open === 'size' && setup && (
          <SizeDialog
            spec={setup.edit.spec}
            now={{ desired: status.desiredReplicas, outdated: status.outdatedReplicas || 0 }}
            mayDelete={may('delete', userInfo)}
            onSave={setup.save}
            onClose={close}
          />
        )}
        {open === 'apply' && setup && draft && (
          <ApplyDialog
            pool={pool}
            of={draft}
            mayDelete={may('delete', userInfo)}
            onApply={() =>
              setup.save({ ...setup.edit.spec, template: draft.template }).then(() => setChanged(undefined))
            }
            onClose={close}
          />
        )}
        {open === 'delete' && (
          <DeleteSetup of="pools" metadata={metadata} list="/cluster-pools" onClose={close}>
            {!members
              ? t('The pool has no clusters.')
              : members === 1
              ? t('Its cluster and everything on it will be deleted.')
              : say('All {{count}} clusters and everything on them will be deleted.', { count: members })}
          </DeleteSetup>
        )}
      </>
    );
  }
);

// ClusterPoolDetail is one pool: its size, its clusters and what they are made with.
export const ClusterPoolDetail = (props: {
  match: { params: { namespace: string; name: string; view?: PoolView; operationName?: string } };
}) => {
  const { namespace, name, view, operationName } = props.match.params;
  return (
    <Loaded key={`${namespace}/${name}`} of={`pool/${namespace}/${name}`} load={() => getPool(namespace, name)}>
      {(pool, reload) => <View pool={pool} view={view || 'overview'} operationName={operationName} reload={reload} />}
    </Loaded>
  );
};

const PoolList = asPerson(({ pools, userInfo }: { pools: Pool[] } & Person) => {
  const [adding, setAdding] = useState(false);
  return (
    <>
      <ListTitle
        title="Clusters"
        extButtons={[
          may('create', userInfo) && (
            <Button key="new" type="primary" onClick={() => setAdding(true)}>
              <Translation>New Pool</Translation>
            </Button>
          ),
        ]}
      />
      <ClusterTabs active="pools" />
      {adding && <NewPool pools={pools} onClose={() => setAdding(false)} />}
      {pools.length ? (
        <div className="row-list ci-pools">
          <div className="row-list-head">
            {['Pool', 'Status', 'Blueprint', 'Size', 'Shared', 'Message', 'Created'].map((h) => (
              <span key={h}>
                <Translation>{h}</Translation>
              </span>
            ))}
          </div>
          {pools.map((p) => (
            <Row key={`${p.metadata.namespace}/${p.metadata.name}`} pool={p} />
          ))}
        </div>
      ) : (
        <Empty message={<Translation>No pools yet</Translation>} />
      )}
    </>
  );
});

// ClusterPools lists the pools.
export const ClusterPools = () => (
  <Loaded of="pools" load={listPools}>
    {({ pools }) => <PoolList pools={pools} />}
  </Loaded>
);
