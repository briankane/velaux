import { Button, Select } from '@alifd/next';
import { Link } from 'dva/router';
import React, { useEffect, useState } from 'react';

import { getClusterBlueprint, getPlane, listPlanes } from '../../api/clusterInfra';
import Empty from '../../components/Empty';
import { PageHeader } from '../../components/PageHeader';
import { PageTab, PageTabs } from '../../components/PageTabs';
import Permission from '../../components/Permission';
import { Translation } from '../../components/Translation';
import { ago } from '../Operations/model';
import { BlueprintTabs } from './blueprints';
import { NewestTag, UnpublishedBadge, UnpublishedMark, UnpublishedNotice, useEditing } from './editing';
import { MapOf } from './map';
import { planeTree } from './maps';
import {
  blueprintLink,
  clusterLink,
  namespaceOf,
  planeChanges,
  planeLink,
  stageLabel,
  stageOf,
  versionOf,
} from './model';
import type { PlaneChange } from './model';
import { NewPlane, PlaneParts, PlaneStepsStudio, PublishPlane } from './plane-editor';
import { DetailsDialog } from './plane-parts';
import { WrittenSteps } from './plane-workflow';
import { Fact, Heads, Loaded, Section, t, Tag } from './shared';
import type { Blueprint, Plane, Rollout, WrittenPlane } from './types';

// moveOf says what a change does to a plane.
const moveOf = (c: PlaneChange) => {
  const from = versionOf(c.from?.ref.revision);
  const to = versionOf(c.to?.ref.revision);
  switch (c.kind) {
    case 'added':
      return `${t('new')}, ${to}`;
    case 'removed':
      return t('removed');
    case 'version':
      return `${from} → ${to}`;
    default:
      return `${to}, ${t('properties changed')}`;
  }
};

// Moves is what changes in each plane.
export const Moves = ({ changes }: { changes: PlaneChange[] }) => (
  <span className="op-chips">
    {changes.map((c) => (
      <span key={c.name} className={`ci-move ${c.kind}`} data-plane={c.name}>
        <strong>{c.name}</strong> {moveOf(c)}
      </span>
    ))}
  </span>
);

// PlaneMoves is what a rollout does to the planes, for each version its clusters are on now.
export const PlaneMoves = (props: { b: Blueprint; from: Array<string | undefined>; to?: string }) => {
  const at = (name?: string) => props.b.revisions.find((r) => r.name === name);
  const to = at(props.to);
  const starts = props.b.revisions.filter((r) => r.name !== props.to && props.from.includes(r.name));
  if (!to || !starts.length) {
    return null;
  }
  return (
    <div className="ci-moves">
      {starts.map((r) => {
        const changes = planeChanges(r.spec, to.spec).filter((c) => c.kind !== 'same');
        return (
          <div key={r.name}>
            <span className="row-list-muted">
              {versionOf(r.name)} → {versionOf(to.name)}
            </span>
            {changes.length ? <Moves changes={changes} /> : <Translation>No plane changes</Translation>}
          </div>
        );
      })}
    </div>
  );
};

// RolloutPlanes is what a rollout changes in the planes of its clusters.
export const RolloutPlanes = ({ r }: { r: Rollout }) => {
  const [b, setB] = useState<Blueprint>();
  const { namespace } = r.metadata;
  const name = r.spec.targetBlueprint?.name;
  useEffect(() => {
    name && getClusterBlueprint(namespaceOf({ namespace }), name).then(setB, () => setB(undefined));
  }, [namespace, name]);
  const from = (r.status.clusters || []).map((c) => c.from);
  const known = (rev?: string) => b?.revisions.some((x) => x.name === rev);
  if (!b || !known(r.status.targetRevision) || !from.some((f) => f !== r.status.targetRevision && known(f))) {
    return null;
  }
  return (
    <Section title="Plane Changes">
      <div className="op-panel">
        <PlaneMoves b={b} from={from} to={r.status.targetRevision} />
      </div>
    </Section>
  );
};

