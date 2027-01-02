import { Button, Message, Select } from '@alifd/next';
import { connect } from 'dva';
import { routerRedux } from 'dva/router';
import React, { useEffect, useRef, useState } from 'react';
import { AiOutlineDelete } from 'react-icons/ai';

import { createSetup, getSetup } from '../../api/clusterInfra';
import { PageHeader } from '../../components/PageHeader';
import { RowAction } from '../../components/RowAction';
import UISchema from '../../components/UISchema';
import { checkName } from '../../utils/common';
import { EditDialog, Field, refusal, TextField } from './editing';
import { namespaceOf, poolLink } from './model';
import { aliasError, SharedSelect, useChoices } from './parts';
import { Group, nameError, nameHelp, reading } from './plane-parts';
import { copied, fromForm, partsForm, poolVariables, setOnly, sizeFrom, sizeInto, toForm, unset } from './pool-edits';
import { LifecycleOperations } from './pool-operations';
import { SizeDialog, sizeError, SizeFields } from './pool-size';
import { Template } from './pool-template';
import { asPerson, BlueprintFields, LeaveWarning, may } from './setup';
import type { Person } from './setup';
import { say, t, unread } from './shared';
import type { BlueprintRef, Pool, Stage, WrittenPool } from './types';

const list = '/cluster-pools';
const page = `${list}/new`;

// Start is what the dialog hands to the page. It is kept here and not in the browser's history, since what is set can be a
// password.
interface Start {
  name: string;
  namespace: string;
  copyFrom?: string;
  spec: WrittenPool;
}
let begun: Start | undefined;

type Use = [alias: string, name: string];

