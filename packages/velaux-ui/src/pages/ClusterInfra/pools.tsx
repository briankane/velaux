import { Button, Dialog, Form, Message, NumberPicker } from '@alifd/next';
import { connect } from 'dva';
import { Link } from 'dva/router';
import React, { useState } from 'react';

import type { LoginUserInfo } from '@velaux/data';

import { listPools, scalePool } from '../../api/clusterInfra';
import Empty from '../../components/Empty';
import { ListTitle } from '../../components/ListTitle';
import Permission from '../../components/Permission';
import { Translation } from '../../components/Translation';
import { locale } from '../../utils/locale';
import { checkPermission } from '../../utils/permission';
import { ago } from '../Operations/model';
import { ClusterTabs } from './clusters';
import {
  blueprintLink,
  clusterLink,
  memberLabel,
  memberTone,
  namespaceOf,
  placeLink,
  replacement,
  sharedLink,
  versionOf,
} from './model';
import { Badge, Fact, Loaded, t, Tag } from './shared';
import type { Pool } from './types';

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

const PoolCard = ({ pool, reload }: { pool: Pool; reload: () => void }) => {
  const [scaling, setScaling] = useState(false);
  const { spec, status, metadata } = pool;
  const ref = spec.template.spec.blueprintRef;
  const updates = replacement(pool);
  const short = status.readyReplicas < status.desiredReplicas;
  return (
    <div className="row-list ci-pool" data-pool={metadata.name}>
      <div className="op-cluster-head">
        <span>{metadata.name}</span>
        <Badge
          state={
            short
              ? {
                  tone: 'progressing',
                  label: `${status.readyReplicas} ${t('of')} ${status.desiredReplicas} ${t('Ready')}`,
                }
              : status.desiredReplicas
              ? { tone: 'healthy', label: `${status.readyReplicas} ${t('Ready')}` }
              : { tone: 'neutral', label: 'Empty' }
          }
        />
        {updates.left && (
          <Badge state={{ ...updates.left, label: `${status.outdatedReplicas} ${t(updates.left.label)}` }} />
        )}
        <span className="ci-end">
          <Permission request={{ resource: 'cluster:*', action: 'update' }} project="">
            <Button size="small" onClick={() => setScaling(true)}>
              <Translation>{spec.autoscaling ? 'Change Limits' : 'Scale'}</Translation>
            </Button>
          </Permission>
        </span>
      </div>
      <dl className="op-facts ci-facts">
        <Fact label="Blueprint">
          {ref ? (
            <>
              <Link to={blueprintLink(ref.name)}>{ref.name}</Link> {versionOf(ref.revision)}
            </>
          ) : (
            '-'
          )}
        </Fact>
        <Fact label="Size">
          {spec.autoscaling
            ? `${spec.autoscaling.minReplicas} ${t('to')} ${spec.autoscaling.maxReplicas}, ${t('Autoscaled')}`
            : spec.replicas}
        </Fact>
        <Fact label="Update Strategy">
          {updates.byHand
            ? t('On Delete')
            : [t('Rolling Update'), ...updates.bounds.map((b) => `${t('at most')} ${b.value} ${t(b.label)}`)].join(
                ', '
              )}
        </Fact>
        {(status.requirements || []).map((r) => (
          <Fact key={`${r.revision}/${r.name}`} label="Requires">
            {r.clusters?.length ? (
              r.clusters.map((c) => (
                <span key={c.name} className="ci-each">
                  <Link to={placeLink(c, metadata.namespace)}>{c.name}</Link> {versionOf(c.revision)}
                </span>
              ))
            ) : (
              <>
                <Link to={blueprintLink(r.blueprint, metadata.namespace)}>{r.blueprint}</Link> {r.version}
              </>
            )}
            {!r.met && <Tag title={r.message}>{t('Waiting')}</Tag>}
          </Fact>
        ))}
        <Fact label="Last Scaled">{ago(status.lastScaleTime)}</Fact>
        {(status.metrics || []).map((m) => (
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
      </dl>
      {status.message && <p className="ci-message">{status.message}</p>}
      {!!status.members?.length && (
        <div className="row-list-head">
          {['Cluster', 'Number', 'Status', 'Message'].map((h) => (
            <span key={h}>
              <Translation>{h}</Translation>
            </span>
          ))}
        </div>
      )}
      {(status.members || []).map((m) => (
        <div className="row-list-row" key={m.name}>
          <div className="row-list-main">
            <span className="ci-stack">
              {m.phase === 'Creating' ? (
                <span className="row-list-title">{m.name}</span>
              ) : (
                <Link className="row-list-title" to={clusterLink(m.name)}>
                  {m.name}
                </Link>
              )}
              {!!m.requires?.length && (
                <span className="row-list-type">
                  <Translation>Uses</Translation>{' '}
                  {m.requires.map((x) => (
                    <Link key={x} className="ci-each" to={sharedLink(x, metadata.namespace)}>
                      {x}
                    </Link>
                  ))}
                </span>
              )}
            </span>
            <span>{m.index ?? '-'}</span>
            <span>
              <Badge state={{ tone: memberTone[m.phase], label: memberLabel(m.phase) }} />
              {m.outdated && <span className="row-list-muted ci-old">{t('Outdated')}</span>}
            </span>
            <span className="row-list-type">{m.message}</span>
          </div>
        </div>
      ))}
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
    </div>
  );
};

// ClusterPools lists the pools, each with its clusters.
export const ClusterPools = () => (
  <div>
    <ListTitle title="Clusters" />
    <ClusterTabs active="pools" />
    <Loaded of="pools" load={listPools}>
      {({ pools }, reload) =>
        pools.length ? (
          pools.map((p) => <PoolCard key={`${p.metadata.namespace}/${p.metadata.name}`} pool={p} reload={reload} />)
        ) : (
          <Empty message={<Translation>No pools yet</Translation>} />
        )
      }
    </Loaded>
  </div>
);