// PlaneVersions is the version of each plane in every version of a blueprint, with what each version changed marked.
export const PlaneVersions = (props: {
  b: Blueprint;
  at?: string;
  // to is where the version that is picked is shown.
  to: string;
  onPick: (revision: string) => void;
}) => {
  const { revisions, clusters, metadata, latest } = props.b;
  const changes = revisions.map(
    (r, i) => new Map(planeChanges(revisions[i + 1]?.spec, r.spec).map((c) => [c.name, c] as const))
  );
  const names = [...new Set(changes.flatMap((c) => [...c.keys()]))];
  return (
    <div className="row-list ci-matrix">
      <table>
        <thead>
          <tr>
            <th>
              <Translation>Plane</Translation>
            </th>
            {revisions.map((r) => {
              const at = clusters.filter((c) => c.revision === r.name);
              const on = at.length;
              return (
                <th key={r.name} className={r.name === props.at ? 'at' : ''}>
                  <Link to={props.to} onClick={() => props.onPick(r.name)} title={t('Show This Version')}>
                    {versionOf(r.name)}
                  </Link>
                  {r.name === latest && <Tag>{t('Latest')}</Tag>}
                  <small>
                    {ago(r.created)} · {on} {t(on === 1 ? 'cluster' : 'clusters')}
                  </small>
                </th>
              );
            })}
          </tr>
        </thead>
        <tbody>
          {names.map((name) => (
            <tr key={name}>
              <td>
                <Link
                  to={planeLink(
                    changes.map((c) => c.get(name)?.to?.ref.name).find(Boolean) || name,
                    metadata.namespace
                  )}
                >
                  {name}
                </Link>
              </td>
              {revisions.map((r, i) => {
                const c = changes[i].get(name);
                // The oldest version has nothing before it to differ from.
                const kind = i === revisions.length - 1 || !c ? 'same' : c.kind;
                return (
                  <td key={r.name} className={r.name === props.at ? 'at' : ''}>
                    <span className={`ci-cell ${kind}`}>
                      {c?.to ? versionOf(c.to.ref.revision) : kind === 'removed' ? t('Removed') : '-'}
                    </span>
                    {(kind === 'added' || kind === 'settings') && (
                      <small>{t(kind === 'added' ? 'Added' : 'Properties Changed')}</small>
                    )}
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
};

const PlaneList = ({ planes }: { planes: Plane[] }) => {
  const [adding, setAdding] = useState(false);
  return (
    <>
      <BlueprintTabs
        active="planes"
        extra={
          <Permission request={{ resource: 'cluster:*', action: 'update' }} project="">
            <Button type="primary" onClick={() => setAdding(true)}>
              <Translation>New Plane</Translation>
            </Button>
          </Permission>
        }
      />
      {adding && <NewPlane planes={planes} onClose={() => setAdding(false)} />}
      {planes.length ? (
        <div className="row-list ci-plane-list">
          <Heads of={['Plane', 'Plane Stage', 'Latest', 'Components', 'Outputs', 'Version in Each Blueprint']} />
          {planes.map((p) => {
            const newest = p.revisions[0];
            // One that was never published is listed as it is written.
            const spec = newest?.spec || p.unpublished.spec;
            return (
              <div className="row-list-row" key={`${p.metadata.namespace}/${p.metadata.name}`}>
                <div className="row-list-main">
                  <span className="ci-stack">
                    <Link className="row-list-title" to={planeLink(p.metadata.name, p.metadata.namespace)}>
                      {p.metadata.name}
                    </Link>
                    <UnpublishedMark now={p.unpublished} />
                    <span className="row-list-type">{spec.description}</span>
                  </span>
                  <span className="row-list-type">{t(stageLabel[stageOf(spec)])}</span>
                  <span>{versionOf(newest?.name) || '-'}</span>
                  <span className="row-list-type">{spec.components.map((c) => c.name).join(', ')}</span>
                  <span className="row-list-type">{spec.outputs?.map((o) => o.name).join(', ') || '-'}</span>
                  <span className="op-chips">
                    {p.usedBy
                      .filter((u) => u.newest)
                      .map((u) => (
                        <Tag key={u.blueprint} title={`${u.blueprint} ${versionOf(u.revision)}`}>
                          {`${u.blueprint} ${versionOf(u.plane)}`}
                        </Tag>
                      ))}
                  </span>
                </div>
              </div>
            );
          })}
        </div>
      ) : (
        <Empty message={<Translation>No planes yet</Translation>} />
      )}
    </>
  );
};

export const ClusterPlanes = () => (
  <Loaded of="planes" load={listPlanes}>
    {({ planes }) => <PlaneList planes={planes} />}
  </Loaded>
);

const Versions = ({ p }: { p: Plane }) => (
  <>
    <Section title="Versions">
      <div className="row-list ci-plane-versions">
        <Heads of={['Version', 'Published', 'Components', 'In Blueprint Versions', 'Installed On']} />
        {p.revisions.map((r) => {
          const uses = p.usedBy.filter((u) => u.plane === r.name);
          const on = p.clusters.filter((c) => c.revision === r.name);
          return (
            <div className="row-list-row" key={r.name}>
              <div className="row-list-main">
                <span className="row-list-title">{versionOf(r.name)}</span>
                <span className="row-list-muted">{ago(r.created)}</span>
                <span className="row-list-type">{r.spec.components.map((c) => c.name).join(', ')}</span>
                <span className="op-chips">
                  {uses.map((u) => (
                    <Link key={u.revision} className="ci-tag" to={blueprintLink(u.blueprint, p.metadata.namespace)}>
                      {`${u.blueprint} ${versionOf(u.revision)}`}
                    </Link>
                  ))}
                  {!uses.length && <span className="row-list-muted">-</span>}
                </span>
                <span className="op-chips">
                  {on.map((c) => (
                    <Link key={c.name} className="ci-tag" to={clusterLink(c.name)}>
                      {c.name}
                    </Link>
                  ))}
                  {!on.length && <span className="row-list-muted">-</span>}
                </span>
              </div>
            </div>
          );
        })}
      </div>
    </Section>
  </>
);

type PlaneTab = 'overview' | 'inputs-outputs' | 'workflow' | 'graph';

// unpublished is what is picked for the plane as it is written now, which is no version.
const unpublished = '';

const PlaneView = ({ p, view, reload }: { p: Plane; view: PlaneTab; reload: () => Promise<void> }) => {
  const now = p.unpublished;
  const editing = useEditing<WrittenPlane>('planes', p.metadata, now, reload);
  const [picked, setPicked] = useState<string>();
  const [open, setOpen] = useState<'details' | 'publish'>();
  // Where nothing has changed, the newest version is what is written now, and what is changed from there.
  const newest = p.revisions[0]?.name;
  const wanted = picked ?? (now.changed ? unpublished : newest);
  const at = wanted === unpublished ? undefined : p.revisions.find((r) => r.name === wanted);
  const draft = !at || (!now.changed && at.name === newest);
  const spec = draft ? now.spec : at!.spec;
  const can = draft && now.editable ? editing : undefined;
  const link = planeLink(p.metadata.name, p.metadata.namespace);
  const breadcrumb = [
    { to: '/cluster-blueprints', title: t('Cluster Blueprints') },
    { to: '/cluster-planes', title: t('Planes') },
    { title: p.metadata.name },
  ];
  const tags = (
    <>
      <NewestTag latest={p.latest} />
      <UnpublishedBadge now={now} />
    </>
  );
  const tabs = (
    <PageTabs>
      <PageTab label="Overview" to={link} active={view === 'overview'} />
      <PageTab label="Inputs & Outputs" to={`${link}/inputs-outputs`} active={view === 'inputs-outputs'} />
      <PageTab label="Workflow" to={`${link}/workflow`} active={view === 'workflow'} />
      <PageTab label="Component Graph" to={`${link}/graph`} active={view === 'graph'} />
    </PageTabs>
  );
  const notice = draft && (
    <UnpublishedNotice
      of="planes"
      metadata={p.metadata}
      latest={p.latest}
      now={now}
      editing={editing}
      reload={async () => {
        setPicked(undefined);
        await reload();
      }}
    />
  );
  const options = [
    ...(now.changed ? [{ label: t('Unpublished'), value: unpublished }] : []),
    ...p.revisions.map((r) => ({ label: versionOf(r.name), value: r.name })),
  ];
  const version = options.length > 1 && (
    <Select
      aria-label={t('Version')}
      label={`${t('Version')}: `}
      value={wanted}
      dataSource={options}
      onChange={(v: string) => setPicked(v)}
    />
  );
  if (view === 'workflow' && can) {
    return (
      <PlaneStepsStudio
        p={p}
        editing={can}
        breadcrumb={breadcrumb}
        tags={tags}
        below={
          <>
            {tabs}
            {notice}
          </>
        }
        more={version}
        reload={reload}
      />
    );
  }
  return (
    <>
      <PageHeader
        breadcrumb={breadcrumb}
        title={p.metadata.name}
        description={spec.description}
        actions={
          <>
            {version}
            {can && (
              <Button onClick={() => setOpen('details')}>
                <Translation>Edit Details</Translation>
              </Button>
            )}
            {draft && now.publishable && (
              <Button type={now.changed ? 'primary' : 'normal'} disabled={!editing} onClick={() => setOpen('publish')}>
                <Translation>Publish Version</Translation>
              </Button>
            )}
          </>
        }
      >
        {tags}
      </PageHeader>
      {tabs}
      {notice}
      {view === 'workflow' && !!spec.workflow && (
        <WrittenSteps key={wanted} name={p.metadata.name} {...spec.workflow} />
      )}
      {view === 'graph' && (
        <MapOf
          key={wanted}
          root={planeTree({
            name: p.metadata.name,
            revision: at?.name || t('Unpublished'),
            components: spec.components.map(({ traits, ...c }) => c),
            reads: spec.reads,
          })}
          nodesep={36}
          whole
        />
      )}
      {view === 'inputs-outputs' && <PlaneParts of="values" p={p} spec={spec} editing={can} draft={draft} />}
      {view === 'overview' && (
        <>
          <div className="environment-bar">
            <dl className="op-facts ci-facts">
              <Fact label="Plane Stage">{t(stageLabel[stageOf(spec)])}</Fact>
              <Fact label="Kubernetes">{spec.kubernetes ? `${spec.kubernetes.replace(/^v/, '')}+` : '-'}</Fact>
              {stageOf(spec) === 'provision' && (
                <>
                  <Fact label="Updated in Place">{spec.inPlace?.parameters?.join(', ') || t('None')}</Fact>
                  <Fact label="From Version">{spec.inPlace?.from || t('None')}</Fact>
                </>
              )}
              <Fact label="Install Namespace">{spec.namespace || 'vela-system'}</Fact>
            </dl>
          </div>
          <PlaneParts of="parts" p={p} spec={spec} editing={can} draft={draft} />
          {p.revisions.length > 0 && <Versions p={p} />}
        </>
      )}
      {open === 'details' && can && (
        <DetailsDialog
          description={can.edit.spec.description}
          namespace={can.edit.spec.namespace || ''}
          kubernetes={can.edit.spec.requirements?.kubernetes?.minVersion}
          inPlace={
            stageOf(can.edit.spec) === 'provision'
              ? { ...can.edit.spec.inPlace, of: (can.edit.parameters || spec.parameters || []).map((x) => x.name) }
              : undefined
          }
          onSave={(to) => can.save((s) => ({ ...s, ...to }))}
          onClose={() => setOpen(undefined)}
        />
      )}
      {open === 'publish' && editing && (
        <PublishPlane
          p={p}
          editing={editing}
          reload={async () => {
            setPicked(undefined);
            await reload();
          }}
          onClose={() => setOpen(undefined)}
        />
      )}
    </>
  );
};

export const ClusterPlaneDetail = (props: {
  match: { params: { namespace: string; name: string; view?: PlaneTab } };
}) => {
  const { namespace, name, view } = props.match.params;
  return (
    <Loaded key={`${namespace}/${name}`} of={`${namespace}/${name}`} load={() => getPlane(namespace, name)}>
      {(p, reload) => <PlaneView p={p} view={view || 'overview'} reload={reload} />}
    </Loaded>
  );
};
