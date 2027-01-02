import { Button, Checkbox, Form, Input, Loading, Select } from '@alifd/next';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { BiCodeBlock, BiLaptop } from 'react-icons/bi';

import type { DefinitionBase, DefinitionDetail, UIParam } from '@velaux/data';
import {
  detailComponentDefinition,
  detailPolicyDefinition,
  detailSourceDefinition,
  detailTraitDefinition,
  getComponentDefinitions,
  getPolicyDefinitions,
  getSourceDefinitions,
  getTraitDefinitions,
} from '../../api/definitions';
import { AwaitingType } from '../../components/AwaitingType';
import DefinitionPropertiesForm from '../../components/DefinitionPropertiesForm';
import { RedirectedNotice } from '../../components/RedirectedNotice';
import { pickerAddons } from '../../components/RequiresAddon';
import type { ExpressionContext } from '../../components/UISchema';
import { VersionSelect } from '../../components/VersionSelect';
import ExpressionEditor from '../../extends/ExpressionEditor';
import type { ExpressionVariable } from '../../extends/ExpressionEditor/completion';
import { suggestFilled } from '../../extends/ExpressionEditor/completion';
import { translated } from '../../extends/ExpressionEditor/translated';
import { checkName } from '../../utils/common';
import { typeShortName } from '../../utils/definitionType';
import { joinType, splitType } from '../../utils/definitionVersion';
import { enabledAddonNames } from '../../utils/enabledAddons';
import { locale } from '../../utils/locale';
import { pickerOption } from '../../utils/requiresAddon';
import { isUsable } from '../../utils/restrictions';
import { sourceBindingName, sourceNamePattern } from '../../utils/source';
import { asYAML, CodeField, EditDialog, Field, fromYAML, RowEdit, TextField } from './editing';
import { blank, canFollow, parameterDefault } from './edits';
import { eventVariables, suggestFilter } from './filter';
import { stageLabel } from './model';
import { t } from './shared';
import type {
  InPlace,
  Parameter,
  ParameterType,
  Stage,
  WrittenComponent,
  WrittenOutput,
  WrittenPlane,
  WrittenTrait,
  WrittenTrigger,
} from './types';

// reading is the expressions a form offers, over what they can read, which the server has no check for. paths is for those
// of a plane, which are only looked up, where a pool's are CEL.
export const reading = (surface: string, variables: ExpressionVariable[], paths?: boolean): ExpressionContext => ({
  appName: '',
  surface,
  unchecked: true,
  env: { enabled: true, optedIn: true, surface, variables, paths },
  onOptIn: () => Promise.resolve(true),
});

type Kind = 'component' | 'trait' | 'source' | 'policy';

const lists: Record<Kind, (of?: string) => Promise<{ definitions?: DefinitionBase[] }>> = {
  component: () => getComponentDefinitions(''),
  trait: (of) => getTraitDefinitions({ project: '', componentType: of || '' }),
  source: () => getSourceDefinitions(''),
  policy: () => getPolicyDefinitions(''),
};

const details: Record<Kind, (p: { project: string; name: string; revision?: string }) => Promise<DefinitionDetail>> = {
  component: detailComponentDefinition,
  trait: detailTraitDefinition,
  source: detailSourceDefinition,
  policy: detailPolicyDefinition,
};

type Typed = { type: string; properties?: any };

