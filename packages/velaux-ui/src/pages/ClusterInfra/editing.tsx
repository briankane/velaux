import { Button, Dialog, Form, Input, Message } from '@alifd/next';
import yaml from 'js-yaml';
import React, { useCallback, useEffect, useRef, useState } from 'react';
import { AiOutlineDelete, AiOutlineEdit } from 'react-icons/ai';

import { discardSpec, editSpec, getSpec, publishSpec } from '../../api/clusterInfra';
import type { SpecKind } from '../../api/clusterInfra';
import DefinitionCode from '../../components/DefinitionCode';
import { DiffEditor } from '../../components/DiffEditor';
import ModalWithFooter from '../../components/ModalWithFooter';
import { RowAction } from '../../components/RowAction';
import { Translation } from '../../components/Translation';
import { locale } from '../../utils/locale';
import { changesBySection, isVersion, markOf, nextVersion, sectionTitles } from './edits';
import { versionOf } from './model';
import { Badge, Heads, t, Tag } from './shared';
import type { Meta, Parameter, Publication, SpecChange, SpecToEdit } from './types';

export const refusal = (e: any): string => e?.Message || t('Could not save the change');

export interface Editing<T> {
  edit: SpecToEdit<T>;
  // save puts what change makes of the spec in its place. It fails where somebody else changed it since it was read.
  save: (change: (spec: T) => T, more?: { parameters?: Parameter[] }) => Promise<void>;
}

// useEditing has all that a plane or a blueprint is written as, for whoever may change it, and reads it again when it changes.
export function useEditing<T>(
  of: SpecKind,
  metadata: Meta,
  now: Publication,
  reload: () => Promise<void>
): Editing<T> | undefined {
  const [edit, setEdit] = useState<SpecToEdit<T>>();
  const may = now.editable || now.publishable;
  const { name, namespace } = metadata;
  const gone = useRef(false);
  const read = useCallback(
    () => getSpec<T>(of, { name, namespace }).then((r) => !gone.current && setEdit(r)),
    [of, name, namespace]
  );
  const mark = JSON.stringify(now);
  useEffect(() => {
    gone.current = false;
    if (may) {
      read().catch((e: any) => Message.error(e?.Message || t('Could not load the settings')));
    }
    return () => {
      gone.current = true;
    };
  }, [may, mark, read]);
  if (!may || !edit) {
    return undefined;
  }
  return {
    edit,
    save: async (change, more) => {
      try {
        await editSpec(of, metadata, { spec: change(edit.spec), version: edit.version, ...more });
      } catch (e) {
        read().catch(() => undefined);
        throw e;
      }
      await Promise.all([read(), reload()]);
    },
  };
}

// EditDialog has the fields of one part. onSave gives nothing where they are not right yet, and why saving was refused stays
// in the dialog.
export const EditDialog = (props: {
  title: string;
  ok?: string;
  // cancel is what closing without saving is called, or null where there is nothing to save.
  cancel?: string | null;
  width?: number;
  disabled?: boolean;
  extra?: React.ReactNode;
  onSave: () => Promise<unknown> | undefined | void;
  onClose: () => void;
  children: React.ReactNode;
}) => {
  const [saving, setSaving] = useState(false);
  const [refused, setRefused] = useState('');
  const save = () => {
    const going = props.onSave();
    if (!going) {
      return;
    }
    setSaving(true);
    setRefused('');
    going.then(props.onClose).catch((e: any) => {
      setSaving(false);
      setRefused(refusal(e));
    });
  };
  return (
    <ModalWithFooter
      title={t(props.title)}
      width={props.width || 760}
      onClose={props.onClose}
      extButtons={
        <>
          {props.extra}
          {props.cancel !== null && (
            <Button type="secondary" onClick={props.onClose}>
              <Translation>{props.cancel || 'Cancel'}</Translation>
            </Button>
          )}
          <Button type="primary" loading={saving} disabled={props.disabled} onClick={save}>
            <Translation>{props.ok || 'Save'}</Translation>
          </Button>
        </>
      }
    >
      <Form labelAlign="top" className="ci-dialog ci-edit">
        {props.children}
      </Form>
      {refused && <div className="op-notice ci-notice tone-failed">{refused}</div>}
    </ModalWithFooter>
  );
};

