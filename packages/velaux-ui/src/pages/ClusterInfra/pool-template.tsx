import { Button, Dialog, Input, NumberPicker, Select } from '@alifd/next';
import type { UIParam } from '@velaux/data';
import { Link } from 'dva/router';
import React, { useEffect, useRef, useState } from 'react';
import { AiOutlinePlus } from 'react-icons/ai';

import { listClusterApplications, listCredentialProviders } from '../../api/clusterInfra';
import { Translation } from '../../components/Translation';
import { TypeLabel } from '../../components/TypeLabel';
import UISchema from '../../components/UISchema';
import { splitType } from '../../utils/definitionVersion';
import { locale } from '../../utils/locale';
import {
  asYAML,
  Changes,
  CodeField,
  EditDialog,
  Field,
  fromYAML,
  Mark,
  RowEdit,
  TextField,
  YamlChanges,
} from './editing';
import { blank, changesBySection, dropComponent, putNamed } from './edits';
import { blueprintLink, clusterLink, memberLabel, versionOf } from './model';
import { ComponentDialog, ComponentTrait, reading } from './plane-parts';
import {
  atATime,
  connectionForm,
  evaluated,
  evaluatedSettings,
  example,
  labelsError,
  memberOf,
  poolVariables,
  removalLabel,
  setOnly,
  shortDuration,
  templateChanges,
  waits,
} from './pool-edits';
import { GroupHead } from './pool-size';
import { BlueprintFields, fromPairs, isChangedMeanwhile, Pairs, pairsOf, say, typed, useBlueprints } from './setup';
import { Heads, Section, t, Tag } from './shared';
import type {
  CredentialProvider,
  Pool,
  RequirementStatus,
  SpecChange,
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

type Open =
  | { of: 'component'; name?: string }
  | { of: 'trait'; name: string; type?: string }
  | { of: 'connection' | 'settings' };

const newest = 'Each new cluster takes the newest version';

const ask = (name: string, onOk: () => void) =>
  Dialog.confirm({
    title: `${t('Delete')} ${name}?`,
    content: t('It is removed once the changes are applied.'),
    locale: locale().Dialog,
    onOk,
  });

type Settings = { provider: string; config: Record<string, any>; form?: UIParam[]; text?: string };

const ConnectionDialog = (props: { of: Subject; template: WrittenTemplate; onSave: Change; onClose: () => void }) => {
  const { of, template } = props;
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
        help={t('How KubeVela gets access to each cluster')}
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
      <Field label="When a Cluster Is Removed" help={t('The credentials that the hub reaches the cluster with')}>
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
              expressions={reading('component', poolVariables(template, of.requirements, true))}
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
  const blueprints = useBlueprints(of.namespace);
  const [ref, setRef] = useState(template.spec.blueprintRef);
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
            spec: setOnly({ ...template.spec, blueprintRef: ref }),
          })
        );
      }}
      onClose={props.onClose}
    >
      <BlueprintFields blueprints={blueprints} value={ref} onChange={setRef} />
      <TextField
        wide
        label="Name Prefix"
        value={prefix}
        placeholder={of.name}
        error={badPrefix}
        help={<NameLike of={of} template={{ ...template, namePrefix: prefix.trim(), labels: fromPairs(labels) }} />}
        onChange={setPrefix}
      />
      <Pairs
        label="Labels"
        add="Add Label"
        rows={labels}
        error={wrong[0]}
        help={t('Rollouts and requirements choose clusters by these')}
        onChange={setLabels}
      />
      <Pairs
        label="Placement Labels"
        add="Add Label"
        rows={placement}
        error={wrong[1]}
        help={t('Applications are placed by these, once a cluster is ready')}
        onChange={setPlacement}
      />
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

