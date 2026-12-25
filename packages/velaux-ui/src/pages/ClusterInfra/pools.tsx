import { Button, Dialog, Form, Message, NumberPicker } from '@alifd/next';
import { connect } from 'dva';
import { Link } from 'dva/router';
import React, { useState } from 'react';

import type { LoginUserInfo } from '@velaux/data';

import { getPool, listPools, scalePool } from '../../api/clusterInfra';
import Empty from '../../components/Empty';
import { ListTitle } from '../../components/ListTitle';
import { PageHeader } from '../../components/PageHeader';
import { PageTab, PageTabs } from '../../components/PageTabs';
import Permission from '../../components/Permission';
import type { Tone } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import { locale } from '../../utils/locale';
import { checkPermission } from '../../utils/permission';
import { ago } from '../Operations/model';
import { ClusterTabs } from './clusters';
import { PoolMapOf } from './map';
import {
  blueprintLink,
  clusterLink,
  memberLabel,
  memberTone,
  namespaceOf,
  placeLink,
  poolLink,
  replacement,
  sharedLink,
  versionOf,
} from './model';
import { Badge, Fact, Loaded, Section, t, Tag } from './shared';
import type { Pool, RequirementStatus } from './types';
import { YamlOf } from './yaml';

const Scale = (props: { pool: Pool; userInfo?: LoginUserInfo; onClose: () => void; onSaved: () => void }) => {
  const { pool, userInfo, onClose, onSaved } = props;
  // A smaller size deletes clusters, now or later.
  const mayShrink = checkPermission({ resource: 'cluster:*', action: 'delete' }, '', userInfo);
  const auto = pool.spec.autoscaling;
  const [replicas, setReplicas] = useState(pool.spec.replicas ?? pool.status.desiredReplicas);
  const [min, setMin] = useState(auto?.minReplicas || 0);
  const [max, setMax] = useState(auto?.maxReplicas || 0);
  const [saving, setSaving] = useState(false);
  // fewest is the fewest clusters the pool may be left with.
  const fewest = auto ? max : replicas;
  const removed = pool.status.desiredReplicas - fewest;
  const save = () => {
    setSaving(true);
    scalePool(namespaceOf(pool.metadata), pool.metadata.name, auto ? { min, max } : { replicas })
      .then(() => {
        Message.success(t('Saved'));
        onSaved();
      })
      .catch((e: any) => Message.error(e?.Message || t('Could not save the change')))
      .finally(() => setSaving(false));
  };
  return (
    <Dialog
      v2
      visible
      width={440}
      title={`${t(auto ? 'Limits for' : 'Scale')} ${pool.metadata.name}`}
      locale={locale().Dialog}
      onClose={onClose}
      onCancel={onClose}
      onOk={save}
      okProps={{ children: t('Save'), loading: saving, disabled: !!auto && min > max }}
    >
      <Form labelAlign="top" className="ci-dialog ci-scale">
        {auto ? (
          <>
            <Form.Item label={t('Fewest Clusters')}>
              <NumberPicker min={mayShrink ? 1 : auto.minReplicas} value={min} onChange={(v: number) => setMin(v)} />
            </Form.Item>
            <Form.Item label={t('Most Clusters')}>
              <NumberPicker min={mayShrink ? 1 : auto.maxReplicas} value={max} onChange={(v: number) => setMax(v)} />
            </Form.Item>
          </>
        ) : (
          <Form.Item label={t('Clusters')}>
            <NumberPicker
              min={mayShrink ? 0 : pool.spec.replicas}
              value={replicas}
              onChange={(v: number) => setReplicas(v)}
            />
          </Form.Item>
        )}
      </Form>
      {!mayShrink && (
        <div className="op-notice tone-neutral">
          <Translation>You need permission to delete clusters to make a pool smaller.</Translation>
        </div>
      )}
      {mayShrink && removed > 0 && (
        <div className="op-notice tone-suspended">
          {removed}{' '}
          {t(removed === 1 ? 'cluster will be deleted with its data.' : 'clusters will be deleted with their data.')}
        </div>
      )}
    </Dialog>
  );
};

const ScaleDialog = connect((store: any) => ({ userInfo: store.user?.userInfo }))(Scale);

// poolState is how many of a pool's clusters are ready.
const poolState = ({ status }: Pool): { tone: Tone; label: string } =>
  status.readyReplicas < status.desiredReplicas
    ? { tone: 'progressing', label: `${status.readyReplicas} ${t('of')} ${status.desiredReplicas} ${t('Ready')}` }
    : status.desiredReplicas
    ? { tone: 'healthy', label: `${status.readyReplicas} ${t('Ready')}` }
    : { tone: 'neutral', label: 'Empty' };

const Replacing = ({ pool }: { pool: Pool }) => {
  const { left } = replacement(pool);
  return left ? <Badge state={{ ...left, label: `${pool.status.outdatedReplicas} ${t(left.label)}` }} /> : null;
};

const sizeOf = ({ spec }: Pool) =>
  spec.autoscaling ? `${spec.autoscaling.minReplicas} ${t('to')} ${spec.autoscaling.maxReplicas}` : spec.replicas;

