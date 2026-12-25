import { Link } from 'dva/router';
import React, { useEffect, useState } from 'react';

import { getClusterBlueprint, getPlane, listPlanes } from '../../api/clusterInfra';
import Empty from '../../components/Empty';
import { PageHeader } from '../../components/PageHeader';
import { Translation } from '../../components/Translation';
import { ago } from '../Operations/model';
import { BlueprintTabs } from './blueprints';
import { blueprintLink, isShared, namespaceOf, placeLink, planeChanges, planeLink, versionOf } from './model';
import type { PlaneChange } from './model';
import { Loaded, Section, t, Tag } from './shared';
import type { Blueprint, Plane, Rollout } from './types';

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
      return `${to}, ${t('settings changed')}`;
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
export const PlaneVersions = (props: { b: Blueprint; at?: string; onPick: (revision: string) => void }) => {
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
                  <button type="button" onClick={() => props.onPick(r.name)} title={t('Show This Version')}>
                    {versionOf(r.name)}
                  </button>
                  {r.name === latest && <Tag>{t('Newest')}</Tag>}
                  <small>
                    {ago(r.created)} · {on} {t(isShared(clusters) ? 'in use' : on === 1 ? 'cluster' : 'clusters')}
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
                      <small>{t(kind === 'added' ? 'Added' : 'Settings Changed')}</small>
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

const Heads = ({ of }: { of: string[] }) => (
  <div className="row-list-head">
    {of.map((h) => (
      <span key={h}>
        <Translation>{h}</Translation>
      </span>
    ))}
  </div>
);

export const ClusterPlanes = () => (
  <div>
    <BlueprintTabs active="planes" />
    <Loaded of="planes" load={listPlanes}>
      {({ planes }) =>
        planes.length ? (
          <div className="row-list ci-plane-list">
            <Heads of={['Plane', 'Newest', 'Components', 'Outputs', 'Version in Each Blueprint']} />
            {planes.map((p) => {
              const newest = p.revisions[0];
              return (
                <div className="row-list-row" key={`${p.metadata.namespace}/${p.metadata.name}`}>
                  <div className="row-list-main">
                    <span className="ci-stack">
                      <Link className="row-list-title" to={planeLink(p.metadata.name, p.metadata.namespace)}>
                        {p.metadata.name}
                      </Link>
                      <span className="row-list-type">{newest?.spec.description}</span>
                    </span>
                    <span>{versionOf(newest?.name) || '-'}</span>
                    <span className="row-list-type">{newest?.spec.components.map((c) => c.name).join(', ')}</span>
                    <span className="row-list-type">{newest?.spec.outputs?.map((o) => o.name).join(', ') || '-'}</span>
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
        )
      }
    </Loaded>
  </div>
);

const PlaneView = ({ p }: { p: Plane }) => {
  const newest = p.revisions[0];
  return (
    <>
      <PageHeader
        breadcrumb={[
          { to: '/cluster-blueprints', title: t('Cluster Blueprints') },
          { to: '/cluster-planes', title: t('Planes') },
          { title: p.metadata.name },
        ]}
        title={p.metadata.name}
        description={newest?.spec.description}
      >
        <Tag>{`${t('Newest')}: ${versionOf(p.latest)}`}</Tag>
      </PageHeader>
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
                      <Link key={c.name} className="ci-tag" to={placeLink(c, p.metadata.namespace)}>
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
      {!!newest?.spec.sources?.length && (
        <Section title="Sources">
          <div className="row-list ci-plane-sources">
            <Heads of={['Source', 'Type', 'Changes Applied']} />
            {newest.spec.sources.map((s) => (
              <div className="row-list-row" key={s.name} data-source={s.name}>
                <div className="row-list-main">
                  <span className="row-list-title">{s.name}</span>
                  <span className="row-list-type">{s.type}</span>
                  <span>
                    <Translation>{s.autoUpdate ? 'Automatically' : 'With the next blueprint version'}</Translation>
                  </span>
                </div>
              </div>
            ))}
          </div>
        </Section>
      )}
      {!!newest?.spec.triggers?.length && (
        <Section title="Triggers">
          <div className="row-list ci-plane-triggers">
            <Heads of={['Trigger', 'Runs', 'Operation Template', 'Service Account']} />
            {newest.spec.triggers.map((x) => (
              <div className="row-list-row" key={x.name} data-trigger={x.name}>
                <div className="row-list-main">
                  <span className="row-list-title">{x.name}</span>
                  <span>
                    <Translation>{x.type === 'cronjob' ? 'On a schedule' : 'When a resource changes'}</Translation>
                  </span>
                  <span>{x.template}</span>
                  <span className="row-list-type">{x.serviceAccount}</span>
                </div>
              </div>
            ))}
          </div>
        </Section>
      )}
    </>
  );
};

export const ClusterPlaneDetail = (props: { match: { params: { namespace: string; name: string } } }) => {
  const { namespace, name } = props.match.params;
  return (
    <Loaded key={`${namespace}/${name}`} of={`${namespace}/${name}`} load={() => getPlane(namespace, name)}>
      {(p) => <PlaneView p={p} />}
    </Loaded>
  );
};
