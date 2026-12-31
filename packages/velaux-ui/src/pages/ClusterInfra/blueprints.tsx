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
import {
  NewBlueprint,
  PartDialog,
  PlanesEditor,
  PublishBlueprint,
  RequirementEdit,
  usePlanes,
} from './blueprint-editor';
import type { OpenPart } from './blueprint-editor';
import { Mark, NewestTag, UnpublishedBadge, UnpublishedMark, UnpublishedNotice, useEditing } from './editing';
import { MapOf } from './map';
import { blueprintTree } from './maps';
import {
  blueprintLink,
  healthTone,
  inOrder,
  clusterLink,
  planeLink,
  rolloutLink,
  settingsNamed,
  spreadOf,
  stageLabel,
  stageOf,
  versionOf,
} from './model';
import { DetailsDialog } from './plane-parts';
import { PlaneVersions } from './planes';
import { Fact, Heads, Loaded, PlaneGraph, Section, t, Tag } from './shared';
import { StartRollout } from './start';
import type { Blueprint, BlueprintSpec, WrittenBlueprint } from './types';

export const BlueprintTabs = (props: { active: 'blueprints' | 'planes'; extra?: React.ReactNode }) => (
  <>
    <ListTitle title="Cluster Blueprints" extButtons={[props.extra]} />
    <PageTabs>
      <PageTab label="Blueprints" to="/cluster-blueprints" active={props.active === 'blueprints'} />
      <PageTab label="Planes" to="/cluster-planes" active={props.active === 'planes'} />
    </PageTabs>
  </>
);

// Spread shows how far a blueprint's newest version has got, as a bar of the clusters on each.
export const Spread = ({ b }: { b: Blueprint }) => {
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
            {versionOf(revision?.name) || t('Not Installed')} <strong>{clusters.length}</strong>
          </span>
        ))}
      </span>
    </span>
  );
};