// useTyped is a type with its version and its properties, as they are being edited.
function useTyped(kind: Kind, was: Typed | undefined, componentType?: string) {
  const at = splitType(was?.type);
  const [type, setType] = useState(at.name);
  const [version, setVersion] = useState(at.version);
  const [properties, setProperties] = useState<any>(was?.properties);
  const [definitions, setDefinitions] = useState<DefinitionBase[]>([]);
  const [detail, setDetail] = useState<DefinitionDetail>();
  const [addons, setAddons] = useState<string[]>();
  const [loading, setLoading] = useState(!!at.name);
  const [valid, setValid] = useState(true);
  const [submitted, setSubmitted] = useState(false);
  const form = useRef<DefinitionPropertiesForm>(null);
  useEffect(() => {
    enabledAddonNames().then(setAddons);
    lists[kind](splitType(componentType).name).then((r) => setDefinitions((r?.definitions || []).filter(isUsable)));
  }, [kind, componentType]);
  useEffect(() => {
    if (!type) {
      return undefined;
    }
    let gone = false;
    setLoading(true);
    details[kind]({ project: '', name: type, revision: version })
      .then((r) => !gone && setDetail(r))
      .finally(() => !gone && setLoading(false));
    return () => {
      gone = true;
    };
  }, [kind, type, version]);
  return {
    kind,
    type,
    version,
    setVersion,
    properties,
    setProperties,
    definitions,
    detail,
    addons,
    loading,
    valid,
    setValid,
    submitted,
    form,
    isNew: !was,
    pick: (v: string) => {
      setType(v);
      setVersion(undefined);
      setProperties(undefined);
      setDetail(undefined);
    },
    // check gives the type and its properties once the form has nothing wrong with it, and nothing where it has.
    check: async (): Promise<Typed | undefined> => {
      setSubmitted(true);
      const wrong = await new Promise<string | undefined>((done) =>
        form.current ? form.current.validate(done, 'invalid') : done(undefined)
      );
      return wrong || !type ? undefined : { type: joinType(type, version), ...(!blank(properties) && { properties }) };
    },
  };
}

type TypedState = ReturnType<typeof useTyped>;

const TypeFields = ({ of }: { of: TypedState }) => (
  <>
    <Field label="Type" required error={of.submitted && !of.type && 'Choose a type'}>
      <Select
        showSearch
        value={of.type || undefined}
        disabled={!of.isNew}
        locale={locale().Select}
        placeholder={t('Choose a Type')}
        style={{ width: '100%' }}
        aria-label="Type"
        dataSource={of.definitions
          // A plane goes where its blueprint is used, so KubeVela refuses a topology.
          .filter((d) => of.kind !== 'policy' || d.name !== 'topology')
          .map((d) => pickerOption(d, of.addons, pickerAddons(of.addons).reason, t('current')))}
        onChange={(v: string) => of.pick(v)}
      />
    </Field>
    <Field label="Version">
      <VersionSelect
        named
        definitionType={of.kind}
        project=""
        name={of.type}
        value={of.version}
        onChange={of.setVersion}
      />
    </Field>
  </>
);

export const Group = (props: { title: string; aside?: React.ReactNode; children: React.ReactNode }) => (
  <div className="ci-wide ci-edit-group">
    <div className="ci-edit-group-head">
      <h4>{t(props.title)}</h4>
      {props.aside}
    </div>
    {props.children}
  </div>
);

const Properties = ({ of, reads }: { of: TypedState; reads: ExpressionVariable[] }) => {
  const [code, setCode] = useState(false);
  const schema = of.detail?.uiSchema as UIParam[] | undefined;
  return (
    <Group
      title="Properties"
      aside={
        !!schema?.length && (
          <Button
            onClick={() => setCode(!code)}
            title={t(code ? 'Switch to the native mode' : 'Switch to the coding mode')}
          >
            {code ? <BiLaptop size={14} /> : <BiCodeBlock size={14} />}
          </Button>
        )
      }
    >
      <Loading visible={of.loading} style={{ width: '100%' }}>
        <RedirectedNotice detail={of.detail} />
        {of.detail && schema && !schema.length && <div className="op-help">{t('Nothing to set')}</div>}
        {of.detail && (!schema || schema.length > 0) && (
          <DefinitionPropertiesForm
            key={of.type}
            ref={of.form}
            submitted={of.submitted}
            context={{}}
            value={of.properties}
            onChange={of.setProperties}
            enableCodeEdit={code}
            uiSchema={schema}
            definition={{ name: of.detail.name, type: of.kind, description: of.detail.description || '' }}
            onValidityChange={of.setValid}
            mode={of.isNew ? 'new' : 'edit'}
            // Nothing runs from what is not published, so nothing in it is fixed yet.
            deployed={false}
            expressions={reading(of.kind, reads, true)}
          />
        )}
      </Loading>
    </Group>
  );
};

export const nameHelp = 'Lower case letters, digits and hyphens';
const taken = 'This name is already in use';

// nameError is what is wrong with a name, where there is one that others already have.
export const nameError = (name: string, others: string[], pattern: RegExp, help: string) =>
  !pattern.test(name) ? help : others.includes(name) ? taken : undefined;

