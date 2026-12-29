import { Button, Message } from '@alifd/next';
import { connect } from 'dva';
import { Link, routerRedux } from 'dva/router';
import React, { useEffect, useState } from 'react';
import { AiOutlinePlus } from 'react-icons/ai';

import type { WorkflowStep } from '@velaux/data';
import { createSpec, editSpec, getPlane, getSpec, listClusterBlueprints } from '../../api/clusterInfra';
import { getDefinitionsList } from '../../api/definitions';
import { TypeLabel } from '../../components/TypeLabel';
import type { ExpressionVariable } from '../../extends/ExpressionEditor/completion';
import i18n from '../../i18n';
import { splitType } from '../../utils/definitionVersion';
import { askDelete, EditDialog, Mark, PublishDialog, RowEdit } from './editing';
import type { Editing } from './editing';
import { behind, dropComponent, dropNamed, moveTo, planeVariables, putNamed, usersOf } from './edits';
import { blueprintLink, planeLink, versionOf } from './model';
import {
  ComponentDialog,
  ComponentTrait,
  NameDialog,
  OutputDialog,
  ParameterCode,
  ParameterDialog,
  parameterTypes,
  PolicyDialog,
  reading,
  SourceDialog,
  TriggerDialog,
} from './plane-parts';
import { Heads, Section, t, unread } from './shared';
import { StepsStudio } from './strategies';
import type {
  Blueprint,
  Parameter,
  Plane,
  PlaneSpec,
  Stage,
  WrittenBlueprint,
  WrittenPlane,
  WrittenTrigger,
} from './types';

type Open =
  | { of: 'component' | 'source' | 'policy' | 'trigger' | 'parameter' | 'output'; name?: string }
  | { of: 'trait'; name: string; type?: string }
  | { of: 'cue' };

const runs = (x: WrittenTrigger) => {
  const p = x.source.properties || {};
  if (x.source.type === 'cronjob') {
    return [p.schedule, p.timeZone].filter(Boolean).join(', ');
  }
  const labels = Object.entries(p.matchingLabels || {}).map(([k, v]) => `${k}=${v}`);
  const what = [p.kind, p.name || labels.join(', ')].filter(Boolean).join(' ');
  return i18n.t('When {{what}} changes', { what }).toString();
};

const PartDialog = (props: {
  open: Open;
  editing: Editing<WrittenPlane>;
  reads?: ExpressionVariable[];
  onClose: () => void;
}) => {
  const { open, onClose, editing } = props;
  const { spec, parameters } = editing.edit;
  const { save } = editing;
  const reads = props.reads || planeVariables(spec, parameters || [], true);
  const close = { spec, onClose };
  switch (open.of) {
    case 'component':
      return (
        <ComponentDialog
          {...close}
          reads={reads}
          component={spec.components.find((x) => x.name === open.name)}
          onSave={(c) => save((s) => ({ ...s, components: putNamed(s.components, c) }))}
        />
      );
    case 'trait':
      return (
        <ComponentTrait
          component={spec.components.find((x) => x.name === open.name)!}
          type={open.type}
          reads={reads}
          onClose={onClose}
          onSave={(c) => save((s) => ({ ...s, components: putNamed(s.components, c) }))}
          onDelete={(c) => {
            onClose();
            askDelete(splitType(open.type).name, () => save((s) => ({ ...s, components: putNamed(s.components, c) })));
          }}
        />
      );
    case 'source':
      return (
        <SourceDialog
          {...close}
          reads={reads}
          source={spec.sources?.find((x) => x.name === open.name)}
          onSave={(x) => save((s) => ({ ...s, sources: putNamed(s.sources, x) }))}
        />
      );
    case 'policy':
      return (
        <PolicyDialog
          {...close}
          reads={reads}
          policy={spec.policies?.find((x) => x.name === open.name)}
          onSave={(x) => save((s) => ({ ...s, policies: putNamed(s.policies, x) }))}
        />
      );
    case 'trigger':
      return (
        <TriggerDialog
          {...close}
          reads={reads}
          trigger={spec.triggers?.find((x) => x.name === open.name)}
          onSave={(x) => save((s) => ({ ...s, triggers: putNamed(s.triggers, x) }))}
        />
      );
    case 'output':
      return (
        <OutputDialog
          {...close}
          output={spec.outputs?.find((x) => x.name === open.name)}
          onSave={(x) => save((s) => ({ ...s, outputs: putNamed(s.outputs, x) }))}
        />
      );
    case 'cue':
      return (
        <ParameterCode
          value={spec.parameter || ''}
          onClose={onClose}
          onSave={(cue) => save((s) => ({ ...s, parameter: cue.trim() ? cue : undefined }))}
        />
      );
    default:
      return (
        <ParameterDialog
          all={parameters || []}
          parameter={parameters?.find((x) => x.name === open.name)}
          onClose={onClose}
          onSave={(x) => save((s) => s, { parameters: putNamed(parameters || [], x) })}
        />
      );
  }
};