// Template is what each cluster of a pool is made from. A change goes to onChange and nowhere else.
export const Template = (props: {
  of: Subject;
  template: WrittenTemplate;
  changes?: SpecChange[];
  onChange: Change;
}) => {
  const { of, template, changes, onChange } = props;
  const [open, setOpen] = useState<Open>();
  const close = () => setOpen(undefined);
  const save = async (next: WrittenTemplate) => onChange(next);
  const reads = poolVariables(template, of.requirements);
  const { spec } = template;
  const provider = spec.credential?.credentialProvider;
  const config = Object.entries(provider?.config || {}).map(
    ([k, v]) => `${k}: ${typeof v === 'object' ? JSON.stringify(v) : v}`
  );
  const mark = (section: string, name?: string) =>
    name === undefined ? (
      changes?.some((c) => c.section === section) && <span className="ci-tag ci-changed">{t('Changed')}</span>
    ) : (
      <Mark of={{ changes }} section={section} name={name} published={!!changes} />
    );
  const setting = (label: string, section: string, value: React.ReactNode, use: string) => (
    <div className="row-list-row" data-part={`setting/${section}`}>
      <div className="row-list-main">
        <span className="row-list-title">
          {t(label)}
          {mark(section)}
        </span>
        {value}
        <span className="row-list-type">{t(use)}</span>
        <RowEdit name={section} onEdit={() => setOpen({ of: 'settings' })} />
      </div>
    </div>
  );
  const opened =
    open?.of === 'component' || open?.of === 'trait'
      ? template.components.find((c) => c.name === open.name)
      : undefined;
  return (
    <>
      <Section
        title="Components"
        aside={<Button onClick={() => setOpen({ of: 'component' })}>{t('New Component')}</Button>}
      >
        {template.components.length ? (
          <div className="row-list ci-parts editable ci-part-components">
            <Heads of={['Component', 'Type', 'After', 'Traits', '']} />
            {template.components.map((c) => (
              <div className="row-list-row" key={c.name} data-part={`component/${c.name}`}>
                <div className="row-list-main">
                  <span className="row-list-title">
                    {c.name}
                    {mark('components', c.name)}
                  </span>
                  <TypeLabel className="row-list-type" type={c.type} />
                  <span className="row-list-type">{c.dependsOn?.join(', ') || '-'}</span>
                  <span className="op-chips">
                    {(c.traits || []).map((x) => (
                      <button
                        key={x.type}
                        type="button"
                        className="ci-tag ci-tag-button"
                        title={t('Edit Trait')}
                        onClick={() => setOpen({ of: 'trait', name: c.name, type: x.type })}
                      >
                        {splitType(x.type).name}
                      </button>
                    ))}
                    <button
                      type="button"
                      className="ci-tag ci-tag-button"
                      title={t('New Trait')}
                      aria-label={t('New Trait')}
                      onClick={() => setOpen({ of: 'trait', name: c.name })}
                    >
                      <AiOutlinePlus />
                    </button>
                  </span>
                  <RowEdit
                    name={c.name}
                    onEdit={() => setOpen({ of: 'component', name: c.name })}
                    // KubeVela keeps no pool with none.
                    onDelete={
                      template.components.length > 1 || !of.pool
                        ? () => ask(c.name, () => onChange(dropComponent(template, c.name)))
                        : undefined
                    }
                  />
                </div>
              </div>
            ))}
          </div>
        ) : (
          <div className="ci-none">
            <Translation>No components yet. They create the cluster.</Translation>
          </div>
        )}
      </Section>
      <Section title="Connection">
        <div className="row-list ci-parts ci-part-template">
          <Heads of={['Credential Provider', 'Settings', 'When Removed', '']} />
          <div className="row-list-row" data-part="connection">
            <div className="row-list-main">
              <span className="row-list-title">
                {provider?.name || (spec.credential ? spec.credential.type : t('Not Set'))}
                {mark('connection')}
              </span>
              <span className="row-list-code" title={config.join(', ')}>
                {config.join(', ') || '-'}
              </span>
              <span className="row-list-type">{t(removalLabel(spec.deletionPolicy))}</span>
              <RowEdit name="connection" onEdit={() => setOpen({ of: 'connection' })} />
            </div>
          </div>
        </div>
      </Section>
      <Section title="Cluster Settings">
        <div className="row-list ci-parts ci-part-template">
          <Heads of={['Setting', 'Value', 'Used For', '']} />
          {setting(
            'Blueprint',
            'blueprint',
            <span>
              {spec.blueprintRef ? (
                <>
                  <Link to={blueprintLink(spec.blueprintRef.name, of.namespace)}>{spec.blueprintRef.name}</Link>{' '}
                  <span className="row-list-muted">
                    {spec.blueprintRef.revision
                      ? versionOf(spec.blueprintRef.revision)
                      : t('Newest, Moved by Rollouts')}
                  </span>
                </>
              ) : (
                '-'
              )}
            </span>,
            'Planes on each cluster'
          )}
          {setting(
            'Name Prefix',
            'namePrefix',
            <span>
              <span className="row-list-code">{template.namePrefix || of.name}</span>{' '}
              <span className="row-list-muted">
                <NameLike of={of} template={template} />
              </span>
            </span>,
            'Cluster names'
          )}
          {setting('Labels', 'labels', <Labels of={template.labels} />, 'Rollouts and requirements')}
          {setting(
            'Placement Labels',
            'placementLabels',
            <Labels of={template.placementLabels} />,
            'Placing Applications'
          )}
        </div>
      </Section>
      {open?.of === 'component' && (
        <ComponentDialog
          spec={template}
          component={opened}
          ok="Done"
          reads={reads}
          hint={newest}
          onSave={(c) => save({ ...template, components: putNamed(template.components, c) })}
          onClose={close}
        />
      )}
      {open?.of === 'trait' && opened && (
        <ComponentTrait
          component={opened}
          type={open.type}
          reads={reads}
          hint={newest}
          onSave={(c) => save({ ...template, components: putNamed(template.components, c) })}
          onDelete={(c) => {
            close();
            onChange({ ...template, components: putNamed(template.components, c) });
          }}
          onClose={close}
        />
      )}
      {open?.of === 'connection' && <ConnectionDialog of={of} template={template} onSave={onChange} onClose={close} />}
      {open?.of === 'settings' && <SettingsDialog of={of} template={template} onSave={onChange} onClose={close} />}
    </>
  );
};