const TraitDialog = (props: {
  componentType: string;
  trait?: WrittenTrait;
  taken: string[];
  reads: ExpressionVariable[];
  onSave: (trait: WrittenTrait) => Promise<unknown>;
  onDelete?: () => void;
  onClose: () => void;
}) => {
  const of = useTyped('trait', props.trait, props.componentType);
  return (
    <EditDialog
      title={props.trait ? 'Edit Trait' : 'New Trait'}
      ok={props.trait ? 'Save' : 'Add'}
      disabled={!of.valid}
      extra={
        props.onDelete && (
          <Button warning onClick={props.onDelete} className="ci-delete-part">
            {t('Delete')}
          </Button>
        )
      }
      onSave={async () => {
        const typed = await of.check();
        if (!typed) {
          throw { Message: t('Check the highlighted fields') };
        }
        if (!props.trait && props.taken.includes(of.type)) {
          throw { Message: t('The component already has this trait') };
        }
        await props.onSave(typed);
      }}
      onClose={props.onClose}
    >
      <TypeFields of={of} />
      <AwaitingType ready={!!of.type}>
        <Properties of={of} reads={props.reads} />
      </AwaitingType>
    </EditDialog>
  );
};

// replaceTrait puts one in a component's traits in place of the one of its type, or at the end.
const replaceTrait = (all: WrittenTrait[] = [], one: WrittenTrait) => {
  const name = splitType(one.type).name;
  return all.some((x) => splitType(x.type).name === name)
    ? all.map((x) => (splitType(x.type).name === name ? one : x))
    : [...all, one];
};
const dropTrait = (all: WrittenTrait[] = [], type: string) => {
  const left = all.filter((x) => splitType(x.type).name !== splitType(type).name);
  return left.length ? left : undefined;
};

// ComponentTrait edits one trait of a component, or adds one, and saves the component with it.
export const ComponentTrait = (props: {
  component: WrittenComponent;
  type?: string;
  reads: ExpressionVariable[];
  onSave: (c: WrittenComponent) => Promise<unknown>;
  onDelete: (c: WrittenComponent) => void;
  onClose: () => void;
}) => {
  const c = props.component;
  const at = splitType(props.type).name;
  return (
    <TraitDialog
      componentType={c.type}
      trait={c.traits?.find((x) => splitType(x.type).name === at)}
      taken={(c.traits || []).map((x) => splitType(x.type).name)}
      reads={props.reads}
      onSave={(trait) => props.onSave({ ...c, traits: replaceTrait(c.traits, trait) })}
      onDelete={at ? () => props.onDelete({ ...c, traits: dropTrait(c.traits, at) }) : undefined}
      onClose={props.onClose}
    />
  );
};

export const ComponentDialog = (props: {
  spec: Pick<WrittenPlane, 'components'>;
  component?: WrittenComponent;
  title?: string;
  ok?: string;
  reads: ExpressionVariable[];
  onSave: (c: WrittenComponent) => Promise<unknown>;
  onClose: () => void;
}) => {
  const was = props.component;
  const of = useTyped('component', was);
  const [name, setName] = useState(was?.name || '');
  const [dependsOn, setDependsOn] = useState(was?.dependsOn || []);
  const [traits, setTraits] = useState(was?.traits);
  const [trait, setTrait] = useState<{ type?: string }>();
  const others = props.spec.components.map((c) => c.name);
  const wrong = was ? undefined : nameError(name, others, checkName, nameHelp);
  const opened = trait?.type && traits?.find((x) => x.type === trait.type);
  return (
    <>
      <EditDialog
        title={props.title || (was ? 'Edit Component' : 'New Component')}
        ok={props.ok}
        width={860}
        disabled={!of.valid}
        onSave={async () => {
          const typed = await of.check();
          if (!typed || wrong) {
            throw { Message: t('Check the highlighted fields') };
          }
          const { properties: _properties, ...kept } = was || {};
          await props.onSave({
            ...kept,
            name,
            ...typed,
            dependsOn: dependsOn.length ? dependsOn : undefined,
            traits: traits?.length ? traits : undefined,
          });
        }}
        onClose={props.onClose}
      >
        <TypeFields of={of} />
        <AwaitingType ready={!!of.type}>
          <TextField
            label="Name"
            required
            value={name}
            disabled={!!was}
            onChange={setName}
            error={of.submitted && wrong}
          />
          <Field label="Depends On">
            <Select
              mode="multiple"
              value={dependsOn}
              style={{ width: '100%' }}
              locale={locale().Select}
              aria-label="Depends On"
              dataSource={canFollow(props.spec.components, was?.name)}
              onChange={(v: string[]) => setDependsOn(v)}
            />
          </Field>
          <Group title="Traits" aside={<Button onClick={() => setTrait({})}>{t('New Trait')}</Button>}>
            {traits?.length ? (
              <div className="row-list ci-edit-traits">
                {traits.map((x) => (
                  <div className="row-list-row" key={x.type}>
                    <div className="row-list-main">
                      <span className="row-list-title">{splitType(x.type).name}</span>
                      <span className="row-list-type">{Object.keys(x.properties || {}).join(', ')}</span>
                      <RowEdit
                        name={x.type}
                        onEdit={() => setTrait({ type: x.type })}
                        onDelete={() => setTraits(dropTrait(traits, x.type))}
                      />
                    </div>
                  </div>
                ))}
              </div>
            ) : (
              <div className="op-help">{t('No traits')}</div>
            )}
          </Group>
          <Properties of={of} reads={props.reads} />
        </AwaitingType>
      </EditDialog>
      {trait && (
        <TraitDialog
          componentType={of.type}
          trait={opened || undefined}
          taken={(traits || []).map((x) => splitType(x.type).name)}
          reads={props.reads}
          onSave={async (one) => setTraits(replaceTrait(traits, one))}
          onClose={() => setTrait(undefined)}
        />
      )}
    </>
  );
};

