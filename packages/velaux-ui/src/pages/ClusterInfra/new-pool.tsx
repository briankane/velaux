import { Button, Loading, Message, Select } from '@alifd/next';
import { connect } from 'dva';
import { routerRedux } from 'dva/router';
import React, { useEffect, useState } from 'react';

import { createSetup, getPool, getSetup } from '../../api/clusterInfra';
import { PageHeader } from '../../components/PageHeader';
import { checkName } from '../../utils/common';
import { EditDialog, Field, refusal, TextField } from './editing';
import { namespaceOf, poolLink } from './model';
import { nameError, nameHelp } from './plane-parts';
import { copied, missing, same } from './pool-edits';
import { SizeDialog, sizeError, SizeFields, sizeFrom, sizeInto } from './pool-size';
import type { Size } from './pool-size';
import { Template } from './pool-template';
import { asPerson, BlueprintFields, LeaveWarning, may, say, useBlueprints } from './setup';
import type { Person } from './setup';
import { t } from './shared';
import type { BlueprintRef, Pool, RequirementStatus, WrittenPool } from './types';

const list = '/cluster-pools';
const page = `${list}/new`;

// Start is what the dialog hands to the page. It stays in the browser's history, so it says which pool to copy and holds none
// of what that pool is set to.
interface Start {
  name: string;
  namespace: string;
  copyFrom?: string;
  blueprintRef: BlueprintRef;
  size: Size;
}

const sizeOf = (p: Pool): Size => {
  const size = sizeFrom(p.spec as WrittenPool);
  const target = (r: string) => String(p.status.metrics?.find((m) => m.resource === r)?.target || '');
  const targets = { cpu: target('cpu'), memory: target('memory') };
  return { ...size, ...(size.auto && (targets.cpu || targets.memory) && { targets }) };
};

const Dialog = (props: { pools: Pool[]; onClose: () => void; dispatch?: any } & Person) => {
  const { pools, userInfo } = props;
  const namespaces = [...new Set(['vela-system', ...pools.map((p) => namespaceOf(p.metadata))])].sort();
  const [namespace, setNamespace] = useState('vela-system');
  const [name, setName] = useState('');
  const [copyFrom, setCopyFrom] = useState('');
  const [ref, setRef] = useState<BlueprintRef>();
  const [size, setSize] = useState(sizeFrom());
  const [tried, setTried] = useState(false);
  const blueprints = useBlueprints(namespace);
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
  return (
    <EditDialog
      title="New Pool"
      ok="Next"
      onSave={async () => {
        setTried(true);
        if (wrong || !ref || badSize) {
          throw { Message: t(badSize || 'Check the highlighted fields') };
        }
        const start: Start = { name, namespace, blueprintRef: ref, size, ...(copyFrom && { copyFrom }) };
        props.dispatch?.(routerRedux.push({ pathname: page, state: start }));
      }}
      onClose={props.onClose}
    >
      <TextField label="Name" required value={name} onChange={setName} error={tried && wrong} />
      {/* What a pool is set to is read by whoever may change it. */}
      {may('update', userInfo) && !!near.length && (
        <Field label="Copy From" help={t('Starts with its components, connection and labels')}>
          <Select
            value={copyFrom}
            style={{ width: '100%' }}
            aria-label="Copy From"
            dataSource={[
              { value: '', label: t('None') },
              ...near.map(({ metadata }) => ({ value: metadata.name, label: metadata.name })),
            ]}
            onChange={(v: string) => {
              setCopyFrom(v);
              const from = near.find((p) => p.metadata.name === v);
              if (from) {
                setRef(from.spec.template.spec.blueprintRef);
                setSize(sizeOf(from));
              }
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
              setRef(undefined);
            }}
          />
        </Field>
      )}
      <BlueprintFields
        required
        blueprints={blueprints}
        value={ref}
        error={tried && !ref && 'This field is required.'}
        onChange={setRef}
      />
      <SizeFields of={size} onChange={setSize} />
    </EditDialog>
  );
};

