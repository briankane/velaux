import { Message, Select } from '@alifd/next';
import { connect } from 'dva';
import { Link, routerRedux } from 'dva/router';
import React, { useEffect, useRef, useState } from 'react';

import { createSpec, getClusterBlueprint, listClusterBlueprints, listPlanes } from '../../api/clusterInfra';
import { Translation } from '../../components/Translation';
import UISchema from '../../components/UISchema';
import type { ExpressionVariable } from '../../extends/ExpressionEditor/completion';
import { checkName } from '../../utils/common';
import { locale } from '../../utils/locale';
import {
  askDelete,
  asYAML,
  CodeField,
  EditDialog,
  Field,
  fromYAML,
  Mark,
  PublishDialog,
  refusal,
  RowEdit,
  TextField,
} from './editing';
import type { Editing } from './editing';
import {
  blank,
  canFollow,
  definitionsOf,
  dropNamed,
  dropPlane,
  planeVariables,
  putNamed,
  settingsForm,
  settingTexts,
} from './edits';
import { blueprintLink, inOrder, planeLink, stageOf, versionOf } from './model';
import { NameDialog, reading } from './plane-parts';
import { Heads, t, unread } from './shared';
import { StartRollout } from './start';
import type { Blueprint, Meta, Plane, Requirement, Stage, WrittenBlueprint, WrittenBlueprintPlane } from './types';

type Edits = Editing<WrittenBlueprint>;

const near = (a: Meta, b: Meta) => (a.namespace || '') === (b.namespace || '');

// usePlanes is the planes that a blueprint can have, which are those of its namespace.
export function usePlanes(b: Blueprint, wanted: boolean): Plane[] | undefined {
  const [planes, setPlanes] = useState<Plane[]>();
  useEffect(() => {
    if (!wanted) {
      return undefined;
    }
    let gone = false;
    listPlanes()
      .then((r) => !gone && setPlanes(r?.planes || []))
      .catch(unread);
    return () => {
      gone = true;
    };
    // Its own changes give the planes no new versions.
  }, [wanted, b.latest]);
  return planes?.filter((p) => near(p.metadata, b.metadata));
}

// newest is a select's value for a plane that is taken at its newest version when the blueprint is published.
const newest = '';

const versionsOf = (p: Plane | undefined, at?: string) => [
  { value: newest, label: t('Latest When Published') },
  ...(p?.revisions || []).map((r) => ({ value: r.name, label: versionOf(r.name) })),
  // One that is gone from the hub is still what is written.
  ...(at && !p?.revisions.some((r) => r.name === at) ? [{ value: at, label: versionOf(at) }] : []),
];

// PropertiesOf is what is set on a plane, over what is given to it already.
export const PropertiesOf = (props: {
  plane: Plane;
  given?: string[];
  revision?: string;
  submitted: boolean;
  form: React.RefObject<UISchema>;
  values?: Record<string, any>;
  text?: string;
  // reads is what the values can read, where it is not what a blueprint's can.
  reads?: ExpressionVariable[];
  onChange: (values: Record<string, any>) => void;
  onText: (text: string) => void;
}) => {
  const { plane, revision, values } = props;
  const at = plane.revisions.find((r) => r.name === revision) || plane.revisions[0];
  // What the form can hold is settled as it opens, so that typing never swaps it for the code.
  const [schema] = useState(() =>
    settingsForm(at?.spec.parameters, values, props.given)?.map((f) =>
      props.given?.includes(f.jsonKey)
        ? { ...f, description: [t('Set by the blueprint'), f.description].filter(Boolean).join('. ') }
        : f
    )
  );
  return (
    <div className="ci-wide ci-edit-group">
      <div className="ci-edit-group-head">
        <h4>{t('Properties')}</h4>
      </div>
      {schema?.length === 0 && <div className="op-help">{t('Nothing to set')}</div>}
      {!!schema?.length && (
        <UISchema
          ref={props.form}
          mode="edit"
          submitted={props.submitted}
          uiSchema={schema as any}
          definition={{ type: 'plane', name: plane.metadata.name, description: '' }}
          value={values}
          onChange={(v: any) => props.onChange(v || {})}
          expressions={reading('plane', props.reads || planeVariables({ components: [] }, [], false), !props.reads)}
        />
      )}
      {!schema && (
        <>
          <CodeField language="yaml" value={props.text ?? asYAML(values)} onChange={props.onText} />
          <div className="op-help">
            {t('Parameters')}: {(at?.spec.parameters || []).map((p) => p.name).join(', ') || '-'}
          </div>
        </>
      )}
    </div>
  );
};

