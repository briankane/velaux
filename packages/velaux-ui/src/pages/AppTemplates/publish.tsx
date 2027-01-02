import { Dialog, Form, Message, Select } from '@alifd/next';
import React, { useEffect, useState } from 'react';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';

import type { PublishCheck, RegistryTemplate } from '../../api/appTemplate';
import { checkTemplate, publishTemplate } from '../../api/appTemplate';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { locale } from '../../utils/locale';
import type { Failure } from '../../utils/polling';
import { failureOf } from '../../utils/polling';
import { aboutOf, sentence } from '../Library/library';
import { Definitions } from './parts';

type Props = {
  registry: string;
  template: RegistryTemplate;
  onClose: () => void;
  onPublished: (made: { version: string; pending?: boolean }) => void;
};

// PublishDialog shows what a version uses and what stands in its way, then publishes it.
export const PublishDialog = (props: Props) => {
  const { registry, template } = props;
  const [version, setVersion] = useState(template.newest);
  const [checked, setChecked] = useState<{ of?: string; check?: PublishCheck; failure?: Failure }>({});
  const [refused, setRefused] = useState<Failure>();
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    let live = true;
    setRefused(undefined);
    checkTemplate({ registry, name: template.name, version }).then(
      (check) => live && setChecked({ of: version, check }),
      (e) => live && setChecked({ of: version, failure: failureOf(e) })
    );
    return () => {
      live = false;
    };
  }, [registry, template.name, version]);

  const { check, failure } = checked.of === version ? checked : ({} as typeof checked);
  const problems = check?.problems || [];
  const about = aboutOf(check?.readme);
  const publish = () => {
    setSaving(true);
    setRefused(undefined);
    publishTemplate({ registry, name: template.name, version }).then(props.onPublished, (e) => {
      setSaving(false);
      setRefused(failureOf(e));
    });
  };
  const wrong = failure || refused;
  return (
    <Dialog
      v2
      visible
      width={640}
      title={i18n.t('Publish {{template}}', { template: check?.title || template.name }).toString()}
      locale={{ ...locale().Dialog, ok: i18n.t('Publish').toString() }}
      onClose={props.onClose}
      onCancel={props.onClose}
      okProps={{ disabled: !check || check.published || problems.length > 0 || saving, loading: saving }}
      onOk={publish}
      className="app-templates-dialog"
    >
      <Form labelAlign="top">
        <Form.Item label={<Translation>Version</Translation>}>
          <Select
            value={version}
            dataSource={template.versions.map((v) => ({
              value: v,
              label: template.published.includes(v) ? `${v} (${i18n.t('On This Hub')})` : v,
            }))}
            onChange={(v: string) => setVersion(v)}
            disabled={saving}
            locale={locale().Select}
            aria-label={i18n.t('Version').toString()}
            style={{ width: '100%' }}
          />
        </Form.Item>
      </Form>
      {!check && !failure && (
        <p role="status">
          <Translation>Checking…</Translation>
        </p>
      )}
      {check?.description && <p className="app-templates-description">{check.description}</p>}
      {check?.published && (
        <Message type="success">
          <Translation>This version is on this hub already.</Translation>
        </Message>
      )}
      {problems.length > 0 && (
        <div className="library-refused" role="alert">
          <strong>
            <Translation>This version cannot be published here yet</Translation>
          </strong>
          <ul>
            {problems.map((p) => (
              <li key={p}>{sentence(p)}</li>
            ))}
          </ul>
        </div>
      )}
      {wrong && (
        <div className="library-refused" role="alert">
          {sentence(wrong.message) || <Translation>VelaUX couldn&apos;t be reached.</Translation>}
        </div>
      )}
      {!!check?.definitions?.length && (
        <>
          <h3>
            <Translation>Definitions It Uses</Translation>
          </h3>
          <p className="app-templates-hint">
            <Translation>Whoever can install the template uses these through it, with no grant on them.</Translation>
          </p>
          <Definitions definitions={check.definitions} />
        </>
      )}
      {about && (
        <>
          <h3>
            <Translation>About</Translation>
          </h3>
          <div className="app-templates-readme">
            <ReactMarkdown className="markdown-body" remarkPlugins={[remarkGfm]}>
              {about}
            </ReactMarkdown>
          </div>
        </>
      )}
    </Dialog>
  );
};