const OnTemplate = ({ pool }: { pool: Pool }) => {
  const ref = pool.spec.template.spec.blueprintRef;
  return ref ? (
    <span>
      <Link to={blueprintLink(ref.name, pool.metadata.namespace)}>{ref.name}</Link> {versionOf(ref.revision)}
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
          <Link to={placeLink(c, pool.metadata.namespace)}>{c.name}</Link> {versionOf(c.revision)}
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
          <Badge state={poolState(pool)} />
          <Replacing pool={pool} />
        </span>
        <OnTemplate pool={pool} />
        <span className="ci-stack">
          <span>{sizeOf(pool)}</span>
          {pool.spec.autoscaling && <span className="row-list-type">{t('Autoscaled')}</span>}
        </span>
        <span>
          {(status.requirements || []).map((r) => (
            <Requires key={`${r.revision}/${r.name}`} pool={pool} r={r} />
          ))}
          {!status.requirements?.length && <span className="row-list-muted">-</span>}
        </span>
        <span className="row-list-type">{status.message}</span>
        <span className="row-list-muted">{ago(metadata.creationTimestamp)}</span>
      </div>
    </div>
  );
};

const Members = ({ pool }: { pool: Pool }) => (
  <Section title="Clusters">
    {pool.status.members?.length ? (
      <div className="row-list ci-pool">
        <div className="row-list-head">
          {['Cluster', 'Number', 'Status', 'Uses', 'Message'].map((h) => (
            <span key={h}>
              <Translation>{h}</Translation>
            </span>
          ))}
        </div>
        {pool.status.members.map((m) => (
          <div className="row-list-row" key={m.name} data-member={m.name}>
            <div className="row-list-main">
              {m.phase === 'Creating' ? (
                <span className="row-list-title">{m.name}</span>
              ) : (
                <Link className="row-list-title" to={clusterLink(m.name)}>
                  {m.name}
                </Link>
              )}
              <span>{m.index ?? '-'}</span>
              <span>
                <Badge state={{ tone: memberTone[m.phase], label: memberLabel(m.phase) }} />
                {m.outdated && <span className="row-list-muted ci-old">{t('Outdated')}</span>}
              </span>
              <span>
                {(m.requires || []).map((x) => (
                  <Link key={x} className="ci-each" to={sharedLink(x, pool.metadata.namespace)}>
                    {x}
                  </Link>
                ))}
                {!m.requires?.length && <span className="row-list-muted">-</span>}
              </span>
              <span className="row-list-type">{m.message}</span>
            </div>
          </div>
        ))}
      </div>
    ) : (
      <div className="ci-none">
        <Translation>No clusters</Translation>
      </div>
    )}
  </Section>
);

type PoolView = 'overview' | 'graph' | 'yaml';

const View = ({ pool, view, reload }: { pool: Pool; view: PoolView; reload: () => void }) => {
  const [scaling, setScaling] = useState(false);
  const { spec, status, metadata } = pool;
  const namespace = namespaceOf(metadata);
  const link = poolLink(metadata.name, namespace);
  const updates = replacement(pool);
  const waits = (status.requirements || []).filter((r) => !r.met);
  return (
    <>
      <PageHeader
        breadcrumb={[{ to: '/cluster-pools', title: t('Pools') }, { title: metadata.name }]}
        title={metadata.name}
        actions={
          <Permission request={{ resource: 'cluster:*', action: 'update' }} project="">
            <Button onClick={() => setScaling(true)}>
              <Translation>{spec.autoscaling ? 'Change Limits' : 'Scale'}</Translation>
            </Button>
          </Permission>
        }
      >
        <Badge state={poolState(pool)} />
        <Replacing pool={pool} />
      </PageHeader>
      <PageTabs>
        <PageTab label="Overview" to={link} active={view === 'overview'} />
        <PageTab label="Cluster Graph" to={`${link}/graph`} active={view === 'graph'} />
        <PageTab label="YAML" to={`${link}/yaml`} active={view === 'yaml'} />
      </PageTabs>
      {status.message && (
        <div className={`op-line tone-${waits.length ? 'suspended' : 'progressing'}`}>{status.message}</div>
      )}
      {view === 'graph' && <PoolMapOf pool={pool} />}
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
              {(status.requirements || []).map((r) => (
                <Fact key={`${r.revision}/${r.name}`} label="Requires">
                  <Requires pool={pool} r={r} />
                </Fact>
              ))}
              {status.lastScaleTime && <Fact label="Last Scaled">{ago(status.lastScaleTime)}</Fact>}
              <Metrics pool={pool} />
            </dl>
          </div>
          <Members pool={pool} />
        </>
      )}
      {scaling && (
        <ScaleDialog
          pool={pool}
          onClose={() => setScaling(false)}
          onSaved={() => {
            setScaling(false);
            reload();
          }}
        />
      )}
    </>
  );
};

// ClusterPoolDetail is one pool: its size, its clusters and what they require.
export const ClusterPoolDetail = (props: {
  match: { params: { namespace: string; name: string; view?: PoolView } };
}) => {
  const { namespace, name, view } = props.match.params;
  return (
    <Loaded key={`${namespace}/${name}`} of={`pool/${namespace}/${name}`} load={() => getPool(namespace, name)}>
      {(pool, reload) => <View pool={pool} view={view || 'overview'} reload={reload} />}
    </Loaded>
  );
};

// ClusterPools lists the pools.
export const ClusterPools = () => (
  <div>
    <ListTitle title="Clusters" />
    <ClusterTabs active="pools" />
    <Loaded of="pools" load={listPools}>
      {({ pools }) =>
        pools.length ? (
          <div className="row-list ci-pools">
            <div className="row-list-head">
              {['Pool', 'Status', 'Blueprint', 'Size', 'Requires', 'Message', 'Created'].map((h) => (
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
        )
      }
    </Loaded>
  </div>
);
