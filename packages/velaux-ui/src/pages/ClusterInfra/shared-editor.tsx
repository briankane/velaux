import { Button, Select } from '@alifd/next';
import { connect } from 'dva';
import { routerRedux } from 'dva/router';
import React, { useState } from 'react';

import { createSetup } from '../../api/clusterInfra';
import { Translation } from '../../components/Translation';
import { checkName } from '../../utils/common';
import { askDelete, EditDialog, Field, RowEdit, TextField } from './editing';
import type { Editing } from './editing';
import { sharedVariables } from './edits';
import { namespaceOf, sharedLink } from './model';
import { outputsOf, SharedUses } from './parts';
import { PlaneParts } from './plane-editor';
import { ComponentDialog, nameError, nameHelp } from './plane-parts';
import { labelsError } from './pool-edits';
import { asPerson, DeleteSetup, fromPairs, may, Pairs, pairsOf, say, typed, useSetup, useShared } from './setup';
import type { Pair, Person } from './setup';
import { Heads, Section, t, Tag } from './shared';
import type { FleetCluster, SetupToEdit, SharedUser, WrittenPlane, WrittenShared } from './types';

const list = '/shared-infrastructure';

type Policy = NonNullable<WrittenShared['deletionPolicy']>;
export const policyLabel = (p?: Policy) => (p === 'orphan' ? 'Keep Resources' : 'Delete Resources');

const PolicyField = ({ value, onChange }: { value: Policy; onChange: (p: Policy) => void }) => (
  <Field label="When Deleted">
    <Select
      value={value}
      style={{ width: '100%' }}
      aria-label="When Deleted"
      dataSource={(['delete', 'orphan'] as const).map((p) => ({ value: p, label: t(policyLabel(p)) }))}
      onChange={(v: Policy) => onChange(v)}
    />
  </Field>
);

const LabelsField = ({ rows, onChange }: { rows: Pair[]; onChange: (rows: Pair[]) => void }) => (
  <Pairs label="Labels" add="Add Label" rows={rows} error={labelsError(typed(rows))} onChange={onChange} />
);

type Named = { name: string; labels: Record<string, string>; deletionPolicy: Policy };

const NameShared = (props: { taken: string[]; onSave: (made: Named) => void; onClose: () => void }) => {
  const [name, setName] = useState('');
  const [labels, setLabels] = useState<Pair[]>([]);
  const [deletionPolicy, setPolicy] = useState<Policy>('delete');
  const [tried, setTried] = useState(false);
  const wrong = nameError(name, props.taken, checkName, nameHelp);
  return (
    <EditDialog
      title="New Shared Infrastructure"
      ok="Next"
      onSave={() => {
        setTried(true);
        if (!wrong && !labelsError(typed(labels))) {
          props.onSave({ name, labels: fromPairs(labels), deletionPolicy });
        }
      }}
      onClose={props.onClose}
    >
      <TextField label="Name" required value={name} onChange={setName} error={tried && wrong} />
      <PolicyField value={deletionPolicy} onChange={setPolicy} />
      <LabelsField rows={labels} onChange={setLabels} />
    </EditDialog>
  );
};

// NewShared names shared infrastructure and then its first component, since KubeVela keeps none without one.
export const NewShared = connect()((props: { all: FleetCluster[]; onClose: () => void; dispatch?: any }) => {
  const [made, setMade] = useState<Named>();
  if (!made) {
    return (
      <NameShared
        taken={props.all.filter((c) => namespaceOf(c.metadata) === 'vela-system').map((c) => c.metadata.name)}
        onSave={setMade}
        onClose={props.onClose}
      />
    );
  }
  const { name, labels, deletionPolicy } = made;
  const none = { components: [] };
  return (
    <ComponentDialog
      title={`${t('First Component of')} ${name}`}
      ok="Create"
      spec={none}
      reads={sharedVariables({ plane: none }, labels, [])}
      onSave={async (c) => {
        const spec: WrittenShared = { plane: { components: [c] }, deletionPolicy };
        const at = await createSetup('shared', { name, labels, spec });
        props.dispatch?.(routerRedux.push(sharedLink(at.name, at.namespace)));
      }}
      onClose={props.onClose}
    />
  );
}) as unknown as (props: { all: FleetCluster[]; onClose: () => void }) => JSX.Element;

const called = (x: SharedUser) => (x.kind === 'ClusterPool' ? `${t('Pool')} ${x.name}` : x.name);
export const UsedBy = ({ by }: { by: SharedUser[] }) => (
  <span className="op-chips">
    {by.map((x) => (
      <Tag key={`${x.kind || ''}/${x.name}`}>{called(x)}</Tag>
    ))}
    {!by.length && <span className="row-list-muted">-</span>}
  </span>
);

// Reads is which pools make their clusters with what this gives out, and so replace them when it changes.
const Reads = ({ readBy = [] }: { readBy?: SetupToEdit<WrittenShared>['readBy'] }) => {
  const now = readBy.filter((x) => !x.waits).map((x) => x.pool);
  return (
    <div className={`op-line tone-${now.length ? 'suspended' : 'progressing'}`}>
      {t('Saved changes are applied at once.')}
      {!!now.length &&
        ` ${say('Clusters in {{pools}} are replaced if the outputs they use change.', { pools: now.join(', ') })}`}
    </div>
  );
};

type Settings = { labels: Record<string, string>; deletionPolicy: Policy; namespace?: string };