export const NewPool = connect()(asPerson(Dialog) as any) as unknown as (props: {
  pools: Pool[];
  onClose: () => void;
}) => JSX.Element;

type Begun = { spec: WrittenPool; requirements?: RequirementStatus[] };

async function begin(start: Start): Promise<Begun> {
  const { name, namespace, copyFrom, blueprintRef, size } = start;
  const at = { name: copyFrom || '', namespace };
  const [from, pool] = copyFrom
    ? await Promise.all([getSetup<WrittenPool>('pools', at), getPool(namespace, copyFrom)])
    : [];
  const base: WrittenPool = from ? copied(from.spec, at.name, name) : { template: { components: [], spec: {} } };
  const { template } = base;
  const spec = sizeInto(base, { ...size, capacities: sizeFrom(from?.spec).capacities });
  return {
    spec: { ...spec, template: { ...template, spec: { ...template.spec, blueprintRef } } },
    requirements:
      pool?.spec.template.spec.blueprintRef?.name === blueprintRef.name ? pool.status.requirements : undefined,
  };
}

const Page = ({ start, dispatch }: { start: Start; dispatch: any }) => {
  const { name, namespace, copyFrom } = start;
  const [begun, setBegun] = useState<Begun>();
  const [spec, setSpec] = useState<WrittenPool>();
  const [sizing, setSizing] = useState(false);
  const [creating, setCreating] = useState(false);
  const [created, setCreated] = useState(false);
  const blueprints = useBlueprints(namespace);
  useEffect(() => {
    begin(start)
      .then((b) => {
        setBegun(b);
        setSpec(b.spec);
      })
      .catch((e: any) => {
        Message.error(e?.Message || t('Could not load the settings'));
        dispatch(routerRedux.replace(list));
      });
  }, [start, dispatch]);
  useEffect(() => {
    if (created) {
      dispatch(routerRedux.replace(poolLink(name, namespace)));
    }
  }, [created, name, namespace, dispatch]);
  if (!begun || !spec) {
    return <Loading visible className="op-loading" />;
  }
  const on = spec.template.spec.blueprintRef;
  const newest = blueprints?.find((b) => b.metadata.name === on?.name)?.revisions[0];
  const requirements =
    begun.requirements || (newest?.spec.requires || []).map((r) => ({ ...r, revision: newest!.name, met: true }));
  const lacks = missing(spec.template);
  const create = () => {
    setCreating(true);
    createSetup('pools', { name, namespace, spec })
      .then(() => setCreated(true))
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
            <Button type="primary" loading={creating} disabled={!!lacks.length} onClick={create}>
              {t('Create Pool')}
            </Button>
          </>
        }
      />
      {!created && !same(begun.spec, spec) && (
        <LeaveWarning content={t('The pool is not created yet, and will be lost.')} stays={(to) => to === page} />
      )}
      <div className="op-line tone-progressing">
        {copyFrom && `${say('Copied from {{pool}}. Check the region and other labels.', { pool: copyFrom })} `}
        {lacks.map((x) => t(x)).join(' ')} {t('Clusters are created once you create the pool.')}
      </div>
      <Template
        of={{ name, namespace, requirements }}
        template={spec.template}
        onChange={(template) => setSpec({ ...spec, template })}
      />
      {sizing && <SizeDialog spec={spec} mayDelete onSave={async (s) => setSpec(s)} onClose={() => setSizing(false)} />}
    </>
  );
};

// NewClusterPool is a pool that is only in the browser until it is created.
export const NewClusterPool = connect()(({ location, dispatch }: { location: { state?: Start }; dispatch?: any }) => {
  const start = location.state?.name ? location.state : undefined;
  useEffect(() => {
    if (!start) {
      dispatch(routerRedux.replace(list));
    }
  }, [start, dispatch]);
  return start ? <Page start={start} dispatch={dispatch} /> : null;
});
