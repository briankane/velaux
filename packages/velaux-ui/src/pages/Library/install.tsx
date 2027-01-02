import { Button, Form, Input, Loading, Message, Select } from '@alifd/next';
import { connect } from 'dva';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { flushSync } from 'react-dom';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';

import { getApplicationList } from '../../api/application';
import type { AppTemplateDetail, Installed, Preview } from '../../api/appTemplate';
import { getAppTemplate, installAppTemplate, previewAppTemplate } from '../../api/appTemplate';
import Empty from '../../components/Empty';
import { PageHeader } from '../../components/PageHeader';
import { Translation } from '../../components/Translation';
import UISchema from '../../components/UISchema';
import { sendConfig } from '../../extends/OptionsFromSelect/sendConfig';
import i18n from '../../i18n';
import { locationService } from '../../services/LocationService';
import { projectView } from '../../utils/currentProject';
import { latestByKey } from '../../utils/latest';
import { locale } from '../../utils/locale';
import type { Failure } from '../../utils/polling';
import { failureOf } from '../../utils/polling';
import { defaultsOf, unfilled } from '../Operations/offers';
import type { Filled } from './library';
import {
  aboutOf,
  carriedOver,
  configsNamed,
  destinationLabel,
  installedAs,
  madeBy,
  nameProblem,
  placeLabel,
  requestOf,
  sentence,
  startingAt,
  titleOf,
  wholeOf,
} from './library';
import { Unread } from './parts';
import './index.less';

type Props = {
  match: { params: { name: string } };
  currentProject?: { current: string; resolved: boolean };
};

// previewAfter is how long the form rests before the hub is asked what it would make.
const previewAfter = 500;

const rest = (ms: number) => new Promise((done) => setTimeout(done, ms));

// openInstalled goes to the application's page once VelaUX has read it from the hub, or else to the list.
async function openInstalled(project: string, made: Installed) {
  for (let tries = 0; tries < 15; tries++) {
    const res: any = await getApplicationList({ project }).catch(() => undefined);
    const app = installedAs(res?.applications, made);
    if (app) {
      locationService.push(`/applications/${app.name}`);
      return;
    }
    await rest(1000);
  }
  locationService.push('/applications');
}

const Makes = (props: { preview?: Preview; waiting: boolean; ready: boolean }) => {
  const { preview, waiting, ready } = props;
  if (!ready) {
    return <Translation>Fill in what is needed above to see what this makes.</Translation>;
  }
  if (!preview) {
    return <Translation>{waiting ? 'Checking…' : 'This can be installed. What it makes shows once it is running.'}</Translation>;
  }
  if (preview.refused) {
    return (
      <div className="library-refused" role="alert">
        {sentence(preview.refused)}
      </div>
    );
  }
  if (preview.unknown || !preview.objects?.length) {
    return <Translation>This can be installed. What it makes shows once it is running.</Translation>;
  }
  return (
    <div className="library-makes">
      {madeBy(preview.objects).map((g) => (
        <div key={g.component} className="library-makes-group">
          {g.component && <div className="library-makes-component">{g.component}</div>}
          {g.objects.map((o, i) => (
            <div key={`${o.kind}/${o.name}/${i}`} className="library-makes-object">
              <span>{o.kind}</span>
              <span>{o.name}</span>
            </div>
          ))}
        </div>
      ))}
    </div>
  );
};