const SettingsDialog = (props: {
  value: Settings;
  onSave: (to: Settings) => Promise<unknown>;
  onClose: () => void;
}) => {
  const [labels, setLabels] = useState(pairsOf(props.value.labels));
  const [deletionPolicy, setPolicy] = useState(props.value.deletionPolicy);
  const [namespace, setNamespace] = useState(props.value.namespace || '');
  return (
    <EditDialog
      title="Edit Settings"
      onSave={async () => {
        if (labelsError(typed(labels))) {
          throw { Message: t('Check the highlighted fields') };
        }
        await props.onSave({ labels: fromPairs(labels), deletionPolicy, namespace: namespace.trim() || undefined });
      }}
      onClose={props.onClose}
    >
      <PolicyField value={deletionPolicy} onChange={setPolicy} />
      <TextField
        label="Install Namespace"
        value={namespace}
        onChange={setNamespace}
        placeholder="vela-system"
        help={t('Created if missing')}
      />
      <LabelsField rows={labels} onChange={setLabels} />
    </EditDialog>
  );
};

// SharedSetup edits what shared infrastructure is made of. Each change is applied as it is saved.
export const SharedSetup = ({ c, reload }: { c: FleetCluster; reload: () => Promise<void> }) => {
  const { setup, failure } = useSetup<WrittenShared>('shared', c.metadata, true, reload);
  const namespace = namespaceOf(c.metadata);
  const all = useShared(namespace);
  const [open, setOpen] = useState(false);
  if (!setup) {
    return <div className="ci-none">{failure || t('Loading')}</div>;
  }
  const { spec, labels = {}, version, readBy } = setup.edit;
  const editing: Editing<WrittenPlane> = {
    edit: { spec: spec.plane, parameters: [], version },
    save: (change) => setup.save({ ...spec, plane: change(spec.plane) }),
  };
  const reads = sharedVariables(spec, labels, all || []);
  // It can use any but itself, and none that uses it.
  const others = all?.filter(
    (x) =>
      x.metadata.name !== c.metadata.name &&
      !c.shared?.usedBy.some((u) => u.kind === 'SharedInfrastructure' && u.name === x.metadata.name)
  );
  const row = (label: string, value: React.ReactNode) => (
    <div className="row-list-row" data-part={`setting/${label}`}>
      <div className="row-list-main">
        <span className="row-list-title">{t(label)}</span>
        <span>{value}</span>
        <RowEdit name={label} onEdit={() => setOpen(true)} />
      </div>
    </div>
  );
  return (
    <>
      <Reads readBy={readBy} />
      <PlaneParts of="parts" spec={c.shared!.plane} editing={editing} reads={reads} />
      <PlaneParts of="values" spec={c.shared!.plane} editing={editing} reads={reads} />
      <SharedUses
        title="Shared"
        uses={spec.shared}
        all={others}
        namespace={namespace}
        remove={(alias, onOk) => askDelete(alias, onOk, t('Applied at once.'))}
        onChange={(shared) => {
          const { shared: _was, ...rest } = spec;
          return setup.save({ ...rest, ...(shared && { shared }) });
        }}
      />
      <Section title="Settings">
        <div className="row-list ci-parts ci-part-setting">
          <Heads of={['Setting', 'Value', '']} />
          {row(
            'Labels',
            Object.entries(labels)
              .map(([k, v]) => `${k}: ${v}`)
              .join(', ') || '-'
          )}
          {row('When Deleted', t(policyLabel(spec.deletionPolicy)))}
          {row('Install Namespace', spec.plane.namespace || 'vela-system')}
        </div>
      </Section>
      {open && (
        <SettingsDialog
          value={{ labels, deletionPolicy: spec.deletionPolicy || 'delete', namespace: spec.plane.namespace }}
          onSave={(to) => {
            const { namespace: _was, ...plane } = spec.plane;
            return setup.save(
              {
                ...spec,
                deletionPolicy: to.deletionPolicy,
                plane: { ...plane, ...(to.namespace && { namespace: to.namespace }) },
              },
              to.labels
            );
          }}
          onClose={() => setOpen(false)}
        />
      )}
    </>
  );
};

const Delete = ({ c, onClose }: { c: FleetCluster; onClose: () => void }) => {
  const { name } = c.metadata;
  const by = c.shared?.usedBy || [];
  if (by.length) {
    return (
      <EditDialog
        title={`${t('Delete')} ${name}?`}
        ok="Close"
        cancel={null}
        width={560}
        onSave={() => Promise.resolve()}
        onClose={onClose}
      >
        <div className="ci-wide op-line tone-suspended ci-in-dialog">
          {say("{{name}} can't be deleted while it is used by {{users}}.", {
            name,
            users: by.map(called).join(', '),
          })}
        </div>
      </EditDialog>
    );
  }
  return (
    <DeleteSetup of="shared" metadata={c.metadata} list={list} onClose={onClose}>
      {t(c.shared?.deletionPolicy === 'orphan' ? 'Its resources will be kept.' : 'Its resources will be deleted.')}
    </DeleteSetup>
  );
};

export const DeleteShared = asPerson(({ c, userInfo }: { c: FleetCluster } & Person) => {
  const [open, setOpen] = useState(false);
  return may('delete', userInfo) && !c.metadata.deleting ? (
    <>
      <Button onClick={() => setOpen(true)}>
        <Translation>Delete</Translation>
      </Button>
      {open && <Delete c={c} onClose={() => setOpen(false)} />}
    </>
  ) : null;
});

// outputTexts is what shared infrastructure gives, with the value of each that it has given.
export const outputTexts = (c: FleetCluster): string[] => {
  const given = c.status.planes?.[0]?.outputs || {};
  return outputsOf([c], c.metadata.name).map((o) => (given[o] === undefined ? o : `${o}: ${given[o]}`));
};
