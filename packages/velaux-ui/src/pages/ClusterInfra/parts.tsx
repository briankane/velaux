import { Button, Select } from '@alifd/next';
import { Link } from 'dva/router';
import React, { useRef, useState } from 'react';

import type UISchema from '../../components/UISchema';
import type { ExpressionVariable } from '../../extends/ExpressionEditor/completion';
import { locale } from '../../utils/locale';
import { PropertiesOf } from './blueprint-editor';
import { EditDialog, Field, fromYAML, Mark, RowEdit, TextField } from './editing';
import { blank, settingTexts } from './edits';
import { inOrder, planeLink, sharedLink } from './model';
import type { Part } from './pool-edits';
import { partsOf } from './pool-edits';
import { useBlueprints, usePlanesIn, useShared } from './setup';
import { Heads, Section, t } from './shared';
import type { Blueprint, BlueprintRef, FleetCluster, SpecChange, Stage } from './types';

export interface Choices {
  blueprints?: Blueprint[];
  shared?: FleetCluster[];
  // parts is the planes of the blueprint that is chosen, once they are read.
  parts?: Part[];
}

// useChoices is what clusters of a namespace can be made with, and the planes of the version of a blueprint they start on.
export function useChoices(namespace: string, ref?: BlueprintRef, wanted = true): Choices {
  const blueprints = useBlueprints(namespace, wanted);
  const planes = usePlanesIn(namespace, wanted);
  const shared = useShared(namespace, wanted);
  const at = blueprints?.find((b) => b.metadata.name === ref?.name);
  const spec = at?.revisions.find((r) => r.name === (ref?.revision || at.latest))?.spec;
  return { blueprints, shared, parts: spec && planes && partsOf(spec, planes) };
}

type Uses = Record<string, { name: string }>;

export const outputsOf = (all: FleetCluster[] | undefined, name: string) =>
  (all?.find((c) => c.metadata.name === name)?.shared?.plane.outputs || []).map((o) => o.name);

const SharedDialog = (props: {
  uses: Uses;
  all: FleetCluster[];
  alias?: string;
  ok?: string;
  onSave: (uses: Uses) => Promise<unknown>;
  onClose: () => void;
}) => {
  const { uses, all, alias: was } = props;
  const [typed, setTyped] = useState(was);
  const [name, setName] = useState(was ? uses[was]?.name : '');
  const [tried, setTried] = useState(false);
  const alias = typed ?? name.replace(/[^A-Za-z0-9_]/g, '_');
  const wrong = aliasError(alias, was ? [] : Object.keys(uses));
  return (
    <EditDialog
      title={was ? `${t('Edit')} ${was}` : 'Add Shared Infrastructure'}
      ok={props.ok || (was ? 'Save' : 'Add')}
      width={600}
      onSave={async () => {
        setTried(true);
        if (wrong || !name) {
          throw { Message: t('Check the highlighted fields') };
        }
        await props.onSave({ ...uses, [alias]: { name } });
      }}
      onClose={props.onClose}
    >
      <SharedSelect all={all} value={name} error={tried && !name && 'This field is required.'} onChange={setName} />
      <TextField
        label="Alias"
        required
        value={alias}
        disabled={!!was}
        error={tried && wrong}
        help={alias && <code>{`$(context.shared.${alias}.<output>)`}</code>}
        onChange={setTyped}
      />
    </EditDialog>
  );
};

export const aliasError = (alias: string, others: string[]): string | undefined => {
  if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(alias)) {
    return 'Letters, digits and underscores, starting with a letter';
  }
  return others.includes(alias) ? 'This name is already in use' : undefined;
};

export const SharedSelect = (props: {
  all: FleetCluster[];
  value: string;
  error?: string | false;
  onChange: (name: string) => void;
}) => (
  <Field label="Shared Infrastructure" required error={props.error}>
    <Select
      showSearch
      value={props.value || undefined}
      style={{ width: '100%' }}
      locale={locale().Select}
      aria-label="Shared Infrastructure"
      dataSource={props.all.map((c) => c.metadata.name)}
      onChange={(v: string) => props.onChange(v)}
    />
  </Field>
);

const none = <span className="row-list-muted">-</span>;