const countChanges = (changes: SpecChange[]) => changesBySection(changes, t).reduce((n, x) => n + x.texts.length, 0);

export interface Draft {
  was: WrittenPool;
  template: WrittenTemplate;
  changes: SpecChange[];
  count: number;
  // replaces is how many clusters applying it replaces.
  replaces: number;
}

const stays = (pool: Pool) => (pool.status.members || []).filter((m) => m.phase !== 'Leaving');

export function draftOf(was: WrittenPool, template: WrittenTemplate, pool: Pool): Draft | undefined {
  const changes = templateChanges(was.template, template, pool.metadata.name, t);
  if (!changes.length) {
    return undefined;
  }
  // A changed name prefix is for new clusters only.
  const all = changes.some((c) => c.section !== 'namePrefix') && !waits(was);
  return { was, template, changes, count: countChanges(changes), replaces: all ? stays(pool).length : 0 };
}

const effect = (d: Draft) => {
  if (!d.changes.some((c) => c.section !== 'namePrefix')) {
    return t('Only new clusters take the new name prefix.');
  }
  if (waits(d.was)) {
    return t('Clusters keep the old template until they are removed or a workflow step replaces them.');
  }
  if (!d.replaces) {
    return t('There are no clusters to replace.');
  }
  if (d.replaces === 1) {
    return t('Applying them replaces the cluster with a new one.');
  }
  const many = atATime(d.was);
  return many
    ? say('Applying them replaces all {{all}} clusters with new ones, {{many}} at a time.', { all: d.replaces, many })
    : say('Applying them replaces all {{all}} clusters with new ones, a few at a time.', { all: d.replaces });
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
  // KubeVela takes a changed template for one that replaces clusters, whether the pool waits with it or not.
  const refused = !mayDelete && of.changes.some((c) => c.section !== 'namePrefix');
  const drain = shortDuration(of.was.drainTimeout) || '5m';
  const surges = !/^0+%?$/.test(String(of.was.updateStrategy?.maxSurge ?? 1));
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
          <Translation>Somebody else changed this pool. The changes below are now compared with theirs.</Translation>
        </div>
      )}
      <Field label="Changes" wide>
        <div className="ci-publish-changes">
          <Changes changes={of.changes} />
        </div>
      </Field>
      {of.replaces > 0 && (
        <Field label="Clusters to Replace" wide>
          <div className="row-list ci-to-replace">
            <Heads of={['Cluster', 'Status', 'Applications Placed Here']} />
            {stays(pool).map((m) => (
              <div className="row-list-row" key={m.name} data-replace={m.name}>
                <div className="row-list-main">
                  {m.phase === 'Creating' ? (
                    <span className="row-list-title">{m.name}</span>
                  ) : (
                    <Link className="row-list-title" to={clusterLink(m.name)} target="_blank">
                      {m.name}
                    </Link>
                  )}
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
          : `${t(
              surges
                ? 'A new cluster is added first. Once Applications are healthy on it, they leave an old one, which is then deleted with everything on it.'
                : 'Applications leave an old cluster, which is deleted with everything on it before a new one is added.'
            )} ${say('After {{time}} it is deleted even if Applications are still there.', { time: drain })}`}
      </div>
      {refused && (
        <div className="ci-wide op-notice tone-neutral">
          <Translation>You need permission to delete clusters to make this change.</Translation>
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
    ? t('1 change to the cluster template is not applied yet, and will be lost.')
    : say('{{count}} changes to the cluster template are not applied yet, and will be lost.', { count });
