import { Button, Checkbox, Dialog, Input, Message, Select } from '@alifd/next';
import { connect } from 'dva';
import { Prompt, routerRedux } from 'dva/router';
import React, { useCallback, useEffect, useRef, useState } from 'react';
import { AiOutlineDelete } from 'react-icons/ai';

import type { LoginUserInfo } from '@velaux/data';
import {
  deleteFleetCluster,
  deleteSetup,
  editSetup,
  getClusterData,
  getPoolData,
  getSetup,
  listClusterBlueprints,
  listPlanes,
  listShared,
} from '../../api/clusterInfra';
import type { SetupKind } from '../../api/clusterInfra';
import { RowAction } from '../../components/RowAction';
import { Translation } from '../../components/Translation';
import { locale } from '../../utils/locale';
import { checkPermission } from '../../utils/permission';
import { DataList } from './data-list';
import { EditDialog, Field, TextField } from './editing';
import { namespaceOf, versionOf } from './model';
import { say, t, unread } from './shared';
import type { Blueprint, BlueprintRef, ClusterData, FleetCluster, Meta, Plane, SetupToEdit } from './types';

export type Person = { userInfo?: LoginUserInfo };
export const asPerson = connect((store: any) => ({ userInfo: store.user?.userInfo })) as unknown as <P>(
  of: React.ComponentType<P & Person>
) => React.ComponentType<P>;

export const may = (action: 'create' | 'update' | 'delete' | 'operate', userInfo?: LoginUserInfo) =>
  checkPermission({ resource: 'cluster:*', action }, '', userInfo);

export interface Setup<T> {
  edit: SetupToEdit<T>;
  // save applies spec at once. It fails where somebody else changed it since it was read, and reads it again.
  save: (spec: T, labels?: Record<string, string>) => Promise<void>;
}

const changedMeanwhile = 34030;
export const isChangedMeanwhile = (e: any) => e?.BusinessCode === changedMeanwhile;

// useSetup has all that a pool or shared infrastructure is written as, where wanted. It is read again as mark changes.
export function useSetup<T>(
  of: SetupKind,
  metadata: Meta,
  wanted: boolean,
  reload: () => Promise<void> | void,
  mark?: unknown
): { setup?: Setup<T>; failure?: string } {
  const [edit, setEdit] = useState<SetupToEdit<T>>();
  const [failure, setFailure] = useState<string>();
  const { name, namespace } = metadata;
  const gone = useRef(false);
  const read = useCallback(
    () =>
      getSetup<T>(of, { name, namespace }).then((r) => {
        if (!gone.current) {
          setEdit(r);
          setFailure(undefined);
        }
      }),
    [of, name, namespace]
  );
  useEffect(() => {
    gone.current = false;
    if (wanted) {
      read().catch((e: any) => !gone.current && setFailure(e?.Message || t('Could not load the settings')));
    }
    return () => {
      gone.current = true;
    };
  }, [wanted, mark, read]);
  return {
    failure,
    setup:
      (wanted &&
        edit && {
          edit,
          save: async (spec, labels) => {
            try {
              await editSetup(of, metadata, { spec, version: edit.version, ...(labels && { labels }) });
            } catch (e) {
              await read().catch(() => undefined);
              throw e;
            }
            await Promise.all([read(), reload()]);
          },
        }) ||
      undefined,
  };
}

export type Pair = [string, string];
export const pairsOf = (of?: Record<string, string>): Pair[] => Object.entries(of || {});
// fromPairs leaves out a row that nothing was typed in.
export const typed = (rows: Pair[]) =>
  rows.filter(([k, v]) => k.trim() || v.trim()).map(([k, v]): Pair => [k.trim(), v.trim()]);
export const fromPairs = (rows: Pair[]): Record<string, string> => Object.fromEntries(typed(rows));