const None = ({ children }: { children: string }) => <div className="ci-none">{t(children)}</div>;

type PartsProps = {
  of: 'parts' | 'values';
  // p is the plane, which what is part of shared infrastructure has none of.
  p?: Plane;
  spec: PlaneSpec;
  editing?: Editing<WrittenPlane>;
  draft?: boolean;
  // reads is what its properties can read, where it is not what a plane's can.
  reads?: ExpressionVariable[];
};

// PlaneParts is what a plane is made of, or the values it takes and gives. editing is there where what is written can be
// changed, and draft where it is what is written now and no version.
export const PlaneParts = ({ of: part, p, spec, editing, draft, reads }: PartsProps) => {
  const [open, setOpen] = useState<Open>();
  const written = editing?.edit.spec;
  const now = p?.unpublished;
  // What is no plane is changed at once.
  const gone = p ? undefined : t('Its resources will be deleted.');
  const parameters: Parameter[] = editing?.edit.parameters || spec.parameters || [];
  const nested = editing && editing.edit.parameters === null;
  const mark = (section: string, name: string) =>
    draft && now && <Mark of={now} section={section} name={name} published={!!p?.latest} />;
  const add = (of: Exclude<Open['of'], 'trait' | 'cue'>, label: string) =>
    editing && <Button onClick={() => setOpen({ of })}>{t(label)}</Button>;
  const drop = (key: 'sources' | 'policies' | 'triggers' | 'outputs', name: string) =>
    askDelete(
      name,
      () => editing!.save((s) => ({ ...s, [key]: dropNamed(s[key] as Array<{ name: string }> | undefined, name) })),
      p ? undefined : t('Applied at once.')
    );
  const row = (
    section: string,
    name: string,
    cells: React.ReactNode,
    of: Exclude<Open['of'], 'trait' | 'cue'>,
    onDelete?: () => void
  ) => (
    <div className="row-list-row" key={name} data-part={`${of}/${name}`}>
      <div className="row-list-main">
        <span className="row-list-title">
          {name}
          {mark(section, name)}
        </span>
        {cells}
        {editing && <RowEdit name={name} onEdit={() => setOpen({ of, name })} onDelete={onDelete} />}
      </div>
    </div>
  );
  const heads = (of: string[]) => <Heads of={editing ? [...of, ''] : of} />;
  const list = `row-list ci-parts ${editing ? 'editable' : ''}`;
  const shows = (all?: unknown[]) => !!editing || !!all?.length;
  const dropOne = (name: string) => {
    const outputs = written ? usersOf(written, name) : [];
    askDelete(
      name,
      () => editing!.save((s) => dropComponent(s, name)),
      outputs.length ? `${t('Used by outputs:')} ${outputs.join(', ')}.` : gone
    );
  };
  return (
    <>
      {part === 'parts' && (
        <>
          <Section title="Components" aside={add('component', 'New Component')}>
            <div className={`${list} ci-part-components`}>
              {heads(['Component', 'Type', 'After', 'Traits'])}
              {spec.components.map((c) =>
                row(
                  'components',
                  c.name,
                  <>
                    <TypeLabel className="row-list-type" type={c.type} />
                    <span className="row-list-type">{c.dependsOn?.join(', ') || '-'}</span>
                    <span className="op-chips">
                      {(c.traits || []).map((x) =>
                        editing ? (
                          <button
                            key={x}
                            type="button"
                            className="ci-tag ci-tag-button"
                            title={t('Edit Trait')}
                            onClick={() => setOpen({ of: 'trait', name: c.name, type: x })}
                          >
                            {x}
                          </button>
                        ) : (
                          <span key={x} className="ci-tag">
                            {x}
                          </span>
                        )
                      )}
                      {editing && (
                        <button
                          type="button"
                          className="ci-tag ci-tag-button"
                          title={t('New Trait')}
                          aria-label={t('New Trait')}
                          onClick={() => setOpen({ of: 'trait', name: c.name })}
                        >
                          <AiOutlinePlus />
                        </button>
                      )}
                      {!editing && !c.traits?.length && '-'}
                    </span>
                  </>,
                  'component',
                  // KubeVela keeps no plane with none.
                  spec.components.length > 1 ? () => dropOne(c.name) : undefined
                )
              )}
            </div>
          </Section>
          {shows(spec.sources) && (
            <Section title="Sources" aside={add('source', 'New Source')}>
              {spec.sources?.length ? (
                <div className={`${list} ci-part-three`}>
                  {heads(['Source', 'Type', 'Changes Applied'])}
                  {spec.sources.map((s) =>
                    row(
                      'sources',
                      s.name,
                      <>
                        <TypeLabel className="row-list-type" type={s.type} />
                        <span>{t(s.autoUpdate ? 'Automatically' : 'Manually')}</span>
                      </>,
                      'source',
                      () => drop('sources', s.name)
                    )
                  )}
                </div>
              ) : (
                <None>No sources</None>
              )}
            </Section>
          )}
          {shows(spec.policies) && (
            <Section title="Policies" aside={add('policy', 'New Policy')}>
              {spec.policies?.length ? (
                <div className={`${list} ci-part-two`}>
                  {heads(['Policy', 'Type'])}
                  {spec.policies.map((x) =>
                    row('policies', x.name, <TypeLabel className="row-list-type" type={x.type} />, 'policy', () =>
                      drop('policies', x.name)
                    )
                  )}
                </div>
              ) : (
                <None>No policies</None>
              )}
            </Section>
          )}
          {shows(spec.triggers) && (
            <Section title="Triggers" aside={add('trigger', 'New Trigger')}>
              {spec.triggers?.length ? (
                <div className={`${list} ci-part-components`}>
                  {heads(['Trigger', 'Runs', 'Operation Template', 'Service Account'])}
                  {spec.triggers.map((x) => {
                    const full = written?.triggers?.find((y) => y.name === x.name);
                    return row(
                      'triggers',
                      x.name,
                      <>
                        <span>
                          {full ? runs(full) : t(x.type === 'cronjob' ? 'On a schedule' : 'When a resource changes')}
                        </span>
                        <span>{x.template}</span>
                        <span className="row-list-type">{x.serviceAccount}</span>
                      </>,
                      'trigger',
                      () => drop('triggers', x.name)
                    );
                  })}
                </div>
              ) : (
                <None>No triggers</None>
              )}
            </Section>
          )}
        </>
      )}
      {part === 'values' && (
        <>
          {p && (
            <Section
              title="Parameters"
              aside={
                editing && (
                  <span className="ci-section-aside">
                    <Button onClick={() => setOpen({ of: 'cue' })}>{t('Edit as CUE')}</Button>
                    {!nested && add('parameter', 'New Parameter')}
                  </span>
                )
              }
            >
              {parameters.length ? (
                <div className={`${list} ci-part-parameters ${nested ? 'nested' : ''}`}>
                  {heads(['Parameter', 'Type', 'Required', editing && !nested ? 'Default' : '', 'Description'])}
                  {parameters.map((x) => (
                    <div className="row-list-row" key={x.name} data-part={`parameter/${x.name}`}>
                      <div className="row-list-main">
                        <span className="row-list-title">
                          {x.name}
                          {mark('parameters', x.name)}
                        </span>
                        <span className="row-list-type">{t(x.type ? parameterTypes[x.type] : 'Structured')}</span>
                        <span className="row-list-type">{t(x.required ? 'Yes' : 'No')}</span>
                        <span>{editing && !nested ? (x.default === undefined ? '-' : String(x.default)) : ''}</span>
                        <span className="row-list-type">{x.description}</span>
                        {editing && !nested && (
                          <RowEdit
                            name={x.name}
                            onEdit={() => setOpen({ of: 'parameter', name: x.name })}
                            onDelete={() =>
                              askDelete(x.name, () =>
                                editing.save((s) => s, { parameters: dropNamed(parameters, x.name) })
                              )
                            }
                          />
                        )}
                        {editing && nested && <span />}
                      </div>
                    </div>
                  ))}
                </div>
              ) : (
                <None>No parameters</None>
              )}
            </Section>
          )}
          <Section title="Outputs" aside={add('output', 'New Output')}>
            {spec.outputs?.length ? (
              <div className={`${list} ci-part-three`}>
                {heads(['Output', 'Read From', 'Field'])}
                {spec.outputs.map((o) => {
                  const from = written?.outputs?.find((x) => x.name === o.name)?.valueFrom;
                  return row(
                    'outputs',
                    o.name,
                    <>
                      <span className="row-list-type">
                        {[o.component, from?.kind].filter(Boolean).join(' / ') || '-'}
                      </span>
                      <span className="row-list-code">{from?.fieldPath || '-'}</span>
                    </>,
                    'output',
                    () => drop('outputs', o.name)
                  );
                })}
              </div>
            ) : (
              <None>No outputs</None>
            )}
          </Section>
        </>
      )}
      {open && editing && <PartDialog open={open} editing={editing} reads={reads} onClose={() => setOpen(undefined)} />}
    </>
  );
};