type Source = NonNullable<WrittenPlane['sources']>[number];

export const SourceDialog = (props: {
  spec: WrittenPlane;
  source?: Source;
  reads: ExpressionVariable[];
  onSave: (s: Source) => Promise<unknown>;
  onClose: () => void;
}) => {
  const was = props.source;
  const of = useTyped('source', was);
  const [typed, setTyped] = useState<string>();
  const [auto, setAuto] = useState(!!was?.autoUpdate);
  const name = was?.name ?? typed ?? (of.type ? sourceBindingName(of.type) : '');
  const others = (props.spec.sources || []).map((s) => s.name);
  const wrong = was ? undefined : nameError(name, others, sourceNamePattern, 'Letters, digits and underscores');
  return (
    <EditDialog
      title={was ? 'Edit Source' : 'New Source'}
      disabled={!of.valid}
      onSave={async () => {
        const is = await of.check();
        if (!is || wrong) {
          throw { Message: t('Check the highlighted fields') };
        }
        await props.onSave({ name, ...is, ...(auto && { autoUpdate: true }) });
      }}
      onClose={props.onClose}
    >
      <TypeFields of={of} />
      <AwaitingType ready={!!of.type}>
        <TextField
          label="Name"
          required
          value={name}
          disabled={!!was}
          onChange={setTyped}
          error={of.submitted && wrong}
          help={name && <code>{`$(source.${name}.<field>)`}</code>}
        />
        <Field label="Changes Applied">
          <Checkbox checked={auto} onChange={setAuto} aria-label="Automatically">
            {t('Automatically')}
          </Checkbox>
        </Field>
        <Properties of={of} reads={props.reads} />
      </AwaitingType>
    </EditDialog>
  );
};

type Policy = NonNullable<WrittenPlane['policies']>[number];

export const PolicyDialog = (props: {
  spec: WrittenPlane;
  policy?: Policy;
  reads: ExpressionVariable[];
  onSave: (p: Policy) => Promise<unknown>;
  onClose: () => void;
}) => {
  const was = props.policy;
  const of = useTyped('policy', was);
  const [typed, setTyped] = useState<string>();
  const name = was?.name ?? typed ?? typeShortName(of.type);
  const others = (props.spec.policies || []).map((s) => s.name);
  const wrong = was ? undefined : nameError(name, others, checkName, nameHelp);
  return (
    <EditDialog
      title={was ? 'Edit Policy' : 'New Policy'}
      disabled={!of.valid}
      onSave={async () => {
        const is = await of.check();
        if (!is || wrong) {
          throw { Message: t('Check the highlighted fields') };
        }
        await props.onSave({ name, ...is });
      }}
      onClose={props.onClose}
    >
      <TypeFields of={of} />
      <AwaitingType ready={!!of.type}>
        <TextField
          label="Name"
          required
          value={name}
          disabled={!!was}
          onChange={setTyped}
          error={of.submitted && wrong}
        />
        <Properties of={of} reads={props.reads} />
      </AwaitingType>
    </EditDialog>
  );
};