// Pairs edits names with their values, a row each.
export const Pairs = (props: {
  label: string;
  add: string;
  rows: Pair[];
  help?: React.ReactNode;
  error?: string | false;
  onChange: (rows: Pair[]) => void;
}) => {
  const { rows, onChange } = props;
  const put = (i: number, row: Pair) => onChange(rows.map((x, j) => (i === j ? row : x)));
  return (
    <Field label={props.label} wide help={props.help} error={props.error}>
      <div className="ci-pairs" data-pairs={props.label}>
        {rows.map(([k, v], i) => (
          <div key={i}>
            <Input
              value={k}
              placeholder={t('Name')}
              aria-label={`${props.label} ${i + 1}`}
              onChange={(x) => put(i, [x, v])}
            />
            <Input
              value={v}
              placeholder={t('Value')}
              aria-label={`${props.label} ${i + 1} ${t('Value')}`}
              onChange={(x) => put(i, [k, x])}
            />
            <RowAction
              icon={<AiOutlineDelete />}
              label="Delete"
              danger
              onClick={() => onChange(rows.filter((_, j) => j !== i))}
            />
          </div>
        ))}
        <Button text type="primary" onClick={() => onChange([...rows, ['', '']])}>
          {t(props.add)}
        </Button>
      </div>
    </Field>
  );
};

// useListed is those of a namespace that load reads, where wanted.
function useListed<T extends { metadata: Meta }>(
  load: () => Promise<T[] | undefined>,
  namespace: string,
  wanted: boolean
): T[] | undefined {
  const [all, setAll] = useState<T[]>();
  useEffect(() => {
    if (!wanted) {
      return undefined;
    }
    let gone = false;
    load()
      .then((r) => !gone && setAll(r || []))
      .catch(unread);
    return () => {
      gone = true;
    };
  }, [load, wanted]);
  return all?.filter((x) => namespaceOf(x.metadata) === namespace);
}

const readBlueprints = () => listClusterBlueprints().then((r) => r?.blueprints);
const readPlanes = () => listPlanes().then((r) => r?.planes);
const readShared = () => listShared().then((r) => r?.sharedInfrastructure);

export const useBlueprints = (namespace: string, wanted = true): Blueprint[] | undefined =>
  useListed(readBlueprints, namespace, wanted);
export const usePlanesIn = (namespace: string, wanted = true): Plane[] | undefined =>
  useListed(readPlanes, namespace, wanted);
export const useShared = (namespace: string, wanted = true): FleetCluster[] | undefined =>
  useListed(readShared, namespace, wanted);

// BlueprintFields is which blueprint clusters follow, and whether they stay on one version of it.
export const BlueprintFields = (props: {
  blueprints?: Blueprint[];
  value?: BlueprintRef;
  fixed?: boolean;
  required?: boolean;
  error?: string | false;
  help?: React.ReactNode;
  onChange: (ref?: BlueprintRef) => void;
}) => {
  const { blueprints = [], value } = props;
  const at = blueprints.find((b) => b.metadata.name === value?.name);
  const versions = (at?.revisions || []).map((r) => r.name);
  const pinned = value?.revision;
  return (
    <>
      <Field label="Blueprint" required={props.required} error={props.error}>
        <Select
          showSearch
          hasClear={!props.required}
          value={value?.name}
          disabled={props.fixed}
          style={{ width: '100%' }}
          locale={locale().Select}
          placeholder={t('Choose a Blueprint')}
          aria-label="Blueprint"
          dataSource={blueprints.map((b) => ({
            value: b.metadata.name,
            label: b.latest ? b.metadata.name : `${b.metadata.name} (${t('No Version Yet')})`,
            disabled: !b.latest,
          }))}
          onChange={(name?: string) => props.onChange(name ? { name } : undefined)}
        />
      </Field>
      <Field label="Version" help={props.help}>
        <Select
          value={pinned || ''}
          disabled={!value}
          style={{ width: '100%' }}
          aria-label="Version"
          dataSource={[
            { value: '', label: t('Latest') },
            ...versions.map((v) => ({ value: v, label: versionOf(v) })),
            // One that is gone from the hub is still what is written.
            ...(pinned && !versions.includes(pinned) ? [{ value: pinned, label: versionOf(pinned) }] : []),
          ]}
          onChange={(revision: string) => value && props.onChange({ name: value.name, ...(revision && { revision }) })}
        />
      </Field>
    </>
  );
};