// stageIn is the stage of a plane of a blueprint, at the version that it names.
const stageIn = (planes: Plane[], p: WrittenBlueprintPlane): Stage => {
  const of = planes.find((x) => x.metadata.name === p.ref.name);
  return stageOf((of?.revisions.find((r) => r.name === p.ref.revision) || of?.revisions[0])?.spec);
};

const PlaneDialog = (props: {
  spec: WrittenBlueprint;
  planes: Plane[];
  stage: Stage;
  plane?: WrittenBlueprintPlane;
  onSave: (p: WrittenBlueprintPlane) => Promise<unknown>;
  onClose: () => void;
}) => {
  const was = props.plane;
  // What makes the cluster can't wait for what is set up on it.
  const all = (props.spec.planes || []).filter(
    (p) => props.stage === 'deploy' || stageIn(props.planes, p) === 'provision'
  );
  const others = (props.spec.planes || []).map((p) => p.name);
  const [of, setOf] = useState(was?.ref.name || '');
  const [name, setName] = useState(was?.name || '');
  const [revision, setRevision] = useState(was?.ref.revision);
  const [dependsOn, setDependsOn] = useState(was?.dependsOn || []);
  const [values, setValues] = useState(was?.properties);
  const [text, setText] = useState<string>();
  const [tried, setTried] = useState(false);
  const form = useRef<UISchema>(null);
  const plane = props.planes.find((p) => p.metadata.name === of);
  const wrong =
    !was &&
    (!checkName.test(name)
      ? 'Lower case letters, digits and hyphens'
      : others.includes(name) && 'This name is already in use');
  return (
    <EditDialog
      title={was ? 'Edit Plane' : 'Add Plane'}
      ok={was ? 'Save' : 'Add'}
      onSave={async () => {
        setTried(true);
        // The form checks every field once it knows that all were submitted.
        await Promise.resolve();
        const refused = await new Promise<unknown>((done) =>
          form.current ? form.current.validate(done) : done(undefined)
        );
        const set = text === undefined ? values : fromYAML(text);
        if (wrong || !of || refused || (text !== undefined && !set)) {
          throw {
            Message: t(
              text !== undefined && !set ? 'The properties are not valid YAML' : 'Check the highlighted fields'
            ),
          };
        }
        await props.onSave({
          name,
          ref: { name: of, ...(revision && { revision }) },
          ...(dependsOn.length && { dependsOn }),
          ...(!blank(set) && { properties: set }),
        });
      }}
      onClose={props.onClose}
    >
      <Field label="Plane" required error={tried && !of && 'This field is required.'}>
        <Select
          showSearch
          value={of || undefined}
          disabled={!!was}
          style={{ width: '100%' }}
          locale={locale().Select}
          placeholder={t('Choose a Plane')}
          aria-label="Plane"
          dataSource={props.planes
            .filter((p) => stageOf(p.revisions[0]?.spec || p.unpublished.spec) === props.stage)
            .map((p) => ({
              value: p.metadata.name,
              label: p.latest ? p.metadata.name : `${p.metadata.name} (${t('No Version Yet')})`,
              disabled: !p.latest,
            }))}
          onChange={(v: string) => {
            // The name goes by the plane until it is given another.
            if (!name || name === of) {
              setName(v);
            }
            setOf(v);
            setRevision(props.planes.find((p) => p.metadata.name === v)?.latest);
            setValues(undefined);
            setText(undefined);
          }}
        />
      </Field>
      <Field label="Version">
        <Select
          value={revision || newest}
          disabled={!of}
          style={{ width: '100%' }}
          aria-label="Version"
          dataSource={versionsOf(plane, revision)}
          onChange={(v: string) => setRevision(v || undefined)}
        />
      </Field>
      <TextField label="Name" required value={name} disabled={!!was} onChange={setName} error={tried && wrong} />
      <Field label="Depends On">
        <Select
          mode="multiple"
          value={dependsOn}
          style={{ width: '100%' }}
          locale={locale().Select}
          aria-label="Depends On"
          dataSource={canFollow(all, was?.name)}
          onChange={(v: string[]) => setDependsOn(v)}
        />
      </Field>
      {plane && (
        <PropertiesOf
          key={`${of}/${revision}`}
          plane={plane}
          revision={revision}
          submitted={tried}
          form={form}
          values={values}
          text={text}
          onChange={setValues}
          onText={setText}
        />
      )}
    </EditDialog>
  );
};