export const Field = (props: {
  label: string;
  required?: boolean;
  help?: React.ReactNode;
  error?: string | false;
  wide?: boolean;
  children: React.ReactNode;
}) => (
  <Form.Item
    label={t(props.label)}
    required={props.required}
    className={props.wide ? 'ci-wide' : ''}
    validateState={props.error ? 'error' : undefined}
    help={props.error ? t(props.error) : undefined}
  >
    {props.children}
    {props.help && !props.error && <div className="op-help">{props.help}</div>}
  </Form.Item>
);

export const TextField = (props: {
  label: string;
  value?: string;
  onChange: (v: string) => void;
  required?: boolean;
  disabled?: boolean;
  placeholder?: string;
  help?: React.ReactNode;
  error?: string | false;
  wide?: boolean;
}) => {
  const { label, required, help, error, wide, ...input } = props;
  return (
    <Field {...{ label, required, help, error, wide }}>
      <Input {...input} value={input.value || ''} aria-label={label} />
    </Field>
  );
};

let editors = 0;

// CodeField edits text in the code editor.
export const CodeField = (props: { value: string; language: string; onChange: (v: string) => void }) => {
  const [id] = useState(() => `ci-code-${++editors}`);
  return (
    <div id={id} className="ci-code">
      <DefinitionCode containerId={id} language={props.language} value={props.value} onChange={props.onChange} />
    </div>
  );
};

// asYAML is a value as text to edit, and fromYAML what it says, or undefined where it is no object.
export const asYAML = (v: unknown) => (v ? yaml.dump(v, { noRefs: true }) : '');
export function fromYAML(text: string): Record<string, any> | undefined {
  try {
    const v = yaml.load(text) ?? {};
    return typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, any>) : undefined;
  } catch (e) {
    return undefined;
  }
}

// Mark says that a row differs from the newest version.
export const Mark = (props: { of: Publication; section: string; name: string; published: boolean }) => {
  const mark = props.published && markOf(props.of, props.section, props.name);
  return mark ? <span className="ci-tag ci-changed">{t(mark)}</span> : null;
};

export const RowEdit = (props: { name: string; onEdit: () => void; onDelete?: () => void }) => (
  <span className="row-list-actions ci-row-edit">
    <RowAction icon={<AiOutlineEdit />} label="Edit" onClick={props.onEdit} data-edit={props.name} />
    {props.onDelete && (
      <RowAction icon={<AiOutlineDelete />} label="Delete" danger onClick={props.onDelete} data-delete={props.name} />
    )}
  </span>
);

// askDelete asks before a part is taken out.
export const askDelete = (name: string, save: () => Promise<unknown>, more?: string) => {
  Dialog.confirm({
    title: `${t('Delete')} ${name}?`,
    content: more || t('Clusters keep it until a version without it is published and rolled out.'),
    locale: locale().Dialog,
    onOk: () => save().catch((e: any) => Message.error(refusal(e))) as any,
  });
};

export const Changes = ({ changes }: { changes: SpecChange[] }) => (
  <dl className="ci-changes">
    {changesBySection(changes, t).map(({ section, texts }) => (
      <div key={section} data-section={section}>
        <dt>
          <Translation>{sectionTitles[section] || section}</Translation>
        </dt>
        <dd>
          {texts.slice(0, 12).map((text, i) => (
            <span key={i}>{text}</span>
          ))}
          {texts.length > 12 && <em>{`+${texts.length - 12}`}</em>}
        </dd>
      </div>
    ))}
  </dl>
);

type Of<T> = {
  of: SpecKind;
  metadata: Meta;
  latest?: string;
  now: Publication;
  editing?: Editing<T>;
  reload: () => Promise<void>;
};

export const YamlChanges = (props: { from: unknown; to: unknown; onClose: () => void }) => (
  <ModalWithFooter title={t('YAML Changes')} width="80vw" onClose={props.onClose}>
    <div id="ci-yaml-changes" className="ci-diff" />
    <DiffEditor id="ci-yaml-changes" base={asYAML(props.from)} target={asYAML(props.to)} />
  </ModalWithFooter>
);