// useDataOf is what would be deleted with a pool or a cluster, or nothing until that is known.
function useDataOf(of: SetupKind | 'clusters', { name, namespace }: Meta) {
  const [data, setData] = useState<ClusterData[]>();
  useEffect(() => {
    let gone = false;
    if (of === 'shared') {
      setData([]);
      return undefined;
    }
    (of === 'clusters' ? getClusterData(name) : getPoolData({ name, namespace }))
      .then((r) => !gone && setData(r?.data || []))
      .catch((e: any) => !gone && setData([{ cluster: name, unknown: e?.Message || t('Could not check') }]));
    return () => {
      gone = true;
    };
  }, [of, name, namespace]);
  return data;
}

// DeleteSetup deletes a pool, a cluster or shared infrastructure once its name is typed, and what data goes with it is agreed to.
export const DeleteSetup = connect()(
  (props: {
    of: SetupKind | 'clusters';
    metadata: Meta;
    list: string;
    children: React.ReactNode;
    // first is what runs before it goes.
    first?: React.ReactNode;
    disabled?: boolean;
    onClose: () => void;
    dispatch?: any;
  }) => {
    const { of, metadata, list, onClose, dispatch } = props;
    const [name, setName] = useState('');
    const [agreed, setAgreed] = useState(false);
    const data = useDataOf(of, metadata);
    const holds = !!data?.length;
    return (
      <EditDialog
        title={`${t('Delete')} ${metadata.name}?`}
        ok="Delete"
        width={560}
        disabled={props.disabled || !data || (holds && !agreed) || name !== metadata.name}
        onSave={async () => {
          await (of === 'clusters' ? deleteFleetCluster(metadata.name, holds) : deleteSetup(of, metadata, holds));
          Message.success(t('Deleting'));
          dispatch?.(routerRedux.push(list));
        }}
        onClose={onClose}
      >
        <div className="ci-wide op-line tone-failed ci-in-dialog">{props.children}</div>
        {props.first && <div className="ci-wide">{props.first}</div>}
        {data && holds && (
          <div className="ci-wide ci-data-lost">
            <DataList of={data} />
            <Checkbox checked={agreed} onChange={setAgreed} aria-label="Delete Data">
              {t('Delete this data as well')}
            </Checkbox>
          </div>
        )}
        <TextField
          wide
          label={say('Type {{name}} to confirm', { name: metadata.name })}
          value={name}
          onChange={setName}
        />
      </EditDialog>
    );
  }
) as unknown as (props: {
  of: SetupKind | 'clusters';
  metadata: Meta;
  list: string;
  children: React.ReactNode;
  first?: React.ReactNode;
  disabled?: boolean;
  onClose: () => void;
}) => JSX.Element;

// LeaveWarning asks before the page is left with what is only in the browser, except for where stays says it is kept.
export const LeaveWarning = connect()(
  (props: { content: string; stays: (path: string) => boolean; dispatch?: any }) => {
    const [leaving, setLeaving] = useState<any>();
    const { dispatch } = props;
    useEffect(() => {
      const ask = (e: BeforeUnloadEvent) => {
        e.preventDefault();
        // Chrome asks only where this is set, and shows words of its own.
        e.returnValue = '';
      };
      window.addEventListener('beforeunload', ask);
      return () => window.removeEventListener('beforeunload', ask);
    }, []);
    useEffect(() => {
      if (leaving) {
        dispatch?.(routerRedux.push(leaving));
      }
    }, [leaving, dispatch]);
    return (
      <Prompt
        when={!leaving}
        message={(to: any) => {
          if (props.stays(to.pathname)) {
            return true;
          }
          Dialog.confirm({
            title: `${t('Discard Changes')}?`,
            content: props.content,
            locale: locale().Dialog,
            onOk: () => setLeaving(to),
          });
          return false;
        }}
      />
    );
  }
) as unknown as (props: { content: string; stays: (path: string) => boolean }) => JSX.Element;

export const Deleting = ({ of }: { of: Meta }) =>
  of.deleting ? (
    <span className="ci-tag">
      <Translation>Deleting</Translation>
    </span>
  ) : null;