const RequirementDialog = (props: {
  b: Blueprint;
  spec: WrittenBlueprint;
  requirement?: Requirement;
  onSave: (r: Requirement) => Promise<unknown>;
  onClose: () => void;
}) => {
  const was = props.requirement;
  const [blueprints, setBlueprints] = useState<Blueprint[]>([]);
  const [blueprint, setBlueprint] = useState(was?.blueprint || '');
  const [name, setName] = useState(was?.name || '');
  const [version, setVersion] = useState(was?.version || '');
  const [sameLabels, setSameLabels] = useState(was?.sameLabels || []);
  const [use, setUse] = useState(was?.use || 'one');
  const [tried, setTried] = useState(false);
  useEffect(() => {
    listClusterBlueprints()
      .then((r) => setBlueprints(r?.blueprints || []))
      .catch(unread);
  }, []);
  const others = blueprints.filter(
    (x) => near(x.metadata, props.b.metadata) && x.metadata.name !== props.b.metadata.name
  );
  const latest = others.find((x) => x.metadata.name === blueprint)?.latest;
  const wrong =
    !was &&
    (!/^[A-Za-z_][A-Za-z0-9_]{0,62}$/.test(name)
      ? 'Letters, digits and underscores, starting with a letter'
      : (props.spec.requires || []).some((x) => x.name === name) && 'This name is already in use');
  return (
    <EditDialog
      title={was ? 'Edit Requirement' : 'New Requirement'}
      ok={was ? 'Save' : 'Add'}
      onSave={async () => {
        setTried(true);
        if (wrong || !blueprint || !version.trim()) {
          throw { Message: t('Check the highlighted fields') };
        }
        await props.onSave({
          name,
          blueprint,
          version: version.trim(),
          ...(sameLabels.length && { sameLabels }),
          use,
        });
      }}
      onClose={props.onClose}
    >
      <Field label="Blueprint" required error={tried && !blueprint && 'This field is required.'}>
        <Select
          showSearch
          value={blueprint || undefined}
          style={{ width: '100%' }}
          locale={locale().Select}
          aria-label="Blueprint"
          dataSource={others.map((x) => x.metadata.name)}
          onChange={(v: string) => {
            const at = versionOf(others.find((x) => x.metadata.name === v)?.latest).replace(/^v/, '');
            setBlueprint(v);
            if (!was && (!name || name === blueprint.replace(/-/g, '_'))) {
              setName(v.replace(/-/g, '_'));
            }
            setVersion(at ? `^${at}` : '');
          }}
        />
      </Field>
      <TextField
        label="Version"
        required
        value={version}
        onChange={setVersion}
        placeholder="^1.4.0"
        error={tried && !version.trim() && 'This field is required.'}
        help={
          <>
            {t('A range, such as ^1.4.0 or >=1.4.0 <3.0.0')}
            {latest && `. ${t('Latest is')} ${versionOf(latest)}`}
          </>
        }
      />
      <TextField label="Name" required value={name} disabled={!!was} onChange={setName} error={tried && wrong} />
      <Field label="Clusters">
        <Select
          value={use}
          style={{ width: '100%' }}
          aria-label="Clusters"
          dataSource={[
            { value: 'one', label: t('One Matching Cluster') },
            { value: 'all', label: t('All Matching Clusters') },
          ]}
          onChange={(v: 'one' | 'all') => setUse(v)}
        />
      </Field>
      <Field label="Same Labels" wide help={t('For example, region')}>
        <Select
          mode="tag"
          value={sameLabels}
          style={{ width: '100%' }}
          locale={locale().Select}
          aria-label="Same Labels"
          onChange={(v: string[]) => setSameLabels(v)}
        />
      </Field>
    </EditDialog>
  );
};