// labelsOf reads labels typed as key=value.
const labelsOf = (all: string[]) =>
  Object.fromEntries(all.map((x) => [x.split('=')[0], x.split('=').slice(1).join('=')]));

export const TriggerDialog = (props: {
  spec: WrittenPlane;
  reads: ExpressionVariable[];
  trigger?: WrittenTrigger;
  onSave: (x: WrittenTrigger) => Promise<unknown>;
  onClose: () => void;
}) => {
  const was = props.trigger;
  const [name, setName] = useState(was?.name || '');
  const [type, setType] = useState(was?.source.type || 'cronjob');
  const [on, setOn] = useState<Record<string, any>>(was?.source.properties || {});
  const [labels, setLabels] = useState(
    Object.entries(was?.source.properties?.matchingLabels || {}).map(([k, v]) => `${k}=${v}`)
  );
  const [template, setTemplate] = useState(was?.operation.template || '');
  const [account, setAccount] = useState(was?.operation.serviceAccountName || '');
  const [filter, setFilter] = useState(was?.filter || '');
  const [cooldown, setCooldown] = useState(was?.cooldown || '');
  const [parameters, setParameters] = useState(asYAML(was?.operation.parameters));
  const [tried, setTried] = useState(false);
  const scheduled = type === 'cronjob';
  const others = (props.spec.triggers || []).map((x) => x.name);
  const wrong = was ? undefined : nameError(name, others, checkName, nameHelp);
  const set = (k: string) => (v: string) => setOn({ ...on, [k]: v || undefined });
  const needs = (v?: string) => tried && !v?.trim() && 'This field is required.';
  const badLabel = labels.some((x) => !/^[^=\s]+=[^=\s]*$/.test(x));
  const given = fromYAML(parameters);
  const event = useMemo(() => eventVariables(type, on.kind), [type, on.kind]);
  const filtering = useMemo(() => ({ suggest: (before: string) => translated(suggestFilter(before, event)) }), [event]);
  // An Operation keeps its parameters as they are, so KubeVela refuses a source in them.
  const reads = props.reads.filter((v) => v.name !== 'source');
  return (
    <EditDialog
      title={was ? 'Edit Trigger' : 'New Trigger'}
      onSave={async () => {
        setTried(true);
        const missing = scheduled
          ? !on.schedule
          : !on.apiVersion || !on.kind || badLabel || (!on.name && !labels.length);
        if (wrong || missing || !template.trim() || !account.trim() || !given) {
          throw { Message: t('Check the highlighted fields') };
        }
        const { matchingLabels: _labels, ...rest } = on;
        await props.onSave({
          ...was,
          name,
          source: {
            type,
            properties: { ...rest, ...(!scheduled && labels.length && { matchingLabels: labelsOf(labels) }) },
          },
          filter: filter.trim() || undefined,
          cooldown: cooldown.trim() || undefined,
          operation: {
            template: template.trim(),
            serviceAccountName: account.trim(),
            parameters: blank(given) ? undefined : given,
          },
        });
      }}
      onClose={props.onClose}
    >
      <TextField label="Name" required value={name} disabled={!!was} onChange={setName} error={tried && wrong} />
      <Field label="Runs">
        <Select
          value={type}
          style={{ width: '100%' }}
          aria-label="Runs"
          dataSource={[
            { value: 'cronjob', label: t('On a Schedule') },
            { value: 'resource-watcher', label: t('When a Resource Changes') },
          ]}
          onChange={(v: any) => {
            setType(v);
            setOn({});
            setLabels([]);
          }}
        />
      </Field>
      {scheduled ? (
        <>
          <TextField
            label="Schedule"
            required
            value={on.schedule}
            onChange={set('schedule')}
            placeholder="0 6 * * MON-FRI"
            error={needs(on.schedule)}
            help={t('Minute, hour, day, month, weekday')}
          />
          <TextField
            label="Time Zone"
            value={on.timeZone}
            onChange={set('timeZone')}
            placeholder="Europe/Dublin"
            help={t('Default: UTC')}
          />
        </>
      ) : (
        <>
          <TextField
            label="API Version"
            required
            value={on.apiVersion}
            onChange={set('apiVersion')}
            placeholder="v1"
            error={needs(on.apiVersion)}
          />
          <TextField
            label="Kind"
            required
            value={on.kind}
            onChange={set('kind')}
            placeholder="ConfigMap"
            error={needs(on.kind) || (on.kind === 'Secret' && 'Secrets cannot be watched')}
            help={t("On the hub, in the plane's namespace")}
          />
          <TextField
            label="Resource Name"
            value={on.name}
            onChange={set('name')}
            error={tried && !on.name && !labels.length && 'Set a name or labels'}
          />
          <Field label="Labels" error={badLabel && 'Write each as key=value'}>
            <Select
              mode="tag"
              value={labels}
              style={{ width: '100%' }}
              aria-label="Labels"
              placeholder="app=gateway"
              onChange={(v: string[]) => setLabels(v)}
            />
          </Field>
        </>
      )}
      <TextField
        label="Operation Template"
        required
        value={template}
        onChange={setTemplate}
        error={needs(template)}
        help={t("In the plane's namespace or vela-system")}
      />
      <TextField
        label="Service Account"
        required
        value={account}
        onChange={setAccount}
        error={needs(account)}
        help={t("In the plane's namespace")}
      />
      <Field
        label="Filter"
        help={
          !scheduled && (
            <>
              {t('Such as')} <code>context.event.type == &quot;update&quot;</code>
            </>
          )
        }
      >
        <ExpressionEditor appName="" surface="" label="Filter" cue={filtering} value={filter} onChange={setFilter} />
      </Field>
      <TextField label="Cooldown" value={cooldown} onChange={setCooldown} placeholder="10m" />
      <Field
        label="Operation Parameters"
        wide
        error={!given && 'This is not valid YAML'}
        help={
          <>
            {t('Such as')} <code>$(context.cluster.name)</code>
          </>
        }
      >
        <CodeField
          language="yaml"
          value={parameters}
          onChange={setParameters}
          suggest={(before) => translated(suggestFilled(before, reads))}
        />
      </Field>
    </EditDialog>
  );
};

