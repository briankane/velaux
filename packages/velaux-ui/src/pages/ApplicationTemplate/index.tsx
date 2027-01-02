import { Button, Loading, Message, Select } from '@alifd/next';
import type { ApplicationDetail, LoginUserInfo } from '@velaux/data';
import { connect } from 'dva';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { flushSync } from 'react-dom';

import type { ApplicationTemplate, TemplateChange } from '../../api/appTemplate';
import { changeApplicationTemplate, getApplicationTemplate, previewTemplateChange } from '../../api/appTemplate';
import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import UISchema from '../../components/UISchema';
import { sendConfig } from '../../extends/OptionsFromSelect/sendConfig';
import i18n from '../../i18n';
import { locationService } from '../../services/LocationService';
import { latestByKey } from '../../utils/latest';
import { locale } from '../../utils/locale';
import { checkPermission } from '../../utils/permission';
import type { Failure } from '../../utils/polling';
import { failureOf } from '../../utils/polling';
import { configsNamed, sentence } from '../Library/library';
import { Unread } from '../Library/parts';
import { defaultsOf, unfilled } from '../Operations/offers';
import {
  changeOf,
  labelsOf,
  objectsChanged,
  saveLabel,
  settingsAt,
  settingsLink,
  touched,
  valueText,
  versionOptions,
  wholeOf,
} from './settings';
import '../Library/index.less';
import './index.less';

type Props = {
  match: { params: { appName: string } };
  location: { search?: string };
  applicationDetail?: ApplicationDetail;
  userInfo?: LoginUserInfo;
};

// previewAfter is how long the form rests before the hub is asked what it would change.
const previewAfter = 500;

const words = { added: 'Added', removed: 'Removed', changed: 'Changed' } as const;
const tones = { added: 'healthy', removed: 'failed', changed: 'progressing' } as const;

const ChangeBadge = (props: { change: keyof typeof words }) => (
  <StatusBadge tone={tones[props.change]} label={words[props.change]} />
);

// WhatChanges says what a change does to the settings, and to what the application makes.
const WhatChanges = (props: { change: TemplateChange }) => {
  const { change } = props;
  const { changed, same } = objectsChanged(change);
  const hidden = <Translation>Hidden</Translation>;
  return (
    <>
      {change.refused && (
        <div className="library-refused" role="alert">
          {sentence(change.refused)}
        </div>
      )}
      <div className="template-changes">
        {change.from !== change.to && (
          <div className="template-change">
            <span className="template-change-name">
              <Translation>Version</Translation>
            </span>
            <span className="template-change-values">
              <del>{change.from}</del> <ins>{change.to}</ins>
            </span>
          </div>
        )}
        {change.parameters.map((p) => (
          <div key={p.name} className="template-change" data-parameter={p.name}>
            <span className="template-change-name" title={p.name}>
              {p.label || p.name}
            </span>
            <span className="template-change-values">
              {p.change !== 'added' && <del>{p.hidden ? hidden : valueText(p.was)}</del>}{' '}
              {p.change !== 'removed' && <ins>{p.hidden ? hidden : valueText(p.is)}</ins>}
            </span>
          </div>
        ))}
        {changed.map((o) => (
          <div key={`${o.component}/${o.kind}/${o.name}`} className="template-change" data-object={`${o.kind}/${o.name}`}>
            <span className="template-change-name">{o.kind}</span>
            <span className="template-change-values">{o.name}</span>
            {o.change && <ChangeBadge change={o.change} />}
          </div>
        ))}
      </div>
      {!change.refused && (
        <p className="template-changes-rest">
          {change.unknown ? (
            <Translation>What it makes afterwards shows once it is running.</Translation>
          ) : (
            changed.length === 0 && same > 0 && <Translation>Everything it makes stays as it is.</Translation>
          )}
        </p>
      )}
    </>
  );
};