// UnpublishedNotice is what differs from the newest version, and what may be done about it.
export const UnpublishedNotice = <T,>({ of, metadata, latest, now, editing, reload }: Of<T>) => {
  const [open, setOpen] = useState(false);
  if (now.publishing) {
    return (
      <div className={`op-line tone-${now.problem ? 'failed' : 'progressing'}`}>
        {now.problem ? (
          <>
            <strong>
              v{now.publishing} <Translation>was not published</Translation>:
            </strong>{' '}
            {now.problem}
          </>
        ) : (
          <>
            <Translation>Publishing</Translation> v{now.publishing}
          </>
        )}
      </div>
    );
  }
  if (!now.changed) {
    return null;
  }
  if (!latest) {
    return (
      <div className="op-line tone-progressing">
        <Translation>No version published yet. Clusters can only use published versions.</Translation>
      </div>
    );
  }
  const changes = now.editable && editing?.edit.changes ? editing.edit.changes : now.changes || [];
  const count = changesBySection(changes, t).reduce((n, x) => n + x.texts.length, 0);
  const discard = () => {
    Dialog.confirm({
      title: `${t('Discard Changes')}?`,
      content: `${t('Everything goes back to how it is in')} ${versionOf(latest)}.`,
      locale: locale().Dialog,
      onOk: () =>
        discardSpec(of, metadata, editing!.edit.version)
          .then(reload)
          .catch((e: any) => Message.error(refusal(e))) as any,
    });
  };
  return (
    <div className="op-line tone-progressing ci-unpublished">
      <div className="ci-unpublished-head">
        <span>
          <strong>
            {count} {t(count === 1 ? 'change' : 'changes')}
          </strong>{' '}
          <Translation>since</Translation> {versionOf(latest)}.{' '}
          <Translation>Clusters stay on the published versions until this one is published and rolled out.</Translation>
        </span>
        {now.editable && editing && (
          <span className="ci-unpublished-actions">
            <Button onClick={() => setOpen(true)}>
              <Translation>View YAML Changes</Translation>
            </Button>
            <Button onClick={discard}>
              <Translation>Discard Changes</Translation>
            </Button>
          </span>
        )}
      </div>
      <Changes changes={changes} />
      {open && editing && (
        <YamlChanges from={editing.edit.published} to={editing.edit.spec} onClose={() => setOpen(false)} />
      )}
    </div>
  );
};

export const UnpublishedBadge = ({ now }: { now: Publication }) =>
  now.publishing ? (
    <Badge
      state={now.problem ? { tone: 'failed', label: 'Not Published' } : { tone: 'progressing', label: 'Publishing' }}
      title={now.problem}
    />
  ) : now.changed ? (
    <Badge state={{ tone: 'progressing', label: 'Unpublished Changes' }} />
  ) : null;

const kinds: Record<string, string> = {
  component: 'Component',
  trait: 'Trait',
  source: 'Source',
  policy: 'Policy',
  workflowstep: 'Workflow Step',
};

const wait = (ms: number) => new Promise((done) => setTimeout(done, ms));

