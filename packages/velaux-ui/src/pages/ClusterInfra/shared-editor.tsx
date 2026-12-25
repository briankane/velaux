import { Button, Select } from '@alifd/next';
import { connect } from 'dva';
import { routerRedux } from 'dva/router';
import React, { useEffect, useRef, useState } from 'react';

import { createSetup, listPlanes } from '../../api/clusterInfra';
import { Translation } from '../../components/Translation';
import type UISchema from '../../components/UISchema';
import { checkName } from '../../utils/common';
import { Settings } from './blueprint-editor';
import { EditDialog, Field, fromYAML, TextField } from './editing';
import { blank } from './edits';
import { namespaceOf, sharedLink, versionOf } from './model';
import { nameError, nameHelp } from './plane-parts';
import { labelsError } from './pool-edits';
import {
  asPerson,
  BlueprintFields,
  DeleteSetup,
  fromPairs,
  may,
  Pairs,
  pairsOf,
  say,
  typed,
  useBlueprints,
  useSetup,
} from './setup';
import type { Person } from './setup';
import { t, unread } from './shared';
import type { Break, FleetCluster, Plane, SetupToEdit, WrittenShared } from './types';

const list = '/shared-infrastructure';
type Values = NonNullable<WrittenShared['values']>;

// Effect is what saving does to the pools that make their clusters with what this gives out.
const Effect = ({ name, readBy = [] }: { name: string; readBy?: SetupToEdit<WrittenShared>['readBy'] }) => (
  <div className={`ci-wide op-line ci-in-dialog tone-${readBy.length ? 'suspended' : 'progressing'}`}>
    {t('Saved changes are applied at once.')}
    {readBy.map(({ pool, reads, waits }) => (
      <span key={pool}>
        {' '}
        {say('The clusters in pool {{pool}} read {{outputs}} from {{name}}.', {
          pool,
          name,
          outputs: reads.join(', '),
        })}{' '}
        {t(
          waits
            ? 'If it changes, they keep the old value until they are removed or a workflow step replaces them.'
            : 'If it changes, they are replaced.'
        )}
      </span>
    ))}
  </div>
);

const Form = (props: {
  // of is what is there already, which keeps its name and blueprint.
  of?: { c: FleetCluster; edit: SetupToEdit<WrittenShared> };
  taken?: string[];
  onSave: (made: { name: string; labels: Record<string, string>; spec: WrittenShared }) => Promise<unknown>;
  onClose: () => void;
}) => {
  const { of } = props;
  const was = of?.edit.spec;
  const namespace = of ? namespaceOf(of.c.metadata) : 'vela-system';
  const blueprints = useBlueprints(namespace);
  const [planes, setPlanes] = useState<Plane[]>();
  const [name, setName] = useState(of?.c.metadata.name || '');
  const [ref, setRef] = useState(was?.blueprintRef);
  const [policy, setPolicy] = useState(was?.deletionPolicy || 'delete');
  const [labels, setLabels] = useState(pairsOf(of?.edit.labels));
  const [values, setValues] = useState<Values>(was?.values || {});
  const [texts, setTexts] = useState<Record<string, string>>({});
  const [tried, setTried] = useState(false);
  const forms = useRef<Record<string, React.RefObject<UISchema>>>({});
  useEffect(() => {
    listPlanes()
      .then((r) => setPlanes(r?.planes || []))
      .catch(unread);
  }, []);
  const at = of?.c.status.dispatchedRevision;
  const blueprint = blueprints?.find((b) => b.metadata.name === ref?.name);
  // One that rollouts move stays on its version until one does.
  const on = ref?.revision || at || blueprint?.latest;
  const parts = (blueprint?.revisions.find((r) => r.name === on)?.spec.planes || []).flatMap((p) => {
    const plane = planes?.find((x) => x.metadata.name === p.ref.name && namespaceOf(x.metadata) === namespace);
    const spec = (plane?.revisions.find((r) => r.name === p.ref.revision) || plane?.revisions[0])?.spec;
    return plane && spec?.parameters?.length ? [{ ...p, plane }] : [];
  });
  const users = (blueprints || []).flatMap((b) =>
    (b.revisions[0]?.spec.requires || [])
      .filter((r) => r.blueprint === ref?.name && r.sameLabels?.length)
      .map((r) => ({ blueprint: b.metadata.name, labels: r.sameLabels || [] }))
  );
  const wrong = !of && nameError(name, props.taken || [], checkName, nameHelp);
  const badLabels = labelsError(typed(labels));
  const save = async () => {
    setTried(true);
    // The forms check every field once they know that all were submitted.
    await Promise.resolve();
    const refused = await Promise.all(
      parts.map(({ name: p }) => {
        const form = forms.current[p]?.current;
        return new Promise<unknown>((done) => (form ? form.validate(done) : done(undefined)));
      })
    );
    const read = Object.entries(texts).map(([p, text]) => [p, fromYAML(text)] as const);
    if (read.some(([, v]) => !v)) {
      throw { Message: t('The settings are not valid YAML') };
    }
    if (wrong || !ref || badLabels || refused.some(Boolean)) {
      throw { Message: t('Check the highlighted fields') };
    }
    const all = Object.entries({ ...values, ...Object.fromEntries(read) }).filter(([, v]) => !blank(v));
    const { values: _values, ...rest } = was || {};
    await props.onSave({
      name,
      labels: fromPairs(labels),
      spec: {
        ...rest,
        blueprintRef: ref,
        deletionPolicy: policy,
        ...(all.length && { values: Object.fromEntries(all) as Values }),
      },
    });
  };
  return (
    <EditDialog
      title={of ? `${t('Edit')} ${name}` : 'New Shared Infrastructure'}
      ok={of ? 'Save' : 'Create'}
      onSave={save}
      onClose={props.onClose}
    >
      {of && <Effect name={name} readBy={of.edit.readBy} />}
      {!of && <TextField label="Name" required value={name} onChange={setName} error={tried && wrong} />}
      <BlueprintFields
        required
        fixed={!!of}
        blueprints={blueprints}
        value={ref}
        error={tried && !ref && 'This field is required.'}
        help={at && !ref?.revision && `${t('Now on')} ${versionOf(at)}`}
        onChange={(to) => {
          if (to?.name !== ref?.name) {
            setValues({});
            setTexts({});
          }
          setRef(to);
        }}
      />
      <Field label="When Deleted">
        <Select
          value={policy}
          style={{ width: '100%' }}
          aria-label="When Deleted"
          dataSource={[
            { value: 'delete', label: t('Delete Resources') },
            { value: 'orphan', label: t('Keep Resources') },
          ]}
          onChange={(v: 'delete' | 'orphan') => setPolicy(v)}
        />
      </Field>
      <Pairs
        label="Labels"
        add="Add Label"
        rows={labels}
        error={badLabels}
        help={users
          .map((u) =>
            say('Clusters on {{blueprints}} use this one when they have the same {{labels}}.', {
              blueprints: u.blueprint,
              labels: u.labels.join(', '),
            })
          )
          .join(' ')}
        onChange={setLabels}
      />
      {parts.map((p) => (
        <Settings
          key={`${p.name}/${p.ref.name}/${p.ref.revision}`}
          title={`${t('Settings for')} ${p.name}`}
          plane={p.plane}
          revision={p.ref.revision}
          given={Object.keys(p.settings || {})}
          submitted={tried}
          form={(forms.current[p.name] = forms.current[p.name] || React.createRef<UISchema>())}
          values={values[p.name]}
          text={texts[p.name]}
          onChange={(v) => setValues((all) => ({ ...all, [p.name]: v }))}
          onText={(v) => setTexts((all) => ({ ...all, [p.name]: v }))}
        />
      ))}
    </EditDialog>
  );
};

