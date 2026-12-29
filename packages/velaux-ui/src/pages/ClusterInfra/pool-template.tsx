import { Button, Dialog, Input, NumberPicker, Select } from '@alifd/next';
import type { UIParam } from '@velaux/data';
import { Link } from 'dva/router';
import React, { useEffect, useRef, useState } from 'react';

import { listClusterApplications, listCredentialProviders } from '../../api/clusterInfra';
import { Translation } from '../../components/Translation';
import UISchema from '../../components/UISchema';
import { locale } from '../../utils/locale';
import { asYAML, Changes, CodeField, EditDialog, Field, fromYAML, RowEdit, TextField, YamlChanges } from './editing';
import { blank, changesBySection } from './edits';
import { blueprintLink, clusterLink, memberLabel, versionOf } from './model';
import type { Choices } from './parts';
import { PartsOf, SharedUses } from './parts';
import { reading } from './plane-parts';
import type { Effect, Part } from './pool-edits';
import {
  atATime,
  connectionForm,
  effectOf,
  evaluated,
  evaluatedSettings,
  example,
  labelsError,
  memberOf,
  poolVariables,
  removalLabel,
  setOnly,
  templateChanges,
  waits,
} from './pool-edits';
import { GroupHead } from './pool-size';
import { BlueprintFields, fromPairs, isChangedMeanwhile, Pairs, pairsOf, say, typed } from './setup';
import { Heads, Section, t, Tag } from './shared';
import type {
  BlueprintRef,
  CredentialProvider,
  Pool,
  RequirementStatus,
  SpecChange,
  Stage,
  WrittenConnection,
  WrittenPool,
  WrittenTemplate,
} from './types';

type Change = (t: WrittenTemplate) => void;

export interface Subject {
  name: string;
  namespace: string;
  // pool is the pool as it is, where it is there already.
  pool?: Pool;
  requirements?: RequirementStatus[];
}

const ask = (name: string, onOk: () => unknown) =>
  Dialog.confirm({
    title: `${t('Delete')} ${name}?`,
    content: t('Removed when you apply your changes.'),
    locale: locale().Dialog,
    onOk: () => void onOk(),
  });

type Settings = { provider: string; config: Record<string, any>; form?: UIParam[]; text?: string };