// PublishDialog publishes what is written as a version. Once KubeVela has made it, after says what can be done next.
export const PublishDialog = <T,>(
  props: Of<T> & {
    editing: Editing<T>;
    // published reads whether the version is there yet, or fails with why it can't be.
    published: (version: string) => Promise<boolean>;
    // about is what else to look at before publishing.
    about?: React.ReactNode;
    note: string;
    after?: (version: string, close: () => void) => React.ReactNode;
    onClose: () => void;
  }
) => {
  const { of, metadata, latest, onClose } = props;
  // What is published is what the dialog showed.
  const [edit] = useState(props.editing.edit);
  const [version, setVersion] = useState(nextVersion(versionOf(latest)));
  const [busy, setBusy] = useState(false);
  const [refused, setRefused] = useState('');
  const [done, setDone] = useState<string>();
  const closed = useRef(false);
  useEffect(
    () => () => {
      closed.current = true;
    },
    []
  );
  const publish = async () => {
    setBusy(true);
    setRefused('');
    try {
      await publishSpec(of, metadata, { publish: version.trim(), version: edit.version });
      const bare = version.trim().replace(/^v/, '');
      let there = false;
      for (let i = 0; i < 20 && !there && !closed.current; i++) {
        there = await props.published(bare);
        if (!there) {
          await wait(1000);
        }
      }
      await props.reload();
      if (closed.current) {
        return;
      }
      if (!there || !props.after) {
        onClose();
        return;
      }
      setDone(bare);
    } catch (e: any) {
      props.reload().catch(() => undefined);
      setRefused(e?.Message || t('Could not publish the version'));
    }
    setBusy(false);
  };
  if (done) {
    return <>{props.after!(done, onClose)}</>;
  }
  const changes = edit.changes || [];
  const definitions = edit.definitions || [];
  const unkept = definitions.filter((d) => d.latest);
  return (
    <ModalWithFooter
      title={`${t('Publish Version of')} ${metadata.name}`}
      width={760}
      onClose={onClose}
      extButtons={
        <>
          <Button type="secondary" onClick={onClose}>
            <Translation>Cancel</Translation>
          </Button>
          <Button type="primary" loading={busy} disabled={!isVersion(version)} onClick={publish}>
            <Translation>Publish</Translation>
          </Button>
        </>
      }
    >
      <Form labelAlign="top" className="ci-dialog">
        <Field
          label="Version"
          required
          error={!isVersion(version) && 'Three numbers, such as v1.2.0'}
          help={
            <>
              {latest && (
                <>
                  <Translation>Newest is</Translation> {versionOf(latest)}.{' '}
                </>
              )}
              <Translation>A published version can&apos;t be changed.</Translation>
            </>
          }
        >
          <Input value={version} onChange={setVersion} aria-label="Version" className="ci-version" />
        </Field>
      </Form>
      {latest && (
        <>
          <h4 className="ci-publish-title">
            <Translation>Changes Since</Translation> {versionOf(latest)}
          </h4>
          {changes.length ? (
            <div className="ci-publish-changes">
              <Changes changes={changes} />
            </div>
          ) : (
            <div className="op-help">
              <Translation>
                {of === 'planes'
                  ? 'No changes. Publishing takes the newest version of each definition.'
                  : 'No changes. Publishing takes the newest version of each plane that names none.'}
              </Translation>
            </div>
          )}
        </>
      )}
      {definitions.length > 0 && (
        <>
          <h4 className="ci-publish-title">
            <Translation>Definition Versions</Translation>
          </h4>
          <div className="row-list ci-definitions">
            <Heads of={['Definition', 'Kind', 'Used By', 'Version']} />
            {definitions.map((d) => (
              <div className="row-list-row" key={`${d.kind}/${d.name}/${d.version}`} data-definition={d.name}>
                <div className="row-list-main">
                  <span className="row-list-title">{d.name}</span>
                  <span className="row-list-type">{t(kinds[d.kind] || d.kind)}</span>
                  <span className="row-list-type">{d.usedBy.join(', ')}</span>
                  {d.version ? (
                    <span>{d.version}</span>
                  ) : (
                    <span className="row-list-muted">{t(d.latest ? 'Latest' : 'Unknown')}</span>
                  )}
                </div>
              </div>
            ))}
          </div>
          {!!unkept.length && (
            <div className="op-notice ci-notice tone-suspended" data-warning="unkept">
              <Translation>The plane keeps no version of these definitions:</Translation>{' '}
              <strong>{unkept.map((d) => d.name).join(', ')}</strong>.{' '}
              <Translation>
                A change to one reaches each cluster the next time the plane runs there, without a new version of the
                plane.
              </Translation>
            </div>
          )}
        </>
      )}
      {props.about}
      <div className="op-notice ci-notice tone-progressing">
        <Translation>{props.note}</Translation>
      </div>
      {refused && <div className="op-notice ci-notice tone-failed">{refused}</div>}
    </ModalWithFooter>
  );
};

export const NewestTag = ({ latest }: { latest?: string }) =>
  latest ? <Tag>{`${t('Newest')}: ${versionOf(latest)}`}</Tag> : <Tag>{t('No Version Yet')}</Tag>;

// UnpublishedMark says so in a row of a list.
export const UnpublishedMark = ({ now }: { now: Publication }) =>
  now.changed ? <span className="ci-tag ci-changed ci-mark">{t('Unpublished Changes')}</span> : null;