const stepTypes = () => getDefinitionsList({ project: '', definitionType: 'workflowstep', queryAll: false }) as any;

// PlaneStepsStudio edits the workflow of a plane with the workflow editor. The page's own header is in head.
export const PlaneStepsStudio = connect()(
  (props: {
    p: Plane;
    editing: Editing<WrittenPlane>;
    breadcrumb: Array<{ to?: string; title: string }>;
    tags: React.ReactNode;
    below: React.ReactNode;
    more?: React.ReactNode;
    reload: () => Promise<void>;
    dispatch?: any;
  }) => {
    const { p, editing } = props;
    // The steps are edited from what was read when the page opened, and saved over nothing newer.
    const [from] = useState(editing.edit);
    const version = React.useRef(from.version);
    return (
      <StepsStudio
        name={p.metadata.name}
        breadcrumb={props.breadcrumb}
        title={p.metadata.name}
        description={from.spec.description}
        tags={props.tags}
        steps={from.steps || []}
        mode={from.spec.workflow?.mode}
        stepTypes={stepTypes}
        expressions={reading('workflowstep', planeVariables(from.spec, from.parameters || [], false), true)}
        optional
        more={() => props.more}
        action="Save"
        dispatch={props.dispatch}
        notice={<>{props.below}</>}
        onSave={(steps: WorkflowStep[]) =>
          editSpec('planes', p.metadata, { spec: from.spec, steps, version: version.current }).then((left) => {
            version.current = left.version;
            Message.success(t('Saved'));
            return props.reload();
          })
        }
      />
    );
  }
) as unknown as (props: {
  p: Plane;
  editing: Editing<WrittenPlane>;
  breadcrumb: Array<{ to?: string; title: string }>;
  tags: React.ReactNode;
  below: React.ReactNode;
  more?: React.ReactNode;
  reload: () => Promise<void>;
}) => JSX.Element;