export const parameterTypes: Record<ParameterType, string> = {
  string: 'Text',
  int: 'Whole Number',
  number: 'Number',
  bool: 'True or False',
};

export const ParameterDialog = (props: {
  all: Parameter[];
  parameter?: Parameter;
  onSave: (p: Parameter) => Promise<unknown>;
  onClose: () => void;
}) => {
  const was = props.parameter;
  const [name, setName] = useState(was?.name || '');
  const [type, setType] = useState<ParameterType>(was?.type || 'string');
  const [description, setDescription] = useState(was?.description || '');
  const [text, setText] = useState(was?.default === undefined ? '' : String(was.default));
  const [required, setRequired] = useState(was ? !!was.required : false);
  const [tried, setTried] = useState(false);
  const wrong = was
    ? undefined
    : nameError(
        name,
        props.all.map((p) => p.name),
        /^[A-Za-z][A-Za-z0-9_]*$/,
        'Letters, digits and underscores'
      );
  const value = parameterDefault(type, text);
  return (
    <EditDialog
      title={was ? 'Edit Parameter' : 'New Parameter'}
      onSave={async () => {
        setTried(true);
        if (wrong || value === null) {
          throw { Message: t('Check the highlighted fields') };
        }
        await props.onSave({
          name,
          type,
          description: description.trim() || undefined,
          default: value,
          required: (value === undefined && required) || undefined,
        });
      }}
      onClose={props.onClose}
    >
      <TextField
        label="Name"
        required
        value={name}
        disabled={!!was}
        onChange={setName}
        error={tried && wrong}
        help={name && <code>{`$(parameter.${name})`}</code>}
      />
      <Field label="Type">
        <Select
          value={type}
          style={{ width: '100%' }}
          aria-label="Type"
          dataSource={Object.entries(parameterTypes).map(([k, label]) => ({ value: k, label: t(label) }))}
          onChange={(v: any) => {
            setType(v);
            setText('');
          }}
        />
      </Field>
      <Field label="Default" error={value === null && 'Not a value of this type'}>
        {type === 'bool' ? (
          <Select
            hasClear
            value={text || undefined}
            style={{ width: '100%' }}
            aria-label="Default"
            dataSource={['true', 'false']}
            onChange={(v: string) => setText(v || '')}
          />
        ) : (
          <Input value={text} onChange={setText} aria-label="Default" />
        )}
      </Field>
      <Field label="Required">
        <Checkbox checked={value === undefined && required} disabled={value !== undefined} onChange={setRequired}>
          {t('Required')}
        </Checkbox>
      </Field>
      <TextField label="Description" wide value={description} onChange={setDescription} />
    </EditDialog>
  );
};