// SharedUses is the shared infrastructure that is used, by the name it is read by. remove asks before one is taken out.
export const SharedUses = (props: {
  title: string;
  uses?: Uses;
  all?: FleetCluster[];
  namespace: string;
  ok?: string;
  changes?: SpecChange[];
  remove: (alias: string, onOk: () => Promise<unknown>) => void;
  onChange?: (uses?: Uses) => Promise<unknown>;
}) => {
  const { uses = {}, all, onChange } = props;
  const [open, setOpen] = useState<{ alias?: string }>();
  const without = (alias: string) => {
    const left = Object.fromEntries(Object.entries(uses).filter(([k]) => k !== alias));
    return Object.keys(left).length ? left : undefined;
  };
  const rows = Object.entries(uses);
  return (
    <Section
      title={props.title}
      aside={
        onChange && (
          <Button disabled={!all} onClick={() => setOpen({})}>
            {t('Add')}
          </Button>
        )
      }
    >
      {rows.length ? (
        <div className="row-list ci-parts ci-part-setup" data-parts="shared">
          <Heads of={['Alias', 'Name', 'Outputs', '']} />
          {rows.map(([alias, { name }]) => (
            <div className="row-list-row" key={alias} data-part={`shared/${alias}`}>
              <div className="row-list-main">
                <span className="row-list-title">
                  {alias}
                  <Mark of={{ changes: props.changes }} section="shared" name={alias} published={!!props.changes} />
                </span>
                <Link to={sharedLink(name, props.namespace)}>{name}</Link>
                {outputsOf(all, name).length ? (
                  <span className="row-list-code">{outputsOf(all, name).join(', ')}</span>
                ) : (
                  none
                )}
                {onChange ? (
                  <RowEdit
                    name={alias}
                    onEdit={() => all && setOpen({ alias })}
                    onDelete={() => props.remove(alias, () => onChange(without(alias)))}
                  />
                ) : (
                  <span />
                )}
              </div>
            </div>
          ))}
        </div>
      ) : (
        <div className="ci-none">{t('No shared infrastructure')}</div>
      )}
      {open && all && onChange && (
        <SharedDialog
          uses={uses}
          all={all}
          alias={open.alias}
          ok={props.ok}
          onSave={onChange}
          onClose={() => setOpen(undefined)}
        />
      )}
    </Section>
  );
};

type Properties = Record<string, Record<string, any>>;

const PropertiesDialog = (props: {
  part: Part;
  value?: Record<string, any>;
  reads: ExpressionVariable[];
  onSave: (value?: Record<string, any>) => void;
  onClose: () => void;
}) => {
  const { part } = props;
  const [values, setValues] = useState(props.value);
  const [text, setText] = useState<string>();
  const [tried, setTried] = useState(false);
  const form = useRef<UISchema>(null);
  return (
    <EditDialog
      title={`${t('Edit')} ${part.name}`}
      ok="Done"
      onSave={async () => {
        setTried(true);
        // The form checks every field once it knows that all were submitted.
        await Promise.resolve();
        const refused = await new Promise<unknown>((done) =>
          form.current ? form.current.validate(done) : done(undefined)
        );
        const set = text === undefined ? values : fromYAML(text);
        if (text !== undefined && !set) {
          throw { Message: t('The properties are not valid YAML') };
        }
        if (refused) {
          throw { Message: t('Check the highlighted fields') };
        }
        const kept = Object.fromEntries(Object.entries(set || {}).filter(([, v]) => !blank(v)));
        props.onSave(blank(kept) ? undefined : kept);
      }}
      onClose={props.onClose}
    >
      <PropertiesOf
        plane={part.plane!}
        revision={part.revision}
        given={part.given}
        submitted={tried}
        form={form}
        values={values}
        text={text}
        reads={props.reads}
        onChange={setValues}
        onText={setText}
      />
    </EditDialog>
  );
};

// PartsOf is the planes of one stage with what is set on each.
export const PartsOf = (props: {
  stage: Stage;
  parts?: Part[];
  namespace: string;
  properties?: Properties;
  reads: ExpressionVariable[];
  changes?: SpecChange[];
  onChange: (properties?: Properties) => void;
}) => {
  const { parts, properties = {}, onChange } = props;
  const [open, setOpen] = useState<Part>();
  const all = inOrder(parts || [], (p) => p.dependsOn || []).filter((p) => p.stage === props.stage);
  if (!all.length) {
    return <div className="ci-none">{t(parts ? 'No planes' : 'Loading')}</div>;
  }
  return (
    <div className="row-list ci-parts ci-part-setup" data-parts={props.stage}>
      <Heads of={['Plane', 'After', 'Properties', '']} />
      {all.map((p) => {
        const set = settingTexts({ name: p.name, ref: { name: p.ref }, properties: properties[p.name] }).join(', ');
        return (
          <div className="row-list-row" key={p.name} data-part={`plane/${p.name}`}>
            <div className="row-list-main">
              <span>
                <Link className="row-list-title" to={planeLink(p.ref, props.namespace)}>
                  {p.name}
                </Link>
                <Mark of={{ changes: props.changes }} section="properties" name={p.name} published={!!props.changes} />
              </span>
              <span className="row-list-type">{p.dependsOn?.join(', ') || '-'}</span>
              {set ? (
                <span className="row-list-code" title={set}>
                  {set}
                </span>
              ) : (
                none
              )}
              {p.plane && p.spec?.parameters?.length ? <RowEdit name={p.name} onEdit={() => setOpen(p)} /> : <span />}
            </div>
          </div>
        );
      })}
      {open && (
        <PropertiesDialog
          part={open}
          value={properties[open.name]}
          reads={props.reads}
          onSave={(value) => {
            const { [open.name]: _was, ...rest } = properties;
            const next = value ? { ...properties, [open.name]: value } : rest;
            onChange(Object.keys(next).length ? next : undefined);
          }}
          onClose={() => setOpen(undefined)}
        />
      )}
    </div>
  );
};