export type OpenPart = { of: 'plane'; stage: Stage; name?: string } | { of: 'requirement'; name?: string };

// PartDialog adds or changes a plane of a blueprint, or another blueprint that it requires.
export const PartDialog = (props: {
  b: Blueprint;
  open: OpenPart;
  editing: Edits;
  planes: Plane[];
  onClose: () => void;
}) => {
  const { b, open, editing, planes, onClose } = props;
  const { spec } = editing.edit;
  return open.of === 'plane' ? (
    <PlaneDialog
      spec={spec}
      planes={planes}
      stage={open.stage}
      plane={spec.planes?.find((x) => x.name === open.name)}
      onSave={(p) => editing.save((s) => ({ ...s, planes: putNamed(s.planes, p) }))}
      onClose={onClose}
    />
  ) : (
    <RequirementDialog
      b={b}
      spec={spec}
      requirement={spec.requires?.find((x) => x.name === open.name)}
      onSave={(r) => editing.save((s) => ({ ...s, requires: putNamed(s.requires, r) }))}
      onClose={onClose}
    />
  );
};

// RequirementEdit is what can be done with one that is written.
export const RequirementEdit = (props: { name: string; editing: Edits; onOpen: (o: OpenPart) => void }) => (
  <RowEdit
    name={props.name}
    onEdit={() => props.onOpen({ of: 'requirement', name: props.name })}
    onDelete={() =>
      askDelete(props.name, () => props.editing.save((s) => ({ ...s, requires: dropNamed(s.requires, props.name) })))
    }
  />
);

// PlanesEditor is the rows of the planes of one stage as they are written, each with its version to change in place.
export const PlanesEditor = (props: {
  b: Blueprint;
  stage: Stage;
  editing: Edits;
  planes?: Plane[];
  onOpen: (o: OpenPart) => void;
}) => {
  const { b, editing, planes } = props;
  const [saving, setSaving] = useState<string>();
  const move = (p: WrittenBlueprintPlane, revision?: string) => {
    setSaving(p.name);
    const { revision: _was, ...ref } = p.ref;
    editing
      .save((s) => ({ ...s, planes: putNamed(s.planes, { ...p, ref: { ...ref, ...(revision && { revision }) } }) }))
      .catch((e) => Message.error(refusal(e)))
      .finally(() => setSaving(undefined));
  };
  return (
    <>
      <Heads of={['Plane', 'Version', 'After', 'Properties', '']} />
      {inOrder(writtenIn(editing, props.stage, planes), (p) => p.dependsOn || []).map((p) => {
        const plane = planes?.find((x) => x.metadata.name === p.ref.name);
        const newer = plane?.latest && p.ref.revision && plane.latest !== p.ref.revision && plane.latest;
        return (
          <div className="row-list-row" key={p.name} data-part={`plane/${p.name}`}>
            <div className="row-list-main">
              <span className="ci-stack">
                <span>
                  <Link className="row-list-title" to={planeLink(p.ref.name, b.metadata.namespace)}>
                    {p.name}
                  </Link>
                  <Mark of={b.unpublished} section="planes" name={p.name} published={!!b.latest} />
                </span>
                {p.ref.name !== p.name && <span className="row-list-type">{p.ref.name}</span>}
              </span>
              <span className="ci-pick">
                <Select
                  value={p.ref.revision || newest}
                  disabled={!!saving}
                  aria-label={`${t('Version')} ${p.name}`}
                  dataSource={versionsOf(plane, p.ref.revision)}
                  onChange={(v: string) => move(p, v || undefined)}
                />
                {newer && (
                  <span className="ci-short">
                    {versionOf(newer)} {t('Available')}
                  </span>
                )}
              </span>
              <span>{p.dependsOn?.join(', ') || <span className="row-list-muted">-</span>}</span>
              <span className="row-list-code">
                {settingTexts(p).join(', ') || <span className="row-list-muted">-</span>}
              </span>
              <RowEdit
                name={p.name}
                onEdit={() => props.onOpen({ of: 'plane', stage: props.stage, name: p.name })}
                onDelete={() => askDelete(p.name, () => editing.save((s) => dropPlane(s, p.name)))}
              />
            </div>
          </div>
        );
      })}
    </>
  );
};