// NewShared creates shared infrastructure and opens it.
export const NewShared = connect()((props: { all: FleetCluster[]; onClose: () => void; dispatch?: any }) => (
  <Form
    taken={props.all.filter((c) => namespaceOf(c.metadata) === 'vela-system').map((c) => c.metadata.name)}
    onSave={async (made) => {
      const at = await createSetup('shared', made);
      props.dispatch?.(routerRedux.push(sharedLink(at.name, at.namespace)));
    }}
    onClose={props.onClose}
  />
)) as unknown as (props: { all: FleetCluster[]; onClose: () => void }) => JSX.Element;

const Edit = ({ c, reload, onClose }: { c: FleetCluster; reload: () => Promise<void>; onClose: () => void }) => {
  const { setup, failure } = useSetup<WrittenShared>('shared', c.metadata, true, reload);
  if (failure) {
    return (
      <EditDialog title="Edit" ok="Close" cancel={null} width={560} onSave={() => Promise.resolve()} onClose={onClose}>
        <div className="ci-wide op-line tone-failed ci-in-dialog">{failure}</div>
      </EditDialog>
    );
  }
  return setup ? (
    <Form of={{ c, edit: setup.edit }} onSave={({ spec, labels }) => setup.save(spec, labels)} onClose={onClose} />
  ) : null;
};

const called = (x: Break) => (x.kind === 'ClusterPool' ? `${t('pool')} ${x.cluster}` : x.cluster);

const Delete = ({ c, onClose }: { c: FleetCluster; onClose: () => void }) => {
  const { name } = c.metadata;
  const by = [...new Set((c.shared?.requiredBy || []).map(called))];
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
          {say("{{name}} can't be deleted while it is used by {{users}}.", { name, users: by.join(', ') })}
        </div>
      </EditDialog>
    );
  }
  return (
    <DeleteSetup of="shared" metadata={c.metadata} list={list} onClose={onClose}>
      {t(
        c.shared?.deletionPolicy === 'orphan'
          ? 'What it created is kept, and KubeVela no longer manages it.'
          : 'Everything it created will be deleted.'
      )}
    </DeleteSetup>
  );
};

// SharedActions edits and deletes shared infrastructure.
export const SharedActions = asPerson(
  ({ c, reload, userInfo }: { c: FleetCluster; reload: () => Promise<void> } & Person) => {
    const [open, setOpen] = useState<'edit' | 'delete'>();
    const close = () => setOpen(undefined);
    if (c.metadata.deleting) {
      return null;
    }
    return (
      <>
        {may('update', userInfo) && (
          <Button onClick={() => setOpen('edit')}>
            <Translation>Edit</Translation>
          </Button>
        )}
        {may('delete', userInfo) && (
          <Button onClick={() => setOpen('delete')}>
            <Translation>Delete</Translation>
          </Button>
        )}
        {open === 'edit' && <Edit c={c} reload={reload} onClose={close} />}
        {open === 'delete' && <Delete c={c} onClose={close} />}
      </>
    );
  }
);
