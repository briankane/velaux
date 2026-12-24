import { Button, Dialog, Form, Message, Radio, Select } from '@alifd/next';
import { Link } from 'dva/router';
import React, { useEffect, useState } from 'react';

import { getFleetCluster, listClusterBlueprints, setClusterBlueprint } from '../../api/clusterInfra';
import { PageHeader } from '../../components/PageHeader';
import { PageTab, PageTabs } from '../../components/PageTabs';
import { PropertyList } from '../../components/RowList';
import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import { locale } from '../../utils/locale';
import { ago } from '../Operations/model';
import { OnBlueprint } from './clusters';
import { ClusterMapOf, ResourceMapOf } from './map';
import { blueprintLink, clusterLink, clusterState, inOrder, planeTone, rolloutLink, unmet, versionOf } from './model';
import { Badge, Fact, Loaded, PlaneGraph, Section, t, Tag } from './shared';
import type { Blueprint, ClusterPlaneStatus, FleetCluster, RequirementStatus } from './types';

// BlueprintDialog chooses a cluster's blueprint, and whether rollouts may move it.
const BlueprintDialog = (props: { c: FleetCluster; onClose: () => void; onSaved: () => void }) => {
  const { c, onClose, onSaved } = props;
  const was = c.spec.blueprintRef;
  const [blueprints, setBlueprints] = useState<Blueprint[]>([]);
  const [name, setName] = useState(was?.name || '');
  const [pin, setPin] = useState(!!was?.revision);
  const [revision, setRevision] = useState(was?.revision || c.status.assignedBlueprint?.revision);
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    listClusterBlueprints().then((r) => setBlueprints(r?.blueprints || []));
  }, []);
  const picked = blueprints.find((b) => b.metadata.name === name);
  const at = was?.revision || c.status.assignedBlueprint?.revision;
  const moves = pin && !!revision && (name !== was?.name || revision !== at);
  const save = () => {
    setSaving(true);
    setClusterBlueprint(c.metadata.name, name ? { name, revision: pin ? revision : undefined } : undefined)
      .then(() => {
        Message.success(t('Saved'));
        onSaved();
      })
      .catch((e: any) => Message.error(e?.Message || t('The hub refused the change')))
      .finally(() => setSaving(false));
  };
  return (
    <Dialog
      v2
      visible
      width={520}
      title={`${t('Blueprint for')} ${c.alias || c.metadata.name}`}
      locale={locale().Dialog}
      onClose={onClose}
      onCancel={onClose}
      onOk={save}
      okProps={{ children: t('Save'), loading: saving, disabled: pin && !revision }}
    >
      <Form labelAlign="top" className="ci-dialog">
        <Form.Item label={t('Blueprint')}>
          <Select
            value={name}
            style={{ width: '100%' }}
            dataSource={[
              { value: '', label: t('None') },
              ...blueprints.map((b) => ({ value: b.metadata.name, label: b.metadata.name })),
            ]}
            onChange={(v: string) => {
              setName(v);
              setRevision(undefined);
            }}
          />
        </Form.Item>
        {name && (
          <Form.Item label={t('Version')}>
            <Radio.Group value={pin ? 'pin' : 'follow'} onChange={(v: any) => setPin(v === 'pin')} direction="ver">
              <Radio value="follow">
                <Translation>Follow Rollouts</Translation>
                <small>{t('It stays on its version until a rollout moves it')}</small>
              </Radio>
              <Radio value="pin">
                <Translation>Pin a Version</Translation>
                <small>{t('Rollouts leave it where it is')}</small>
              </Radio>
            </Radio.Group>
            {pin && (
              <Select
                value={revision}
                className="ci-pin"
                placeholder={t('Version')}
                dataSource={(picked?.revisions || []).map((r) => ({ value: r.name, label: r.version }))}
                onChange={(v: string) => setRevision(v)}
                aria-label="Version"
              />
            )}
          </Form.Item>
        )}
      </Form>
      {moves && (
        <div className="op-notice tone-suspended">
          <Translation>
            The cluster moves as soon as this is saved, with no rollout to check it or put it back.
          </Translation>
        </div>
      )}
    </Dialog>
  );
};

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

// Requirements are the clusters this one needs, and whether each is as it has to be.
const Requirements = ({ requires }: { requires: RequirementStatus[] }) => (
  <Section title="Requires">
    <div className="row-list ci-requires">
      <div className="row-list-head">
        {['Name', 'Blueprint', 'Version', 'Status', 'Clusters', 'Message'].map((h) => (
          <span key={h}>
            <Translation>{h}</Translation>
          </span>
        ))}
      </div>
      {requires.map((r) => (
        <div className="row-list-row" key={r.name} data-requires={r.name}>
          <div className="row-list-main">
            <span className="row-list-title">{r.name}</span>
            <Link to={blueprintLink(r.blueprint)}>{r.blueprint}</Link>
            <span className="row-list-code">{r.version}</span>
            <span>
              <StatusBadge tone={r.met ? 'healthy' : 'suspended'} label={t(r.met ? 'Met' : 'Waiting')} />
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
      ))}
    </div>
  </Section>
);

type ClusterView = 'overview' | 'graph' | 'resources';

const View = ({ c, view, reload }: { c: FleetCluster; view: ClusterView; reload: () => void }) => {
  const [editing, setEditing] = useState(false);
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
        breadcrumb={[{ to: '/clusters', title: 'Clusters' }, { title: c.metadata.name }]}
        title={c.alias || c.metadata.name}
        actions={
          <Button onClick={() => setEditing(true)}>
            <Translation>Change Blueprint</Translation>
          </Button>
        }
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
        <div key={r.name} className="op-line tone-suspended">
          <Translation>Waiting for</Translation> <strong>{r.blueprint}</strong> {r.version}: {r.message}
        </div>
      ))}
      {rollout && (
        <div className="op-line tone-progressing">
          <Translation>Moving to</Translation> <strong>{versionOf(rollout.to)}</strong>{' '}
          <Translation>in the rollout</Translation> <Link to={rolloutLink(rollout.name)}>{rollout.name}</Link>
        </div>
      )}
      {c.status.connection !== 'Connected' && (
        <div className="op-line tone-failed">
          {(conditions || []).find((x) => x.type === 'Connected')?.message}.{' '}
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
            {planes.length ? (
              <div className="row-list ci-planes">
                <PlaneGraph
                  planes={planes}
                  status={c.status.planes}
                  selected={picked}
                  onPick={(n) => setPicked(n === picked ? undefined : n)}
                />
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
                <Translation>No blueprint sets this cluster up yet.</Translation>
              </div>
            )}
          </Section>
          {!!c.status.requires?.length && <Requirements requires={c.status.requires} />}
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
      {editing && (
        <BlueprintDialog
          c={c}
          onClose={() => setEditing(false)}
          onSaved={() => {
            setEditing(false);
            reload();
          }}
        />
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