const BlueprintList = ({ blueprints }: { blueprints: Blueprint[] }) => {
  const [adding, setAdding] = useState(false);
  return (
    <>
      <BlueprintTabs
        active="blueprints"
        extra={
          <Permission request={{ resource: 'cluster:*', action: 'update' }} project="">
            <Button type="primary" onClick={() => setAdding(true)}>
              <Translation>New Blueprint</Translation>
            </Button>
          </Permission>
        }
      />
      {adding && <NewBlueprint blueprints={blueprints} onClose={() => setAdding(false)} />}
      {blueprints.length ? (
        <div className="row-list ci-blueprints">
          <div className="row-list-head">
            {['Blueprint', 'Latest', 'Planes', 'Clusters by Version', 'Published'].map((h) => (
              <span key={h}>
                <Translation>{h}</Translation>
              </span>
            ))}
          </div>
          {blueprints.map((b) => {
            const newest = b.revisions[0];
            // One that was never published is listed as it is written.
            const spec = newest?.spec || b.unpublished.spec;
            return (
              <div className="row-list-row" key={`${b.metadata.namespace}/${b.metadata.name}`}>
                <div className="row-list-main">
                  <span className="ci-stack">
                    <Link className="row-list-title" to={blueprintLink(b.metadata.name, b.metadata.namespace)}>
                      {b.metadata.name}
                    </Link>
                    <UnpublishedMark now={b.unpublished} />
                    <span className="row-list-type">{spec.description}</span>
                  </span>
                  <span>{versionOf(newest?.name) || '-'}</span>
                  <span className="op-chips">
                    {inOrder(spec.planes || [], (p) => p.dependsOn || []).map((p) => (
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
        <Empty message={<Translation>No blueprints yet</Translation>} />
      )}
    </>
  );
};

export const ClusterBlueprints = () => (
  <Loaded of="blueprints" load={listClusterBlueprints}>
    {({ blueprints }) => <BlueprintList blueprints={blueprints} />}
  </Loaded>
);

const comparable = (spec: BlueprintSpec, before?: BlueprintSpec) =>
  yaml.dump(settingsNamed(spec, before), { noRefs: true });

// unpublished is what is picked for the blueprint as it is written now, which is no version.
const unpublished = '';

type BlueprintTab = 'planes' | 'graph' | 'versions' | 'clusters';

const BlueprintView = ({ b, view, reload }: { b: Blueprint; view: BlueprintTab; reload: () => Promise<void> }) => {
  const now = b.unpublished;
  const editing = useEditing<WrittenBlueprint>('blueprints', b.metadata, now, reload);
  const planes = usePlanes(b, !!editing);
  const [picked, setPicked] = useState<string>();
  const [open, setOpen] = useState<OpenPart>();
  const [dialog, setDialog] = useState<'details' | 'publish'>();
  const [against, setAgainst] = useState<string>();
  const [starting, setStarting] = useState(false);
  // Where nothing has changed, the newest version is what is written now, and what is changed from there.
  const newest = b.revisions[0]?.name;
  const wanted = picked ?? (now.changed ? unpublished : newest);
  const revision = wanted === unpublished ? undefined : b.revisions.find((r) => r.name === wanted);
  const draft = !revision || (!now.changed && revision.name === newest);
  const spec = draft ? now.spec : revision!.spec;
  const can = draft && now.editable ? editing : undefined;
  const requires = spec.requires || [];
  const unpick = async () => {
    setPicked(undefined);
    await reload();
  };
  const other = b.revisions.find((r) => r.name === against);
  const behind = b.clusters.filter((c) => c.revision !== b.latest && !c.pinned).length;
  const link = blueprintLink(b.metadata.name, b.metadata.namespace);
  const versions = b.revisions.map((r) => ({ value: r.name, label: versionOf(r.name) }));
  const options = [...(now.changed ? [{ value: unpublished, label: t('Unpublished') }] : []), ...versions];
  return (
    <>
      <PageHeader
        breadcrumb={[{ to: '/cluster-blueprints', title: t('Cluster Blueprints') }, { title: b.metadata.name }]}
        title={b.metadata.name}
        description={spec.description}
        actions={
          <>
            {options.length > 1 && (
              <Select
                label={`${t('Version')}: `}
                value={wanted}
                dataSource={options}
                onChange={(v: string) => setPicked(v)}
                aria-label="Version"
              />
            )}
            {can && (
              <Button onClick={() => setDialog('details')}>
                <Translation>Edit Details</Translation>
              </Button>
            )}
            <Permission request={{ resource: 'cluster:*', action: 'update' }} project="">
              <Button
                type={draft && now.publishable && now.changed ? 'normal' : 'primary'}
                onClick={() => setStarting(true)}
                disabled={!b.revisions.length}
              >
                <Translation>Start Rollout</Translation>
              </Button>
            </Permission>
            {draft && now.publishable && (
              <Button
                type={now.changed ? 'primary' : 'normal'}
                disabled={!editing}
                onClick={() => setDialog('publish')}
              >
                <Translation>Publish Version</Translation>
              </Button>
            )}
          </>
        }
      >
        <NewestTag latest={b.latest} />
        <UnpublishedBadge now={now} />
      </PageHeader>
      {draft && (
        <UnpublishedNotice
          of="blueprints"
          metadata={b.metadata}
          latest={b.latest}
          now={now}
          editing={editing}
          reload={unpick}
        />
      )}
      {behind > 0 && !!b.latest && (
        <div className={`op-line tone-${b.rollout ? 'progressing' : 'suspended'}`}>
          {behind} {t(behind === 1 ? 'cluster is' : 'clusters are')} <Translation>not on</Translation>{' '}
          {versionOf(b.latest)}.
          {b.rollout && (
            <>
              {' '}
              <Translation>Rollout in progress:</Translation>{' '}
              <Link to={rolloutLink(b.rollout, b.metadata.namespace)}>{b.rollout}</Link>.
            </>
          )}
        </div>
      )}
      <PageTabs>
        <PageTab label="Planes" to={link} active={view === 'planes'} />
        <PageTab label="Plane Graph" to={`${link}/graph`} active={view === 'graph'} />
        <PageTab label="Versions" to={`${link}/versions`} active={view === 'versions'} />
        <PageTab label="Clusters" to={`${link}/clusters`} active={view === 'clusters'} />
      </PageTabs>
      {view === 'graph' &&
        (spec.planes?.length ? (
          <div className="row-list">
            <PlaneGraph key={JSON.stringify([wanted, spec.planes])} planes={spec.planes} />
          </div>
        ) : (
          <div className="ci-none">
            <Translation>No planes yet</Translation>
          </div>
        ))}
      {view === 'planes' && (
        <>
          <div className="environment-bar">
            <dl className="op-facts ci-facts">
              <Fact label="Kubernetes">{spec.kubernetes ? `${spec.kubernetes.replace(/^v/, '')}+` : '-'}</Fact>
              <Fact label="Clusters">{b.clusters.length}</Fact>
              <Fact label="Published">{revision ? ago(revision.created) : ago(b.revisions[0]?.created)}</Fact>
            </dl>
          </div>
          {(['provision', 'deploy'] as const).map((stage) => {
            const of = inOrder(spec.planes || [], (p) => p.dependsOn || []).filter((p) => stageOf(p) === stage);
            if (!of.length && !can && stage === 'provision') {
              return null;
            }
            return (
              <Section
                key={stage}
                title={stageLabel[stage]}
                aside={
                  can && (
                    <Button disabled={!planes} onClick={() => setOpen({ of: 'plane', stage })} data-add={stage}>
                      <Translation>Add Plane</Translation>
                    </Button>
                  )
                }
              >
                {!of.length ? (
                  <div className="ci-none">
                    <Translation>No planes yet</Translation>
                  </div>
                ) : can && planes ? (
                  <div className="row-list ci-blueprint-planes editable" data-parts={stage}>
                    <PlanesEditor b={b} stage={stage} editing={can} planes={planes} onOpen={setOpen} />
                  </div>
                ) : (
                  <div className="row-list ci-blueprint-planes" data-parts={stage}>
                    <Heads of={['Plane', 'Version', 'After', 'Properties']} />
                    {of.map((p) => (
                      <div className="row-list-row" key={p.name}>
                        <div className="row-list-main">
                          <span className="ci-stack">
                            <Link className="row-list-title" to={planeLink(p.ref.name, b.metadata.namespace)}>
                              {p.name}
                            </Link>
                            {draft && <Mark of={now} section="planes" name={p.name} published={!!b.latest} />}
                            {p.ref.name !== p.name && <span className="row-list-type">{p.ref.name}</span>}
                          </span>
                          <span>{versionOf(p.ref.revision) || t('Latest')}</span>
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
            );
          })}
          {!!(can || requires.length || b.requiredBy?.length) && (
            <Section
              title="Works With"
              aside={
                can && (
                  <Button onClick={() => setOpen({ of: 'requirement' })}>
                    <Translation>New Requirement</Translation>
                  </Button>
                )
              }
            >
              {!requires.length && !b.requiredBy?.length && (
                <div className="ci-none">
                  <Translation>No other blueprint is required</Translation>
                </div>
              )}
              {!!(requires.length || b.requiredBy?.length) && (
                <>
                  <div className="ci-works-with">
                    <MapOf
                      key={JSON.stringify([wanted, requires])}
                      root={blueprintTree(b, revision || { name: '', version: '', created: '', spec })}
                      nodesep={36}
                    />
                  </div>
                  <div className={`row-list ci-blueprint-requires ${can ? 'editable' : ''}`}>
                    <div className="row-list-head">
                      {['Blueprint', 'Direction', 'Version', 'Same Labels', 'Clusters', ...(can ? [''] : [])].map(
                        (h) => (
                          <span key={h}>
                            <Translation>{h}</Translation>
                          </span>
                        )
                      )}
                    </div>
                    {requires.map((q) => (
                      <div className="row-list-row" key={q.name} data-part={`requirement/${q.name}`}>
                        <div className="row-list-main">
                          <span>
                            <Link className="row-list-title" to={blueprintLink(q.blueprint, b.metadata.namespace)}>
                              {q.blueprint}
                            </Link>
                            {draft && <Mark of={now} section="requires" name={q.name} published={!!b.latest} />}
                          </span>
                          <span>
                            <Translation>Required as</Translation> <strong>{q.name}</strong>
                          </span>
                          <span className="row-list-code">{q.version}</span>
                          <span>{q.sameLabels?.join(', ') || <span className="row-list-muted">-</span>}</span>
                          <span>{t(q.use === 'all' ? 'All Matching Clusters' : 'One Matching Cluster')}</span>
                          {can && <RequirementEdit name={q.name} editing={can} onOpen={setOpen} />}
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
                            <Translation>Requires this blueprint</Translation>
                          </span>
                          <span className="row-list-code">{q.version}</span>
                          <span className="row-list-muted">-</span>
                          <span>
                            {q.clusters} {t(q.clusters === 1 ? 'dependent cluster' : 'dependent clusters')}
                          </span>
                        </div>
                      </div>
                    ))}
                  </div>
                </>
              )}
            </Section>
          )}
        </>
      )}
      {view === 'versions' && (
        <Section
          title={other ? 'Changes' : 'Plane Versions'}
          aside={
            versions.length > 0 &&
            options.length > 1 && (
              <Select
                value={against}
                hasClear
                placeholder={t('Compare With')}
                dataSource={versions.filter((o) => o.value !== wanted)}
                onChange={(v: string) => setAgainst(v || undefined)}
                aria-label="Compare With"
              />
            )
          }
        >
          {other ? (
            <div className="row-list">
              <div id="ci-diff" className="ci-diff" />
              <DiffEditor
                key={`${wanted}/${other.name}`}
                id="ci-diff"
                base={comparable(other.spec)}
                target={comparable(spec, other.spec)}
              />
            </div>
          ) : b.revisions.length ? (
            <PlaneVersions b={b} at={revision?.name} to={link} onPick={setPicked} />
          ) : (
            <div className="ci-none">
              <Translation>No Version Yet</Translation>
            </div>
          )}
        </Section>
      )}
      {view === 'clusters' && (
        <section className="ci-section">
          {b.clusters.length ? (
            <div className="ci-versions">
              {spreadOf(b).map(({ revision: r, clusters }) => (
                <div key={r?.name || ''} className="op-panel">
                  <div className="ci-versions-head">
                    <strong>{versionOf(r?.name) || t('Not Installed')}</strong>
                    {r && r.name === b.latest && <Tag>{t('Latest')}</Tag>}
                    {r && <span className="row-list-muted">{ago(r.created)}</span>}
                  </div>
                  <span className="op-chips">
                    {clusters.map((c) => (
                      <Link
                        key={c.name}
                        to={clusterLink(c.name)}
                        className={`component-env tone-${healthTone[c.health || ''] || 'neutral'}`}
                        title={c.health && t(c.health)}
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
              <Translation>No clusters yet</Translation>
            </div>
          )}
        </section>
      )}
      {open && can && planes && (
        <PartDialog b={b} open={open} editing={can} planes={planes} onClose={() => setOpen(undefined)} />
      )}
      {dialog === 'details' && can && (
        <DetailsDialog
          description={can.edit.spec.description}
          kubernetes={can.edit.spec.requirements?.kubernetes?.minVersion}
          onSave={({ description, requirements }) => can.save((s) => ({ ...s, description, requirements }))}
          onClose={() => setDialog(undefined)}
        />
      )}
      {dialog === 'publish' && editing && (
        <PublishBlueprint
          b={b}
          editing={editing}
          planes={planes}
          reload={unpick}
          onClose={() => setDialog(undefined)}
        />
      )}
      {starting && <StartRollout b={b} onClose={() => setStarting(false)} />}
    </>
  );
};

export const ClusterBlueprintDetail = (props: {
  match: { params: { namespace: string; name: string; view?: BlueprintTab } };
}) => {
  const { namespace, name, view } = props.match.params;
  return (
    <Loaded key={`${namespace}/${name}`} of={`${namespace}/${name}`} load={() => getClusterBlueprint(namespace, name)}>
      {(b, reload) => <BlueprintView b={b} view={view || 'planes'} reload={reload} />}
    </Loaded>
  );
};