const Dialog = (props: { pools: Pool[]; onClose: () => void; dispatch?: any } & Person) => {
  const { pools, userInfo } = props;
  const namespaces = [...new Set(['vela-system', ...pools.map((p) => namespaceOf(p.metadata))])].sort();
  const [namespace, setNamespace] = useState('vela-system');
  const [name, setName] = useState('');
  const [copyFrom, setCopyFrom] = useState('');
  const [from, setFrom] = useState<WrittenPool>();
  const [ref, setRef] = useState<BlueprintRef>();
  const [uses, setUses] = useState<Use[]>([]);
  const [values, setValues] = useState<Record<Stage, Record<string, any>>>({ provision: {}, deploy: {} });
  const [size, setSize] = useState(sizeFrom());
  const [tried, setTried] = useState(false);
  const { blueprints, shared, parts } = useChoices(namespace, ref);
  const forms = { provision: useRef<UISchema>(null), deploy: useRef<UISchema>(null) };
  // An answer that comes once another was asked for is not used.
  const asked = useRef('');
  const near = pools.filter((p) => namespaceOf(p.metadata) === namespace);
  const wrong =
    nameError(
      name,
      near.map((p) => p.metadata.name),
      checkName,
      nameHelp
    ) ||
    (name.length > 40 && 'Up to 40 characters');
  const badSize = sizeError(size);
  const used = Object.fromEntries(uses.map(([alias, x]) => [alias, { name: x }]));
  const badUse = ([alias, x]: Use, i: number) =>
    !x ||
    aliasError(
      alias,
      uses.filter((_, j) => j !== i).map(([a]) => a)
    );
  const putUse = (i: number, use: Use) => setUses(uses.map((u, j) => (i === j ? use : u)));
  const base: WrittenPool = from ? copied(from, copyFrom, name) : { template: { spec: { mode: 'provision' } } };
  const reads = poolVariables({ ...base.template, spec: { ...base.template.spec, shared: used } }, shared);
  const reset = (to?: BlueprintRef) => {
    setRef(to);
    setValues({ provision: {}, deploy: {} });
  };
  const copy = async (v: string) => {
    setCopyFrom(v);
    setFrom(undefined);
    asked.current = v;
    const pool = near.find((p) => p.metadata.name === v);
    if (!pool) {
      return;
    }
    const { spec } = await getSetup<WrittenPool>('pools', pool.metadata);
    if (asked.current !== v) {
      return;
    }
    const is = spec.template.spec;
    setFrom(spec);
    setRef(is.blueprintRef);
    setSize(sizeFrom(spec));
    setUses(Object.entries(is.shared || {}).map(([alias, x]): Use => [alias, x.name]));
    setValues({ provision: toForm(is.properties), deploy: toForm(is.properties) });
  };
  const fields = (stage: Stage, n: number, title: string) => {
    const schema = partsForm((parts || []).filter((p) => p.stage === stage));
    // What was copied and is more than a plain value stays as it is.
    const kept = Object.entries(values[stage]).filter(([k]) => !schema.some((f) => f.jsonKey === k));
    return schema.length ? (
      <Group title={`${n}. ${t(title)}`}>
        <UISchema
          key={`${copyFrom}/${!!from}/${ref?.name}/${ref?.revision || ''}`}
          ref={forms[stage]}
          mode="edit"
          submitted={tried}
          uiSchema={schema as any}
          definition={{ type: 'plane', name: stage, description: '' }}
          value={values[stage]}
          onChange={(v: any) => setValues((was) => ({ ...was, [stage]: { ...v, ...Object.fromEntries(kept) } }))}
          expressions={reading('plane', reads)}
        />
      </Group>
    ) : null;
  };
  const next = async () => {
    setTried(true);
    // The forms check every field once they know that all were submitted.
    await Promise.resolve();
    const refused = await Promise.all(
      Object.values(forms).map(
        ({ current }) => new Promise<unknown>((done) => (current ? current.validate(done) : done(undefined)))
      )
    );
    if (wrong || !ref || !parts || badSize || uses.some(badUse) || refused.some(Boolean)) {
      throw { Message: t(badSize || 'Check the highlighted fields') };
    }
    // What the forms do not hold is what was copied, and is left to the page.
    const stages = Object.fromEntries(parts.map((p) => [p.name, p.stage]));
    const properties = fromForm(
      Object.fromEntries(
        (['provision', 'deploy'] as const).flatMap((stage) =>
          Object.entries(values[stage]).filter(([k]) => stages[k.split('/')[0]] === stage)
        )
      )
    );
    const { template } = base;
    begun = {
      name,
      namespace,
      ...(copyFrom && { copyFrom }),
      spec: {
        ...sizeInto(base, size),
        template: {
          ...template,
          spec: setOnly({
            ...template.spec,
            blueprintRef: ref,
            shared: uses.length ? used : undefined,
            properties,
          }) as WrittenPool['template']['spec'],
        },
      },
    };
    props.dispatch?.(routerRedux.push(page));
  };
  return (
    <EditDialog title="New Pool" ok="Next" disabled={!!copyFrom && !from} onSave={next} onClose={props.onClose}>
      <TextField label="Name" required value={name} onChange={setName} error={tried && wrong} />
      {/* What a pool is set to is read by whoever may change it. */}
      {may('update', userInfo) && !!near.length && (
        <Field label="Copy From">
          <Select
            value={copyFrom}
            style={{ width: '100%' }}
            aria-label="Copy From"
            dataSource={[
              { value: '', label: t('None') },
              ...near.map(({ metadata }) => ({ value: metadata.name, label: metadata.name })),
            ]}
            onChange={(v: string) => {
              copy(v).catch((e) => {
                setCopyFrom('');
                unread(e);
              });
            }}
          />
        </Field>
      )}
      {namespaces.length > 1 && (
        <Field label="Namespace">
          <Select
            value={namespace}
            style={{ width: '100%' }}
            dataSource={namespaces}
            aria-label="Namespace"
            onChange={(v: string) => {
              setNamespace(v);
              setCopyFrom('');
              setFrom(undefined);
              setUses([]);
              reset();
            }}
          />
        </Field>
      )}
      <BlueprintFields
        required
        blueprints={blueprints}
        value={ref}
        error={tried && !ref && 'This field is required.'}
        onChange={(to) => (to?.name === ref?.name ? setRef(to) : reset(to))}
      />
      <Group title={`1. ${t('Shared')}`}>
        <div className="ci-uses">
          {uses.map((use, i) => (
            <div key={i} data-use={i}>
              <SharedSelect
                all={shared || []}
                value={use[1]}
                error={tried && !use[1] && 'This field is required.'}
                onChange={(x) => putUse(i, [use[0] || x.replace(/[^A-Za-z0-9_]/g, '_'), x])}
              />
              <TextField
                label="Alias"
                required
                value={use[0]}
                error={
                  (tried || !!use[0]) &&
                  aliasError(
                    use[0],
                    uses.filter((_, j) => j !== i).map(([a]) => a)
                  )
                }
                onChange={(alias) => putUse(i, [alias, use[1]])}
              />
              <RowAction
                icon={<AiOutlineDelete />}
                label="Delete"
                danger
                onClick={() => setUses(uses.filter((_, j) => j !== i))}
              />
            </div>
          ))}
          <Button text type="primary" onClick={() => setUses([...uses, ['', '']])}>
            {t('Add')}
          </Button>
        </div>
      </Group>
      {fields('provision', 2, 'Provision')}
      {fields('deploy', 3, 'Deploy')}
      <SizeFields of={size} onChange={setSize} />
    </EditDialog>
  );
};

