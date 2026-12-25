import { Button, Select } from '@alifd/next';
import { Link } from 'dva/router';
import yaml from 'js-yaml';
import React, { useState } from 'react';

import { getClusterBlueprint, listClusterBlueprints } from '../../api/clusterInfra';
import { DiffEditor } from '../../components/DiffEditor';
import Empty from '../../components/Empty';
import { ListTitle } from '../../components/ListTitle';
import { PageHeader } from '../../components/PageHeader';
import { PageTab, PageTabs } from '../../components/PageTabs';
import Permission from '../../components/Permission';
import { Translation } from '../../components/Translation';
import { ago } from '../Operations/model';
import { MapOf } from './map';
import { blueprintTree } from './maps';
import {
  blueprintLink,
  clusterLink,
  healthTone,
  inOrder,
  planeLink,
  rolloutLink,
  settingsNamed,
  spreadOf,
  versionOf,
} from './model';
import { PlaneVersions } from './planes';
import { Loaded, PlaneGraph, Section, t, Tag } from './shared';
import { StartRollout } from './start';
import type { Blueprint, BlueprintSpec } from './types';

export const BlueprintTabs = (props: { active: 'blueprints' | 'planes' }) => (
  <>
    <ListTitle
      title="Cluster Blueprints"
      subTitle="What the Platform sets up in every cluster, published as versions"
    />
    <PageTabs>
      <PageTab label="Blueprints" to="/cluster-blueprints" active={props.active === 'blueprints'} />
      <PageTab label="Planes" to="/cluster-planes" active={props.active === 'planes'} />
    </PageTabs>
  </>
);

// Spread shows how far a blueprint's newest version has got, as a bar of the clusters on each.
const Spread = ({ b }: { b: Blueprint }) => {
  const total = b.clusters.length;
  if (!total) {
    return <span className="row-list-muted">{t('No clusters')}</span>;
  }
  return (
    <span className="ci-spread">
      <span className="ci-spread-bar">
        {spreadOf(b).map(({ revision, clusters }, i) => (
          <i key={i} className={revision ? `shade-${Math.min(i, 3)}` : 'none'} style={{ flex: clusters.length }} />
        ))}
      </span>
      <span className="ci-spread-key">
        {spreadOf(b).map(({ revision, clusters }, i) => (
          <span key={i}>
            <i className={revision ? `shade-${Math.min(i, 3)}` : 'none'} />
            {versionOf(revision?.name) || t('Not on It Yet')} <strong>{clusters.length}</strong>
          </span>
        ))}
      </span>
    </span>
  );
};

export const ClusterBlueprints = () => (
  <div>
    <BlueprintTabs active="blueprints" />
    <Loaded of="blueprints" load={listClusterBlueprints}>
      {({ blueprints }) =>
        blueprints.length ? (
          <div className="row-list ci-blueprints">
            <div className="row-list-head">
              {['Blueprint', 'Newest', 'Planes', 'Clusters by Version', 'Published'].map((h) => (
                <span key={h}>
                  <Translation>{h}</Translation>
                </span>
              ))}
            </div>
            {blueprints.map((b) => {
              const newest = b.revisions[0];
              return (
                <div className="row-list-row" key={`${b.metadata.namespace}/${b.metadata.name}`}>
                  <div className="row-list-main">
                    <span className="ci-stack">
                      <Link className="row-list-title" to={blueprintLink(b.metadata.name, b.metadata.namespace)}>
                        {b.metadata.name}
                      </Link>
                      <span className="row-list-type">{newest?.spec.description}</span>
                    </span>
                    <span>{versionOf(newest?.name) || '-'}</span>
                    <span className="op-chips">
                      {inOrder(newest?.spec.planes || [], (p) => p.dependsOn || []).map((p) => (
                        <Tag key={p.name}>{`${p.name} ${versionOf(p.ref.revision)}`}</Tag>
                      ))}
                    </span>
                    <Spread b={b} />
                    <span className="row-list-muted">{ago(newest?.created)}</span>
                  </div>
                </div>
              );
            })}
          </div>
        ) : (
          <Empty
            message={<Translation>No blueprints yet: the Platform publishes them as ClusterBlueprints</Translation>}
          />
        )
      }
    </Loaded>
  </div>
);