// InstallTemplate is the form that makes an application from a template.
const InstallTemplate = (props: Props) => {
  const { name } = props.match.params;
  const project = props.currentProject?.resolved ? props.currentProject.current : '';
  const [read, setRead] = useState<{ detail?: AppTemplateDetail; failure?: Failure }>({});
  const [filled, setFilled] = useState<Filled>({ name, version: '', destinations: [], parameters: {} });
  const [checked, setChecked] = useState<{ of?: string; preview?: Preview }>({});
  const [refused, setRefused] = useState<Failure | undefined>();
  const [installing, setInstalling] = useState(false);
  const [submitted, setSubmitted] = useState(false);
  const [again, setAgain] = useState(0);
  const form = useRef<UISchema>(null);
  const latest = useMemo(() => latestByKey<Preview | undefined>(), []);
  const { detail, failure } = read;

  const change = (some: Partial<Filled>) => setFilled((f) => ({ ...f, ...some }));

  useEffect(() => {
    if (!project) {
      return undefined;
    }
    let live = true;
    getAppTemplate(project, name, filled.version || undefined).then(
      (res) => {
        if (live) {
          const d = wholeOf(res);
          setRead({ detail: d });
          setFilled((f) => ({
            ...f,
            version: d.version,
            ...(f.version ? {} : startingAt(d.places)),
            parameters: { ...defaultsOf(d.uiSchema), ...carriedOver(f.parameters, d.uiSchema) },
          }));
        }
      },
      (e) => live && setRead({ failure: failureOf(e) })
    );
    return () => {
      live = false;
    };
  }, [project, name, filled.version, again]);

  const wrongName = nameProblem(filled.name);
  const ready = !!detail && !wrongName && !unfilled(detail.uiSchema, filled.parameters);
  const asked = JSON.stringify(requestOf(filled));
  useEffect(() => {
    if (!ready) {
      return undefined;
    }
    const timer = setTimeout(() => {
      // Where the hub can't be asked first, installing says what is wrong.
      const answer = previewAppTemplate(project, name, JSON.parse(asked)).catch(() => undefined);
      latest('preview', answer, (preview) => setChecked({ of: asked, preview }));
    }, previewAfter);
    return () => clearTimeout(timer);
  }, [project, name, asked, ready, latest]);

  const send = async () => {
    setInstalling(true);
    setRefused(undefined);
    try {
      const made = await installAppTemplate(project, name, requestOf(filled));
      Message.success(<Translation>Installed</Translation>);
      const runsIn = Promise.resolve([{ targets: made.runsIn.map((cluster) => ({ cluster })) }]);
      await Promise.all(
        configsNamed(detail?.uiSchema, filled.parameters).map((config) =>
          sendConfig(runsIn, { name: config, project, namespace: made.configNamespace })
        )
      );
      await openInstalled(project, made);
    } catch (e) {
      setInstalling(false);
      setRefused(failureOf(e));
    }
  };
  const install = () => {
    // The form shows every error only once somebody has tried to install it.
    flushSync(() => setSubmitted(true));
    if (wrongName) {
      return;
    }
    if (!form.current) {
      send();
      return;
    }
    form.current.validate((error?: string) => !error && send());
  };

  if (projectView(props.currentProject) === 'pick') {
    return <Empty message={<Translation>Pick a project to see what it can install</Translation>} />;
  }
  if (failure) {
    return <Unread failure={failure} onRetry={() => setAgain((n) => n + 1)} />;
  }
  if (!detail) {
    return <Loading visible style={{ width: '100%', minHeight: 240 }} />;
  }
  const envs = detail.places.filter((p) => p.env);
  const destinations = detail.places.find((p) => !p.env)?.destinations || [];
  const about = aboutOf(detail.readme);
  const showName = wrongName && (submitted || filled.name !== name);
  return (
    <div className="library-install">
      <PageHeader
        breadcrumb={[
          { to: `/library?project=${encodeURIComponent(project)}`, title: <Translation>Library</Translation> },
          { title: titleOf(detail) },
        ]}
        title={
          <>
            <Translation>Install</Translation> {titleOf(detail)}
          </>
        }
        description={detail.description}
        actions={
          <>
            <Button onClick={() => locationService.push(`/library?project=${encodeURIComponent(project)}`)}>
              <Translation>Cancel</Translation>
            </Button>
            <Button type="primary" loading={installing} disabled={installing} onClick={install} data-action="install">
              <Translation>Install</Translation>
            </Button>
          </>
        }
      />
      {refused && (
        <div className="library-refused" role="alert">
          {sentence(refused.message) || <Translation>VelaUX couldn&apos;t be reached.</Translation>}
        </div>
      )}
      <section className="library-panel">
        <Form className="library-where" labelAlign="top">
          <Form.Item
            label={<Translation>Name</Translation>}
            required
            validateState={showName ? 'error' : undefined}
            help={showName ? i18n.t(wrongName) : undefined}
          >
            <Input
              value={filled.name}
              onChange={(v) => change({ name: v })}
              aria-label={i18n.t('Name').toString()}
              id="library-name"
            />
          </Form.Item>
          <Form.Item label={<Translation>Version</Translation>}>
            <Select
              value={filled.version}
              dataSource={detail.versions.map((v) => ({ label: v, value: v }))}
              onChange={(v: string) => change({ version: v })}
              locale={locale().Select}
              aria-label={i18n.t('Version').toString()}
            />
          </Form.Item>
          {envs.length > 0 && (
            <Form.Item label={<Translation>Environment</Translation>}>
              <Select
                value={filled.env}
                dataSource={envs.map((p) => ({ label: placeLabel(p), value: p.env }))}
                onChange={(v: string) => change({ env: v })}
                locale={locale().Select}
                aria-label={i18n.t('Environment').toString()}
              />
            </Form.Item>
          )}
          {destinations.length > 0 && (
            <Form.Item label={<Translation>Goes To</Translation>}>
              <Select
                mode="multiple"
                value={filled.destinations}
                dataSource={destinations.map((d) => ({ label: destinationLabel(d), value: d.name }))}
                onChange={(v: string[]) => change({ destinations: v || [] })}
                placeholder={i18n.t("The project's own namespace on the hub").toString()}
                locale={locale().Select}
                aria-label={i18n.t('Goes To').toString()}
              />
            </Form.Item>
          )}
        </Form>
      </section>
      {!!detail.uiSchema?.length && (
        <section className="library-panel">
          <h2>
            <Translation>Settings</Translation>
          </h2>
          <UISchema
            key={detail.version}
            ref={form}
            mode="new"
            project={project}
            submitted={submitted}
            uiSchema={detail.uiSchema}
            value={filled.parameters}
            onChange={(v: any) => change({ parameters: v || {} })}
          />
        </section>
      )}
      <section className="library-panel">
        <h2>
          <Translation>What It Makes</Translation>
        </h2>
        <Makes preview={checked.of === asked ? checked.preview : undefined} waiting={checked.of !== asked} ready={ready} />
      </section>
      {about && (
        <section className="library-panel">
          <h2>
            <Translation>About</Translation>
          </h2>
          <ReactMarkdown className="markdown-body" remarkPlugins={[remarkGfm]}>
            {about}
          </ReactMarkdown>
        </section>
      )}
    </div>
  );
};

export default connect((store: any) => ({ currentProject: store.currentProject }))(InstallTemplate);