// writtenIn is the planes of one stage as they are written.
export const writtenIn = (editing: Edits, stage: Stage, planes: Plane[] = []) =>
  (editing.edit.spec.planes || []).filter((p) => stageIn(planes, p) === stage);

// PlanesToPublish is the version of each plane that publishing takes, and those of the definitions in it.
const PlanesToPublish = ({ editing, planes }: { editing: Edits; planes?: Plane[] }) => {
  // What is published is what the dialog opened with.
  const [{ spec, published }] = useState(editing.edit);
  if (!spec.planes?.length) {
    return null;
  }
  return (
    <>
      <h4 className="ci-publish-title">
        <Translation>Plane Versions</Translation>
      </h4>
      <div className="row-list ci-planes-to-publish">
        <Heads of={['Plane', 'Version', 'Definition Versions']} />
        {inOrder(spec.planes, (p) => p.dependsOn || []).map((p) => {
          const plane = planes?.find((x) => x.metadata.name === p.ref.name);
          const to = p.ref.revision || plane?.latest;
          const was = published?.planes?.find((x) => x.name === p.name)?.ref.revision;
          const used = definitionsOf(plane?.revisions.find((r) => r.name === to)?.spec, t('Latest'));
          return (
            <div className="row-list-row" key={p.name} data-plane={p.name}>
              <div className="row-list-main">
                <span className="row-list-title">{p.name}</span>
                <span>
                  {was && was !== to ? (
                    <span className="ci-tag ci-changed ci-moved">
                      {versionOf(was)} → {versionOf(to)}
                    </span>
                  ) : (
                    versionOf(to) || '-'
                  )}
                </span>
                <span className="row-list-type" title={used.join(', ')}>
                  {used.slice(0, 3).join(', ') || '-'}
                  {used.length > 3 && ` +${used.length - 3}`}
                </span>
              </div>
            </div>
          );
        })}
      </div>
    </>
  );
};

export const PublishBlueprint = (props: {
  b: Blueprint;
  editing: Edits;
  planes?: Plane[];
  reload: () => Promise<void>;
  onClose: () => void;
}) => {
  const { b, editing, planes, reload, onClose } = props;
  const { name, namespace = 'vela-system' } = b.metadata;
  return (
    <PublishDialog
      of="blueprints"
      metadata={b.metadata}
      latest={b.latest}
      now={b.unpublished}
      editing={editing}
      reload={reload}
      about={<PlanesToPublish editing={editing} planes={planes} />}
      note="Start a rollout to update clusters."
      published={async (version) => {
        const now = await getClusterBlueprint(namespace, name);
        if (now.unpublished.problem) {
          throw { Message: now.unpublished.problem };
        }
        return now.revisions.some((r) => r.version === version);
      }}
      // There is nothing to roll out where no cluster follows it.
      after={
        b.unpublished.editable && b.clusters.length
          ? (_version, close) => <StartRollout b={b} onClose={close} />
          : undefined
      }
      onClose={onClose}
    />
  );
};

export const NewBlueprint = connect()((props: { blueprints: Blueprint[]; onClose: () => void; dispatch?: any }) => (
  <NameDialog
    title="New Blueprint"
    ok="Create"
    taken={props.blueprints.map((b) => b.metadata)}
    onSave={async ({ name, namespace, description }) => {
      await createSpec('blueprints', { name, namespace, spec: { description } });
      props.dispatch?.(routerRedux.push(blueprintLink(name, namespace)));
    }}
    onClose={props.onClose}
  />
)) as unknown as (props: { blueprints: Blueprint[]; onClose: () => void }) => JSX.Element;