// UpdateBlueprints offers the blueprints that name another version of a plane the one that was published.
const UpdateBlueprints = (props: { p: Plane; version: string; onClose: () => void }) => {
  const { p, version, onClose } = props;
  const revision = `${p.metadata.name}-v${version}`;
  const [found, setFound] = useState<Blueprint[]>();
  const [left, setLeft] = useState<string[]>([]);
  const [updated, setUpdated] = useState<Blueprint[]>([]);
  useEffect(() => {
    listClusterBlueprints()
      .then((r) => setFound(behind(r?.blueprints || [], p, revision)))
      .catch((e) => {
        unread(e);
        setFound([]);
      });
    // It is asked once, of the version that was just published.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [revision]);
  const at = (b: Blueprint) =>
    versionOf(b.unpublished.spec.planes.find((x) => x.ref.name === p.metadata.name)?.ref.revision);
  const picked = (found || []).filter((b) => !left.includes(b.metadata.name) && !updated.includes(b));
  return (
    <EditDialog
      title={`${p.metadata.name} v${version} ${t('Published')}`}
      width={600}
      ok={found?.length ? 'Update Blueprints' : 'Done'}
      cancel={found?.length ? 'Not Now' : null}
      disabled={!found || (!!found.length && !picked.length)}
      onSave={async () => {
        for (const b of picked) {
          const edit = await getSpec<WrittenBlueprint>('blueprints', b.metadata);
          await editSpec('blueprints', b.metadata, {
            spec: moveTo(edit.spec, p.metadata.name, revision),
            version: edit.version,
          }).catch((e: any) => {
            throw { Message: `${b.metadata.name}: ${e?.Message || t('Could not save the change')}` };
          });
          setUpdated((all) => [...all, b]);
        }
        if (picked.length) {
          Message.success(t('Saved as unpublished changes'));
        }
      }}
      onClose={onClose}
    >
      <div className="ci-wide">
        {found && !found.length && <p>{t('No blueprint uses an older version.')}</p>}
        {!!found?.length && (
          <>
            <p>{t('Update these blueprints to this version?')}</p>
            <div className="row-list ci-behind">
              {found.map((b) => (
                <label className="row-list-row" key={b.metadata.name} data-blueprint={b.metadata.name}>
                  <div className="row-list-main">
                    <input
                      type="checkbox"
                      disabled={updated.includes(b)}
                      checked={updated.includes(b) || !left.includes(b.metadata.name)}
                      onChange={(e) =>
                        setLeft(
                          e.target.checked ? left.filter((x) => x !== b.metadata.name) : [...left, b.metadata.name]
                        )
                      }
                    />
                    <Link className="row-list-title" to={blueprintLink(b.metadata.name, b.metadata.namespace)}>
                      {b.metadata.name}
                    </Link>
                    <span>
                      {at(b)} → v{version}
                    </span>
                    <span className="row-list-muted">
                      {b.clusters.length} {t(b.clusters.length === 1 ? 'cluster' : 'clusters')}
                    </span>
                  </div>
                </label>
              ))}
            </div>
          </>
        )}
      </div>
    </EditDialog>
  );
};

export const PublishPlane = (props: {
  p: Plane;
  editing: Editing<WrittenPlane>;
  reload: () => Promise<void>;
  onClose: () => void;
}) => {
  const { p, editing, reload, onClose } = props;
  const { name, namespace = 'vela-system' } = p.metadata;
  return (
    <PublishDialog
      of="planes"
      metadata={p.metadata}
      latest={p.latest}
      now={p.unpublished}
      editing={editing}
      reload={reload}
      note="Update blueprints to use this version."
      published={async (version) => {
        const now = await getPlane(namespace, name);
        if (now.unpublished.problem) {
          throw { Message: now.unpublished.problem };
        }
        return now.revisions.some((r) => r.version === version);
      }}
      after={(version, close) => <UpdateBlueprints p={p} version={version} onClose={close} />}
      onClose={onClose}
    />
  );
};

// NewPlane names a plane and then its first component, since KubeVela keeps none without one.
export const NewPlane = connect()((props: { planes: Plane[]; onClose: () => void; dispatch?: any }) => {
  const [made, setMade] = useState<{ name: string; namespace: string; description?: string; stage?: Stage }>();
  const spec: WrittenPlane = { description: made?.description, stage: made?.stage, components: [] };
  return made ? (
    <ComponentDialog
      title={`${t('First Component of')} ${made.name}`}
      ok="Create"
      spec={spec}
      reads={planeVariables(spec, [], false)}
      onSave={async (c) => {
        await createSpec('planes', {
          name: made.name,
          namespace: made.namespace,
          spec: { ...spec, components: [c] },
        });
        props.dispatch?.(routerRedux.push(planeLink(made.name, made.namespace)));
      }}
      onClose={props.onClose}
    />
  ) : (
    <NameDialog
      title="New Plane"
      ok="Next"
      staged
      taken={props.planes.map((p) => p.metadata)}
      onSave={setMade}
      onClose={props.onClose}
    />
  );
}) as unknown as (props: { planes: Plane[]; onClose: () => void }) => JSX.Element;