export const NewPool = connect()(asPerson(Dialog) as any) as unknown as (props: {
  pools: Pool[];
  onClose: () => void;
}) => JSX.Element;

const Page = ({ start, dispatch }: { start: Start; dispatch: any }) => {
  const { name, namespace, copyFrom } = start;
  const [spec, setSpec] = useState(start.spec);
  const [sizing, setSizing] = useState(false);
  const [creating, setCreating] = useState(false);
  const [created, setCreated] = useState(false);
  const is = spec.template.spec;
  const choices = useChoices(namespace, is.blueprintRef);
  useEffect(() => {
    if (created) {
      dispatch(routerRedux.replace(poolLink(name, namespace)));
    }
  }, [created, name, namespace, dispatch]);
  const newest = choices.blueprints?.find((b) => b.metadata.name === is.blueprintRef?.name)?.revisions[0];
  const requirements = (newest?.spec.requires || []).map((r) => ({ ...r, revision: newest!.name, met: true }));
  const values = unset(choices.parts || [], is.properties);
  const lacks = [
    ...(is.credential ? [] : [t('Set a credential provider under Connection.')]),
    ...(values.length ? [`${t('Set these properties:')} ${values.join(', ')}.`] : []),
  ];
  const create = () => {
    setCreating(true);
    createSetup('pools', { name, namespace, spec })
      .then(() => {
        begun = undefined;
        setCreated(true);
      })
      .catch((e: any) => {
        setCreating(false);
        Message.error(refusal(e));
      });
  };
  return (
    <>
      <PageHeader
        breadcrumb={[{ to: list, title: t('Pools') }, { title: t('New Pool') }]}
        title={`${t('New Pool')} ${name}`}
        actions={
          <>
            <Button onClick={() => setSizing(true)}>{t('Size and Updates')}</Button>
            <Button onClick={() => dispatch(routerRedux.push(list))}>{t('Cancel')}</Button>
            <Button type="primary" loading={creating} disabled={!!lacks.length || !choices.parts} onClick={create}>
              {t('Create Pool')}
            </Button>
          </>
        }
      />
      {!created && <LeaveWarning content={t('The new pool will be lost.')} stays={(to) => to === page} />}
      {(copyFrom || !!lacks.length) && (
        <div className="op-line tone-progressing">
          {[...(copyFrom ? [say('Copied from {{pool}}. Check the labels.', { pool: copyFrom })] : []), ...lacks].join(
            ' '
          )}
        </div>
      )}
      <Template
        of={{ name, namespace, requirements }}
        template={spec.template}
        choices={choices}
        onChange={(template) => setSpec({ ...spec, template })}
      />
      <LifecycleOperations
        written={spec.operations || []}
        labels={spec.template.labels}
        onSave={async (operations) => setSpec({ ...spec, operations })}
      />
      {sizing && <SizeDialog spec={spec} mayDelete onSave={async (s) => setSpec(s)} onClose={() => setSizing(false)} />}
    </>
  );
};

// NewClusterPool is a pool that is only in the browser until it is created.
export const NewClusterPool = connect()(({ dispatch }: { dispatch?: any }) => {
  const [start] = useState(begun);
  useEffect(() => {
    if (!start) {
      dispatch(routerRedux.replace(list));
    }
    return () => {
      begun = undefined;
    };
  }, [start, dispatch]);
  return start ? <Page start={start} dispatch={dispatch} /> : null;
});