// ParameterCode edits the parameters of a plane as CUE, which is where those that are more than plain values are written.
export const ParameterCode = (props: {
  value: string;
  onSave: (cue: string) => Promise<unknown>;
  onClose: () => void;
}) => {
  const [cue, setCue] = useState(props.value);
  return (
    <EditDialog title="Edit Parameters as CUE" onSave={() => props.onSave(cue)} onClose={props.onClose}>
      <div className="ci-wide">
        <CodeField language="cue" value={cue} onChange={setCue} />
      </div>
    </EditDialog>
  );
};

export const OutputDialog = (props: {
  spec: WrittenPlane;
  output?: WrittenOutput;
  onSave: (o: WrittenOutput) => Promise<unknown>;
  onClose: () => void;
}) => {
  const was = props.output;
  const [name, setName] = useState(was?.name || '');
  const [component, setComponent] = useState(was?.valueFrom.component || '');
  const [kind, setKind] = useState(was?.valueFrom.kind || '');
  const [path, setPath] = useState(was?.valueFrom.fieldPath || '');
  const [tried, setTried] = useState(false);
  const wrong = was
    ? undefined
    : nameError(
        name,
        (props.spec.outputs || []).map((o) => o.name),
        /^[A-Za-z0-9]([-_A-Za-z0-9]*[A-Za-z0-9])?$/,
        'Letters, digits, hyphens and underscores'
      );
  const secret = kind.trim() === 'Secret' && 'Outputs cannot come from a Secret';
  return (
    <EditDialog
      title={was ? 'Edit Output' : 'New Output'}
      onSave={async () => {
        setTried(true);
        if (wrong || secret || !component || !path.trim()) {
          throw { Message: t('Check the highlighted fields') };
        }
        await props.onSave({
          name,
          valueFrom: { component, kind: kind.trim() || undefined, fieldPath: path.trim() },
        });
      }}
      onClose={props.onClose}
    >
      <TextField label="Name" required value={name} disabled={!!was} onChange={setName} error={tried && wrong} />
      <Field label="Component" required error={tried && !component && 'This field is required.'}>
        <Select
          value={component || undefined}
          style={{ width: '100%' }}
          aria-label="Component"
          dataSource={props.spec.components.map((c) => c.name)}
          onChange={(v: string) => setComponent(v)}
        />
      </Field>
      <TextField
        label="Kind"
        value={kind}
        onChange={setKind}
        placeholder="Service"
        error={secret}
        help={t("Default: the component's workload")}
      />
      <TextField
        label="Field"
        required
        value={path}
        onChange={setPath}
        placeholder="status.loadBalancer.ingress[0].ip"
        error={tried && !path.trim() && 'This field is required.'}
      />
    </EditDialog>
  );
};

type Details = Pick<WrittenPlane, 'description' | 'namespace' | 'requirements' | 'inPlace'>;