const comparable = (spec: BlueprintSpec, before?: BlueprintSpec) =>
  yaml.dump(settingsNamed(spec, before), { noRefs: true });

const BlueprintView = ({ b }: { b: Blueprint }) => {
  const [at, setAt] = useState(b.revisions[0]?.name);
  const [against, setAgainst] = useState<string>();
  const [starting, setStarting] = useState(false);
  const revision = b.revisions.find((r) => r.name === at) || b.revisions[0];
  const other = b.revisions.find((r) => r.name === against);
  const behind = b.clusters.filter((c) => c.revision !== b.latest && !c.pinned).length;
  const options = b.revisions.map((r) => ({ value: r.name, label: versionOf(r.name) }));
  return (
    <>
      <PageHeader
        breadcrumb={[{ to: '/cluster-blueprints', title: t('Cluster Blueprints') }, { title: b.metadata.name }]}
        title={b.metadata.name}
        description={revision?.spec.description}
        actions={
          <Permission request={{ resource: 'cluster:*', action: 'update' }} project="">
            <Button type="primary" onClick={() => setStarting(true)} disabled={!b.revisions.length}>
              <Translation>Start Rollout</Translation>
            </Button>
          </Permission>
        }
      >
        <Tag>{`${t('Newest')}: ${versionOf(b.latest)}`}</Tag>
      </PageHeader>
      {behind > 0 && (
        <div className={`op-line tone-${b.rollout ? 'progressing' : 'suspended'}`}>
          {behind} {t(behind === 1 ? 'cluster is' : 'clusters are')} <Translation>not on</Translation>{' '}
          {versionOf(b.latest)}{' '}
          {b.rollout ? (
            <>
              {t(behind === 1 ? 'yet. It is being moved by' : 'yet. They are being moved by')}{' '}
              <Link to={rolloutLink(b.rollout, b.metadata.namespace)}>{b.rollout}</Link>.
            </>
          ) : (
            t(behind === 1 ? 'yet. A rollout moves it.' : 'yet. A rollout moves them.')
          )}
        </div>
      )}
      <Section
        title={other ? 'Changes' : 'Planes'}
        aside={
          <span className="ci-section-aside">
            <Select
              value={revision?.name}
              dataSource={options}
              onChange={(v: string) => setAt(v)}
              aria-label="Version"
            />
            <Select
              value={against}
              hasClear
              placeholder={t('Compare With')}
              dataSource={options.filter((o) => o.value !== revision?.name)}
              onChange={(v: string) => setAgainst(v || undefined)}
              aria-label="Compare With"
            />
          </span>
        }
      >
        {other && revision ? (
          <div className="row-list">
            <div id="ci-diff" className="ci-diff" />
            <DiffEditor id="ci-diff" base={comparable(other.spec)} target={comparable(revision.spec, other.spec)} />
          </div>
        ) : (
          <div className="row-list ci-blueprint-planes">
            <PlaneGraph key={revision?.name} planes={revision?.spec.planes || []} />
            <div className="row-list-head">
              {['Plane', 'Version', 'After', 'Settings'].map((h) => (
                <span key={h}>
                  <Translation>{h}</Translation>
                </span>
              ))}
            </div>
            {inOrder(revision?.spec.planes || [], (p) => p.dependsOn || []).map((p) => (
              <div className="row-list-row" key={p.name}>
                <div className="row-list-main">
                  <span className="ci-stack">
                    <Link className="row-list-title" to={planeLink(p.ref.name, b.metadata.namespace)}>
                      {p.name}
                    </Link>
                    {p.ref.name !== p.name && <span className="row-list-type">{p.ref.name}</span>}
                  </span>
                  <span>{versionOf(p.ref.revision) || t('Newest')}</span>
                  <span>{p.dependsOn?.join(', ') || <span className="row-list-muted">-</span>}</span>
                  <span className="row-list-code">
                    {Object.keys(p.settings || {}).join(', ') || <span className="row-list-muted">-</span>}
                  </span>
                </div>
              </div>
            ))}
          </div>
        )}
      </Section>
      {revision && !!(revision.spec.requires?.length || b.requiredBy?.length) && (
        <Section title="Works With">
          <div className="ci-works-with">
            <MapOf root={blueprintTree(b, revision)} nodesep={36} />
          </div>
          <div className="row-list ci-blueprint-requires">
            <div className="row-list-head">
              {['Blueprint', 'Direction', 'Version', 'Same Labels', 'Clusters'].map((h) => (
                <span key={h}>
                  <Translation>{h}</Translation>
                </span>
              ))}
            </div>
            {(revision.spec.requires || []).map((q) => (
              <div className="row-list-row" key={q.name}>
                <div className="row-list-main">
                  <Link className="row-list-title" to={blueprintLink(q.blueprint, b.metadata.namespace)}>
                    {q.blueprint}
                  </Link>
                  <span>
                    <Translation>Required, as</Translation> <strong>{q.name}</strong>
                  </span>
                  <span className="row-list-code">{q.version}</span>
                  <span>{q.sameLabels?.join(', ') || <span className="row-list-muted">-</span>}</span>
                  <span>{t(q.use === 'all' ? 'Every one that matches' : 'The one that matches')}</span>
                </div>
              </div>
            ))}
            {(b.requiredBy || []).map((q) => (
              <div className="row-list-row" key={`${q.blueprint}/${q.version}`}>
                <div className="row-list-main">
                  <Link className="row-list-title" to={blueprintLink(q.blueprint, b.metadata.namespace)}>
                    {q.blueprint}
                  </Link>
                  <span>
                    <Translation>Requires this one</Translation>
                  </span>
                  <span className="row-list-code">{q.version}</span>
                  <span className="row-list-muted">-</span>
                  <span>
                    {q.clusters} {t(q.clusters === 1 ? 'cluster relies on it' : 'clusters rely on it')}
                  </span>
                </div>
              </div>
            ))}
          </div>
        </Section>
      )}
      <Section title="Plane Versions">
        <PlaneVersions b={b} at={revision?.name} onPick={setAt} />
      </Section>
      <Section title="Clusters">
        {b.clusters.length ? (
          <div className="ci-versions">
            {spreadOf(b).map(({ revision: r, clusters }) => (
              <div key={r?.name || ''} className="op-panel">
                <div className="ci-versions-head">
                  <strong>{versionOf(r?.name) || t('Not on It Yet')}</strong>
                  {r && r.name === b.latest && <Tag>{t('Newest')}</Tag>}
                  {r && <span className="row-list-muted">{ago(r.created)}</span>}
                </div>
                <span className="op-chips">
                  {clusters.map((c) => (
                    <Link
                      key={c.name}
                      to={clusterLink(c.name)}
                      className={`component-env tone-${healthTone[c.health || ''] || 'neutral'}`}
                      title={c.pinned ? t('Pinned: rollouts leave it where it is') : c.health && t(c.health)}
                    >
                      <span className="status-dot" />
                      {c.name}
                      {c.pinned && ` · ${t('Pinned')}`}
                    </Link>
                  ))}
                  {!clusters.length && <span className="row-list-muted">{t('No clusters yet')}</span>}
                </span>
              </div>
            ))}
          </div>
        ) : (
          <div className="ci-none">
            <Translation>No cluster uses this blueprint yet.</Translation>
          </div>
        )}
      </Section>
      {starting && <StartRollout b={b} onClose={() => setStarting(false)} />}
    </>
  );
};

export const ClusterBlueprintDetail = (props: { match: { params: { namespace: string; name: string } } }) => {
  const { namespace, name } = props.match.params;
  return (
    <Loaded key={`${namespace}/${name}`} of={`${namespace}/${name}`} load={() => getClusterBlueprint(namespace, name)}>
      {(b) => <BlueprintView b={b} />}
    </Loaded>
  );
};