// ApplicationTemplatePage is the settings of an application made from a template: the version it runs and what was
// filled in, each changed only once what that does is shown.
const ApplicationTemplatePage = (props: Props) => {
  const { appName } = props.match.params;
  const { version, revision } = settingsAt(props.location.search);
  const project = props.applicationDetail?.project?.name || '';
  const may = (action: string) =>
    checkPermission({ resource: `project:${project}/application:${appName}`, action }, project, props.userInfo);
  const canChange = may('update') && may('deploy');
  const [read, setRead] = useState<{ template?: ApplicationTemplate; failure?: Failure }>({});
  const [parameters, setParameters] = useState<Record<string, unknown>>({});
  const [checked, setChecked] = useState<{ of?: string; change?: TemplateChange; failure?: Failure }>({});
  const [refused, setRefused] = useState<Failure | undefined>();
  const [saving, setSaving] = useState(false);
  const [submitted, setSubmitted] = useState(false);
  const [again, setAgain] = useState(0);
  const form = useRef<UISchema>(null);
  const latest = useMemo(() => latestByKey<{ change?: TemplateChange; failure?: Failure }>(), []);
  const { template, failure } = read;

  useEffect(() => {
    let live = true;
    setRefused(undefined);
    getApplicationTemplate(appName, { version, revision }).then(
      (res) => {
        if (live) {
          const t = wholeOf(res);
          setRead({ template: t });
          setParameters(t.parameters);
          setChecked({});
        }
      },
      (e) => live && setRead({ failure: failureOf(e) })
    );
    return () => {
      live = false;
    };
  }, [appName, version, revision, again]);

  const ready =
    !!template &&
    !template.withdrawn &&
    !unfilled(template.uiSchema, { ...defaultsOf(template.uiSchema), ...parameters });
  const request = template && changeOf(template, parameters, revision);
  const asks = !!template && !!request && touched(template, request);
  const asked = JSON.stringify(request);
  const [retry, setRetry] = useState(0);
  useEffect(() => {
    if (!ready || !asks) {
      return undefined;
    }
    const timer = setTimeout(() => {
      const answer = previewTemplateChange(appName, JSON.parse(asked)).then(
        (change) => ({ change }),
        (e) => ({ failure: failureOf(e) })
      );
      latest('preview', answer, (out) => setChecked({ of: asked, ...out }));
    }, previewAfter);
    return () => clearTimeout(timer);
  }, [appName, asked, ready, asks, latest, retry]);

  if (failure) {
    return <Unread failure={failure} onRetry={() => setAgain((n) => n + 1)} />;
  }
  if (!template || !props.userInfo || !props.applicationDetail) {
    return <Loading visible style={{ width: '100%', minHeight: 240 }} />;
  }
  const current = checked.of === asked ? checked : {};
  const { change } = current;
  const canSave = asks && !!change && !change.refused && !change.unchanged;
  const go = (to: { version?: string; revision?: string }) => locationService.push(settingsLink(appName, to));

  const send = async () => {
    setSaving(true);
    setRefused(undefined);
    try {
      const made = await changeApplicationTemplate(appName, JSON.parse(asked));
      Message.success(<Translation>Saved</Translation>);
      const had = revision ? [] : configsNamed(template.uiSchema, template.parameters);
      const runsIn = Promise.resolve([{ targets: made.runsIn.map((cluster) => ({ cluster })) }]);
      await Promise.all(
        configsNamed(template.uiSchema, parameters)
          .filter((name) => !had.includes(name))
          .map((name) => sendConfig(runsIn, { name, project, namespace: made.configNamespace }))
      );
      locationService.push(`/applications/${appName}/config`);
    } catch (e) {
      setSaving(false);
      setRefused(failureOf(e));
    }
  };
  const save = () => {
    flushSync(() => setSubmitted(true));
    if (!form.current) {
      send();
      return;
    }
    form.current.validate((error?: string) => !error && send());
  };

  return (
    <div className="application-template">
      {refused && (
        <div className="library-refused" role="alert">
          {sentence(refused.message) || <Translation>VelaUX couldn&apos;t be reached.</Translation>}
        </div>
      )}
      <section className="library-panel template-version">
        <div className="template-version-pick">
          <span className="template-version-label">
            <Translation>Version</Translation>
          </span>
          {canChange ? (
            <Select
              value={template.version}
              dataSource={versionOptions(template, i18n.t('Installed').toString())}
              onChange={(v: string) => go({ version: v })}
              locale={locale().Select}
              aria-label={i18n.t('Version').toString()}
            />
          ) : (
            <span>{template.version}</span>
          )}
          {canChange && template.update && template.update !== template.version && (
            <Button text type="primary" onClick={() => go({ version: template.update })} data-action="update">
              {i18n.t('Update to {{version}}', { version: template.update }).toString()}
            </Button>
          )}
        </div>
        {canChange && (
          <div className="template-version-actions">
            {(asks || version || revision) && (
              <Button
                onClick={() => {
                  go({});
                  setAgain((n) => n + 1);
                }}
              >
                <Translation>Discard</Translation>
              </Button>
            )}
            <Button type="primary" loading={saving} disabled={saving || !canSave} onClick={save} data-action="save">
              <Translation>{saveLabel(template)}</Translation>
            </Button>
          </div>
        )}
      </section>
      {!canChange && (
        <Message type="notice" className="template-notice">
          <Translation>Read only. You do not have permission to change this application.</Translation>
        </Message>
      )}
      {template.withdrawn && (
        <Message type="warning" className="template-notice">
          {template.versions.length > 0
            ? i18n
                .t('Version {{version}} is no longer available. Choose another version to change the settings.', {
                  version: template.version,
                })
                .toString()
            : i18n.t('This template is no longer available to the project. The application keeps running.').toString()}
        </Message>
      )}
      {canChange && revision && (
        <Message type="notice" className="template-notice">
          {i18n.t('These are the settings of revision {{revision}}. Save to go back to them.', { revision }).toString()}
        </Message>
      )}
      {!!template.dropped?.length && !template.withdrawn && (
        <Message type="warning" className="template-notice">
          {i18n
            .t('Version {{version}} does not take these settings, so their values are removed: {{settings}}', {
              version: template.version,
              settings: labelsOf(template.dropped, template.uiSchema),
            })
            .toString()}
        </Message>
      )}
      {!template.withdrawn && (
        <section className="library-panel">
          <h2>
            <Translation>Settings</Translation>
          </h2>
          {template.uiSchema?.length ? (
            // inert keeps the form from being used, by keyboard as well.
            <div {...(canChange ? {} : { inert: '' })}>
              <UISchema
                key={`${template.version}/${revision}/${template.generation}/${again}`}
                ref={form}
                mode="edit"
                project={project}
                submitted={submitted}
                uiSchema={template.uiSchema}
                value={template.parameters}
                onChange={(v: any) => setParameters(v || {})}
              />
            </div>
          ) : (
            <Translation>This version has no settings.</Translation>
          )}
        </section>
      )}
      {canChange && !template.withdrawn && (
        <section className="library-panel" data-section="changes">
          <h2>
            <Translation>What Changes</Translation>
          </h2>
          {!asks || change?.unchanged ? (
            <Translation>Nothing yet. Change a setting or the version to see what it does.</Translation>
          ) : !ready ? (
            <Translation>Fill in what is needed above to see what changes.</Translation>
          ) : current.failure ? (
            <div className="library-refused" role="alert">
              {sentence(current.failure.message) || <Translation>VelaUX couldn&apos;t be reached.</Translation>}{' '}
              <Button
                text
                type="primary"
                onClick={() => {
                  setAgain((n) => n + 1);
                  setRetry((n) => n + 1);
                }}
              >
                <Translation>Reload</Translation>
              </Button>
            </div>
          ) : change ? (
            <WhatChanges change={change} />
          ) : (
            <Translation>Checking…</Translation>
          )}
        </section>
      )}
    </div>
  );
};

export default connect((store: any) => ({
  applicationDetail: store.application.applicationDetail,
  userInfo: store.user.userInfo,
}))(ApplicationTemplatePage);