const ConnectionDialog = (props: {
  of: Subject;
  template: WrittenTemplate;
  choices: Choices;
  onSave: Change;
  onClose: () => void;
}) => {
  const { of, template, choices } = props;
  const outputs = (choices.parts || [])
    .filter((p) => p.stage === 'provision')
    .map((p) => ({ name: p.name, outputs: (p.spec?.outputs || []).map((o) => o.name) }));
  const { spec } = template;
  const was = spec.credential?.credentialProvider;
  const [providers, setProviders] = useState<CredentialProvider[]>();
  const [settings, setSettings] = useState<Settings>({ provider: was?.name || '', config: {} });
  const [policy, setPolicy] = useState(spec.deletionPolicy || 'detach');
  const [every, setEvery] = useState(spec.probeIntervalSeconds || 30);
  const [after, setAfter] = useState(spec.probeTimeoutSeconds || 10);
  const [tried, setTried] = useState(false);
  const form = useRef<UISchema>(null);
  const { provider, config, text } = settings;
  // What the form can hold is settled as a provider is chosen, so that typing never swaps it for the code.
  const choose = (all: CredentialProvider[], name: string, set: Record<string, any> = {}) => {
    const shown = connectionForm(
      all.find((p) => p.name === name),
      set,
      !!was?.configFrom && name === was.name
    );
    setSettings({ provider: name, config: set, form: shown, text: shown ? undefined : asYAML(set) });
  };
  useEffect(() => {
    const opened = (all: CredentialProvider[]) => {
      setProviders(all);
      choose(all, was?.name || '', was?.config);
    };
    listCredentialProviders()
      .then((r) => opened(r?.providers || []))
      .catch(() => opened([]));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const change = (name: string) => {
    const takes = providers?.find((p) => p.name === name)?.settings;
    const before = name === was?.name ? was.config || {} : config;
    // A setting that both take stays as it is.
    choose(
      providers || [],
      name,
      name === was?.name || !takes
        ? before
        : Object.fromEntries(Object.entries(before).filter(([k]) => takes.some((p) => p.jsonKey === k)))
    );
  };
  const registered = (providers || []).map((p) => p.name);
  const cluster = memberOf(of.name, of.pool);
  const previews = evaluatedSettings(
    text === undefined ? config : fromYAML(text),
    example(of.name, cluster, template.labels)
  );
  return (
    <EditDialog
      title="Connection"
      ok="Done"
      disabled={!providers}
      onSave={async () => {
        setTried(true);
        // The form checks every field once it knows that all were submitted.
        await Promise.resolve();
        const refused = await new Promise<unknown>((done) =>
          form.current ? form.current.validate(done) : done(undefined)
        );
        const all = text === undefined ? config : fromYAML(text);
        if (!all) {
          throw { Message: t('The settings are not valid YAML') };
        }
        if (!provider || refused) {
          throw { Message: t('Check the highlighted fields') };
        }
        const set = Object.fromEntries(Object.entries(all).filter(([, v]) => !blank(v)));
        const { config: _config, configFrom, ...rest } = was || { name: '' };
        const credential: WrittenConnection = {
          type: 'credentialProvider',
          credentialProvider: {
            ...rest,
            name: provider,
            ...(Object.keys(set).length && { config: set }),
            ...(configFrom && provider === was?.name && { configFrom }),
          },
        };
        props.onSave({
          ...template,
          spec: {
            ...spec,
            credential,
            deletionPolicy: policy,
            probeIntervalSeconds: every,
            probeTimeoutSeconds: after,
          },
        });
      }}
      onClose={props.onClose}
    >
      <Field
        label="Credential Provider"
        required
        error={
          tried && !provider
            ? 'This field is required.'
            : !!registered.length && !!provider && !registered.includes(provider) && 'Not registered on this hub'
        }
      >
        {registered.length || !providers ? (
          <Select
            value={provider || undefined}
            style={{ width: '100%' }}
            aria-label="Credential Provider"
            state={providers ? undefined : 'loading'}
            dataSource={[...new Set([...registered, ...(provider ? [provider] : [])])]}
            onChange={change}
          />
        ) : (
          // Whoever may not see which are registered types the name.
          <Input
            value={provider}
            aria-label="Credential Provider"
            onChange={(v: string) => setSettings({ ...settings, provider: v.trim() })}
          />
        )}
      </Field>
      <Field label="When a Cluster Is Removed">
        <Select
          value={policy}
          style={{ width: '100%' }}
          aria-label="When a Cluster Is Removed"
          dataSource={(['detach', 'orphan'] as const).map((value) => ({ value, label: t(removalLabel(value)) }))}
          onChange={(v: 'detach' | 'orphan') => setPolicy(v)}
        />
      </Field>
      <GroupHead>Provider Settings</GroupHead>
      {providers && (
        <div className="ci-wide ci-edit-group ci-provider-settings">
          {settings.form?.length === 0 && <div className="op-help">{t('Nothing to set')}</div>}
          {!!settings.form?.length && (
            <UISchema
              key={provider}
              ref={form}
              mode="edit"
              submitted={tried}
              uiSchema={settings.form}
              definition={{ type: 'credential-provider', name: provider, description: '' }}
              value={config}
              onChange={(v: any) => setSettings((now) => ({ ...now, config: v || {} }))}
              expressions={reading('component', poolVariables(template, choices.shared, of.requirements, outputs))}
            />
          )}
          {text !== undefined && (
            <CodeField language="yaml" value={text} onChange={(v) => setSettings((now) => ({ ...now, text: v }))} />
          )}
          {!!previews.length && (
            <div className="op-help ci-previews">
              {say('On {{cluster}}:', { cluster })}
              {previews.map(([path, value]) => (
                <div key={path}>
                  {path}: <code>{value}</code>
                </div>
              ))}
            </div>
          )}
        </div>
      )}
      <GroupHead>Health Checks</GroupHead>
      <Field label="Check Every">
        <NumberPicker min={10} max={600} value={every} aria-label="Check Every" onChange={(v: number) => setEvery(v)} />{' '}
        {t('seconds')}
      </Field>
      <Field label="Fail After">
        <NumberPicker min={1} max={120} value={after} aria-label="Fail After" onChange={(v: number) => setAfter(v)} />{' '}
        {t('seconds')}
      </Field>
    </EditDialog>
  );
};

const SettingsDialog = (props: { of: Subject; template: WrittenTemplate; onSave: Change; onClose: () => void }) => {
  const { of, template } = props;
  const [prefix, setPrefix] = useState(template.namePrefix || '');
  const [labels, setLabels] = useState(pairsOf(template.labels));
  const [placement, setPlacement] = useState(pairsOf(template.placementLabels));
  const wrong = [labels, placement].map((rows) => labelsError(typed(rows)));
  const literal = prefix.trim() && !prefix.includes('$(');
  const badPrefix =
    literal && !/^[a-z0-9]([-a-z0-9]{0,38}[a-z0-9])?$/.test(prefix.trim())
      ? 'Up to 40 lower case letters, digits and hyphens'
      : undefined;
  return (
    <EditDialog
      title="Cluster Settings"
      ok="Done"
      disabled={wrong.some(Boolean) || !!badPrefix}
      onSave={async () => {
        const [l, p] = [labels, placement].map(fromPairs);
        // What was there stays where it was, so that the YAML shows only what differs.
        props.onSave(
          setOnly({
            ...template,
            namePrefix: prefix.trim() || undefined,
            labels: Object.keys(l).length ? l : undefined,
            placementLabels: Object.keys(p).length ? p : undefined,
          })
        );
      }}
      onClose={props.onClose}
    >
      <TextField
        wide
        label="Name Prefix"
        value={prefix}
        placeholder={of.name}
        error={badPrefix}
        help={<NameLike of={of} template={{ ...template, namePrefix: prefix.trim(), labels: fromPairs(labels) }} />}
        onChange={setPrefix}
      />
      <Pairs label="Labels" add="Add Label" rows={labels} error={wrong[0]} onChange={setLabels} />
      <Pairs label="Placement Labels" add="Add Label" rows={placement} error={wrong[1]} onChange={setPlacement} />
    </EditDialog>
  );
};

// NameLike is a name that a cluster can have.
const NameLike = ({ of, template }: { of: Subject; template: WrittenTemplate }) => {
  const at = evaluated(template.namePrefix || of.name, example(of.name, '', template.labels));
  return at ? (
    <>
      <Translation>Such as</Translation> {at}-7f3ka
    </>
  ) : null;
};

const Labels = ({ of }: { of?: Record<string, string> }) => (
  <span className="op-chips">
    {pairsOf(of).map(([k, v]) => (
      <Tag key={k}>{`${k}: ${v}`}</Tag>
    ))}
    {!pairsOf(of).length && <span className="row-list-muted">-</span>}
  </span>
);

// Template is what each cluster of a pool is made with. A change goes to onChange and nowhere else.
export const Template = (props: {
  of: Subject;
  template: WrittenTemplate;
  choices: Choices;
  changes?: SpecChange[];
  onChange: Change;
}) => {
  const { of, template, choices, changes, onChange } = props;
  const [open, setOpen] = useState<'blueprint' | 'connection' | 'settings'>();
  const close = () => setOpen(undefined);
  const { spec } = template;
  const reads = poolVariables(template, choices.shared, of.requirements);
  const provider = spec.credential?.credentialProvider;
  const config = Object.entries(provider?.config || {})
    .map(([k, v]) => `${k}: ${typeof v === 'object' ? JSON.stringify(v) : v}`)
    .join(', ');
  const put = (part: Partial<WrittenTemplate['spec']>) =>
    onChange({ ...template, spec: setOnly({ ...spec, ...part }) as WrittenTemplate['spec'] });
  const mark = (section: string) =>
    changes?.some((c) => c.section === section) && <span className="ci-tag ci-changed">{t('Changed')}</span>;
  const setting = (label: string, section: string, value: React.ReactNode) => (
    <div className="row-list-row" data-part={`setting/${section}`}>
      <div className="row-list-main">
        <span className="row-list-title">
          {t(label)}
          {mark(section)}
        </span>
        {value}
        <RowEdit name={section} onEdit={() => setOpen('settings')} />
      </div>
    </div>
  );
  const planes = (stage: Stage) => (
    <PartsOf
      stage={stage}
      parts={choices.parts}
      namespace={of.namespace}
      properties={spec.properties}
      reads={reads}
      changes={changes}
      onChange={(properties) => put({ properties })}
    />
  );
  return (
    <>
      <div className="ci-on-blueprint" data-part="setting/blueprint">
        <span>
          <Translation>Blueprint</Translation>{' '}
          {spec.blueprintRef ? (
            <>
              <Link to={blueprintLink(spec.blueprintRef.name, of.namespace)}>{spec.blueprintRef.name}</Link>{' '}
              <span className="row-list-muted">
                {spec.blueprintRef.revision ? versionOf(spec.blueprintRef.revision) : t('Latest')}
              </span>
            </>
          ) : (
            '-'
          )}
          {mark('blueprint')}
        </span>
        <RowEdit name="blueprint" onEdit={() => setOpen('blueprint')} />
      </div>
      <SharedUses
        title={`1. ${t('Shared')}`}
        uses={spec.shared}
        all={choices.shared}
        namespace={of.namespace}
        ok="Done"
        changes={changes}
        remove={ask}
        onChange={async (shared) => put({ shared })}
      />
      <Section title={`2. ${t('Provision')}`}>
        {planes('provision')}
        <div className="row-list ci-parts ci-part-setup ci-connection">
          <Heads of={['Connection', 'Provider', 'Settings', '']} />
          <div className="row-list-row" data-part="connection">
            <div className="row-list-main">
              <span className="row-list-title">
                {t('Credentials')}
                {mark('connection')}
              </span>
              <span className="row-list-type">
                {provider?.name || (spec.credential ? spec.credential.type : t('Not Set'))}
              </span>
              <span className="row-list-code" title={config}>
                {config || '-'}
              </span>
              <RowEdit name="connection" onEdit={() => setOpen('connection')} />
            </div>
          </div>
        </div>
      </Section>
      <Section title={`3. ${t('Deploy')}`}>{planes('deploy')}</Section>
      <Section title="Cluster Settings">
        <div className="row-list ci-parts ci-part-setting">
          <Heads of={['Setting', 'Value', '']} />
          {setting(
            'Name Prefix',
            'namePrefix',
            <span>
              <span className="row-list-code">{template.namePrefix || of.name}</span>{' '}
              <span className="row-list-muted">
                <NameLike of={of} template={template} />
              </span>
            </span>
          )}
          {setting('Labels', 'labels', <Labels of={template.labels} />)}
          {setting('Placement Labels', 'placementLabels', <Labels of={template.placementLabels} />)}
        </div>
      </Section>
      {open === 'blueprint' && (
        <BlueprintDialog
          choices={choices}
          value={spec.blueprintRef}
          onSave={(ref, planesIn) =>
            put({
              blueprintRef: ref,
              // What was set on a plane that the other blueprint does not have goes.
              properties: only(spec.properties, planesIn),
            })
          }
          onClose={close}
        />
      )}
      {open === 'connection' && (
        <ConnectionDialog of={of} template={template} choices={choices} onSave={onChange} onClose={close} />
      )}
      {open === 'settings' && <SettingsDialog of={of} template={template} onSave={onChange} onClose={close} />}
    </>
  );
};

const only = (properties: WrittenTemplate['spec']['properties'], planes: string[]) => {
  const left = Object.entries(properties || {}).filter(([name]) => planes.includes(name));
  return left.length ? Object.fromEntries(left) : undefined;
};

const BlueprintDialog = (props: {
  choices: Choices;
  value?: BlueprintRef;
  onSave: (ref: BlueprintRef, planes: string[]) => void;
  onClose: () => void;
}) => {
  const [ref, setRef] = useState(props.value);
  const { blueprints } = props.choices;
  const at = blueprints?.find((b) => b.metadata.name === ref?.name);
  return (
    <EditDialog
      title="Blueprint"
      ok="Done"
      disabled={!ref || !at}
      onSave={async () => {
        const spec = at!.revisions.find((r) => r.name === (ref!.revision || at!.latest))?.spec;
        props.onSave(
          ref!,
          (spec?.planes || []).map((p) => p.name)
        );
      }}
      onClose={props.onClose}
    >
      <BlueprintFields required blueprints={blueprints} value={ref} onChange={setRef} />
    </EditDialog>
  );
};

const countChanges = (changes: SpecChange[]) => changesBySection(changes, t).reduce((n, x) => n + x.texts.length, 0);

export interface Draft {
  was: WrittenPool;
  template: WrittenTemplate;
  changes: SpecChange[];
  count: number;
  effect: Effect;
  // replaces is how many clusters applying it replaces, or can.
  replaces: number;
}

const stays = (pool: Pool) => (pool.status.members || []).filter((m) => m.phase !== 'Leaving');

export function draftOf(was: WrittenPool, template: WrittenTemplate, pool: Pool, parts?: Part[]): Draft | undefined {
  const changes = templateChanges(was.template, template, pool.metadata.name, t);
  if (!changes.length) {
    return undefined;
  }
  const does = effectOf(
    changes,
    parts?.map((p) => ({ name: p.name, stage: p.stage, inPlace: p.spec?.inPlace }))
  );
  const all = (does === 'replaced' || does === 'either') && !waits(was);
  return { was, template, changes, effect: does, count: countChanges(changes), replaces: all ? stays(pool).length : 0 };
}

const effect = (d: Draft) => {
  if (d.effect === 'none') {
    return t('Only affects new clusters.');
  }
  if (d.effect === 'updated') {
    return t('Clusters will be updated in place.');
  }
  if (waits(d.was)) {
    return t('Existing clusters keep the old template.');
  }
  if (!d.replaces) {
    return t('There are no clusters to replace.');
  }
  if (d.effect === 'either') {
    return t('Clusters may be replaced.');
  }
  if (d.replaces === 1) {
    return t('The cluster will be replaced.');
  }
  const many = atATime(d.was);
  return many
    ? say('All {{all}} clusters will be replaced, {{many}} at a time.', { all: d.replaces, many })
    : say('All {{all}} clusters will be replaced.', { all: d.replaces });
};

// Pending is what of a pool's template is changed in the browser and not applied yet.
export const Pending = ({ of, onDiscard }: { of: Draft; onDiscard: () => void }) => {
  const [open, setOpen] = useState(false);
  return (
    <div className="op-line tone-progressing ci-unpublished">
      <div className="ci-unpublished-head">
        <span>
          <strong>
            {of.count} {t(of.count === 1 ? 'change' : 'changes')}
          </strong>{' '}
          <Translation>not applied yet.</Translation> {effect(of)}
        </span>
        <span className="ci-unpublished-actions">
          <Button onClick={() => setOpen(true)}>
            <Translation>View YAML Changes</Translation>
          </Button>
          <Button onClick={onDiscard}>
            <Translation>Discard Changes</Translation>
          </Button>
        </span>
      </div>
      <Changes changes={of.changes} />
      {open && <YamlChanges from={of.was.template} to={of.template} onClose={() => setOpen(false)} />}
    </div>
  );
};

// Placed is the Applications on a cluster, as they are when it opens.
const Placed = ({ cluster }: { cluster: string }) => {
  const [names, setNames] = useState<string>();
  useEffect(() => {
    let gone = false;
    listClusterApplications(cluster)
      .then((r) => {
        const all = (r?.applications || []).map((a) => a.name);
        const more = r?.hidden ? [say('{{count}} you may not see', { count: r.hidden })] : [];
        return !gone && setNames([...all, ...more].join(', ') || '-');
      })
      .catch(() => !gone && setNames(t('Unknown')));
    return () => {
      gone = true;
    };
  }, [cluster]);
  return <span className="row-list-type">{names ?? '…'}</span>;
};

// ApplyDialog applies a changed template, and says which clusters that replaces.
export const ApplyDialog = (props: {
  pool: Pool;
  of: Draft;
  mayDelete: boolean;
  onApply: () => Promise<void>;
  onClose: () => void;
}) => {
  const { pool, of, mayDelete } = props;
  const [meanwhile, setMeanwhile] = useState(false);
  // It takes the permission whether the pool waits with replacing them or not.
  const refused = !mayDelete && of.effect === 'replaced';
  return (
    <EditDialog
      title={`${t('Apply Changes to')} ${pool.metadata.name}`}
      ok="Apply Changes"
      disabled={refused}
      onSave={() =>
        props.onApply().catch((e) => {
          if (!isChangedMeanwhile(e)) {
            throw e;
          }
          setMeanwhile(true);
          throw { Message: t('Not applied. Check the changes above, then apply again.') };
        })
      }
      onClose={props.onClose}
    >
      {meanwhile && (
        <div className="ci-wide op-line tone-suspended ci-in-dialog">
          <Translation>Someone else changed this pool. Review your changes.</Translation>
        </div>
      )}
      <Field label="Changes" wide>
        <div className="ci-publish-changes">
          <Changes changes={of.changes} />
        </div>
      </Field>
      {of.replaces > 0 && (
        <Field label={of.effect === 'either' ? 'Clusters That May Be Replaced' : 'Clusters to Replace'} wide>
          <div className="row-list ci-to-replace">
            <Heads of={['Cluster', 'Status', 'Applications Placed Here']} />
            {stays(pool).map((m) => (
              <div className="row-list-row" key={m.name} data-replace={m.name}>
                <div className="row-list-main">
                  <Link className="row-list-title" to={clusterLink(m.name)} target="_blank">
                    {m.name}
                  </Link>
                  <span className="row-list-type">{t(memberLabel(m.phase))}</span>
                  {m.phase === 'Creating' ? <span className="row-list-muted">-</span> : <Placed cluster={m.name} />}
                </div>
              </div>
            ))}
          </div>
        </Field>
      )}
      <div className={`ci-wide op-line tone-${of.replaces ? 'suspended' : 'progressing'} ci-in-dialog`}>
        {!of.replaces
          ? effect(of)
          : t(
              pool.spec.deleteData
                ? 'Replaced clusters and everything on them will be deleted.'
                : 'Replaced clusters will be deleted. Those with data stay.'
            )}
      </div>
      {refused && (
        <div className="ci-wide op-notice tone-neutral">
          <Translation>You need permission to delete clusters.</Translation>
        </div>
      )}
    </EditDialog>
  );
};

export const askDiscard = (count: number, onOk: () => void) =>
  Dialog.confirm({
    title: `${t('Discard Changes')}?`,
    content: leaving(count),
    locale: locale().Dialog,
    onOk,
  });

export const leaving = (count: number) =>
  count === 1
    ? t('1 change to the setup is not applied yet, and will be lost.')
    : say('{{count}} changes to the setup are not applied yet, and will be lost.', { count });