export const DetailsDialog = (props: {
  description?: string;
  // namespace is where a plane puts what names none. A blueprint has no such thing.
  namespace?: string;
  // kubernetes is the oldest version of Kubernetes that it is for.
  kubernetes?: string;
  // inPlace is there for a plane that makes clusters. of is the names of its parameters.
  inPlace?: InPlace & { of: string[] };
  onSave: (to: Details) => Promise<unknown>;
  onClose: () => void;
}) => {
  const { inPlace } = props;
  const [description, setDescription] = useState(props.description || '');
  const [namespace, setNamespace] = useState(props.namespace);
  const [kubernetes, setKubernetes] = useState(props.kubernetes || '');
  const [from, setFrom] = useState(inPlace?.from || '');
  const [parameters, setParameters] = useState(inPlace?.parameters || []);
  const wrong = !!kubernetes.trim() && !/^v?\d+\.\d+(\.\d+)?$/.test(kubernetes.trim()) && 'A version, such as 1.33';
  return (
    <EditDialog
      title="Edit Details"
      width={520}
      disabled={!!wrong}
      onSave={() =>
        props.onSave({
          description: description.trim() || undefined,
          requirements: kubernetes.trim() ? { kubernetes: { minVersion: kubernetes.trim() } } : undefined,
          ...(props.namespace !== undefined && { namespace: namespace?.trim() || undefined }),
          ...(inPlace && {
            inPlace:
              from.trim() || parameters.length
                ? { ...(from.trim() && { from: from.trim() }), ...(parameters.length && { parameters }) }
                : undefined,
          }),
        })
      }
      onClose={props.onClose}
    >
      <TextField label="Description" wide value={description} onChange={setDescription} />
      <TextField
        label="Minimum Kubernetes Version"
        wide
        value={kubernetes}
        onChange={setKubernetes}
        placeholder="1.33"
        error={wrong}
      />
      {props.namespace !== undefined && (
        <TextField
          label="Install Namespace"
          wide
          value={namespace}
          onChange={setNamespace}
          placeholder="vela-system"
          help={t('Created if missing')}
        />
      )}
      {inPlace && (
        <>
          <Group title="Updated in Place">
            <div className="op-help">{t('Any other change replaces the cluster.')}</div>
          </Group>
          <Field label="Parameters" wide>
            <Select
              mode="multiple"
              value={parameters}
              style={{ width: '100%' }}
              locale={locale().Select}
              aria-label="Parameters"
              dataSource={[...new Set([...inPlace.of, ...parameters])]}
              onChange={(v: string[]) => setParameters(v)}
            />
          </Field>
          <TextField
            label="From Version"
            wide
            value={from}
            onChange={setFrom}
            placeholder="^1.2"
            help={t('A range, such as ^1.4.0 or >=1.4.0 <3.0.0')}
          />
        </>
      )}
    </EditDialog>
  );
};

// NameDialog names a new plane or blueprint.
export const NameDialog = (props: {
  title: string;
  ok: string;
  taken: Array<{ name: string; namespace?: string }>;
  // staged is whether it has a stage, which a blueprint does not.
  staged?: boolean;
  // onSave gives nothing where another dialog takes this one's place.
  onSave: (made: { name: string; namespace: string; description?: string; stage?: Stage }) => Promise<unknown> | void;
  onClose: () => void;
}) => {
  const namespaces = [...new Set(['vela-system', ...props.taken.map((x) => x.namespace || 'vela-system')])].sort();
  const [name, setName] = useState('');
  const [namespace, setNamespace] = useState('vela-system');
  const [description, setDescription] = useState('');
  const [stage, setStage] = useState<Stage>('deploy');
  const [tried, setTried] = useState(false);
  const others = props.taken.filter((x) => (x.namespace || 'vela-system') === namespace).map((x) => x.name);
  const wrong = nameError(name, others, checkName, nameHelp);
  return (
    <EditDialog
      title={props.title}
      ok={props.ok}
      width={520}
      onSave={() => {
        setTried(true);
        return wrong
          ? undefined
          : props.onSave({
              name,
              namespace,
              description: description.trim() || undefined,
              ...(props.staged && { stage }),
            });
      }}
      onClose={props.onClose}
    >
      <TextField label="Name" required wide value={name} onChange={setName} error={tried && wrong} />
      {props.staged && (
        <Field label="Plane Stage" wide>
          <Select
            value={stage}
            style={{ width: '100%' }}
            aria-label="Stage"
            dataSource={(['provision', 'deploy'] as const).map((s) => ({ value: s, label: t(stageLabel[s]) }))}
            onChange={(v: Stage) => setStage(v)}
          />
        </Field>
      )}
      <TextField label="Description" wide value={description} onChange={setDescription} />
      {namespaces.length > 1 && (
        <Form.Item label={t('Namespace')} className="ci-wide">
          <Select
            value={namespace}
            style={{ width: '100%' }}
            dataSource={namespaces}
            aria-label="Namespace"
            onChange={(v: string) => setNamespace(v)}
          />
        </Form.Item>
      )}
    </EditDialog>
  );
};
