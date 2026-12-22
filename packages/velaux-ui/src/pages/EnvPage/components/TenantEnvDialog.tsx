import { Button, Dialog, Form, Input, Loading, Message, Select } from '@alifd/next';
import React, { useEffect, useState } from 'react';

import { createEnv, updateEnv } from '../../../api/env';
import { getProjectClusters } from '../../../api/project';
import type { TenantCluster } from '../../../api/tenantSettings';
import { clusterName } from '../../../components/TenantDestinations';
import { Translation } from '../../../components/Translation';
import i18n from '../../../i18n';
import type { Env, LoginUserInfo } from '@velaux/data';
import { checkName } from '../../../utils/common';
import { locale } from '../../../utils/locale';
import { checkPermission } from '../../../utils/permission';

const t = (s: string) => i18n.t(s).toString();

type Props = { env?: Env; project?: string; userInfo?: LoginUserInfo; onOK: () => void; onClose: () => void };

/** TenantEnvDialog makes or edits an env of a project on a Tenant: a name and the clusters it deploys to. */
const TenantEnvDialog = ({ env, userInfo, onOK, onClose, ...props }: Props) => {
  const [name, setName] = useState(env?.name || '');
  const [alias, setAlias] = useState(env?.alias || '');
  const [description, setDescription] = useState(env?.description || '');
  const [project, setProject] = useState(env?.project?.name || props.project || '');
  const [clusters, setClusters] = useState<string[]>(env?.clusters || []);
  const [namespace, setNamespace] = useState('');
  const [offered, setOffered] = useState<TenantCluster[]>();
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    setOffered(undefined);
    if (project) {
      getProjectClusters({ projectName: project }).then((r) => setOffered(r?.clusters || []));
    }
  }, [project]);

  const projects = (userInfo?.projects || []).filter((p) =>
    checkPermission({ resource: `project:${p.name}/environment:*`, action: 'create' }, p.name, userInfo)
  );
  const mayAdopt = !env && checkPermission({ resource: 'project:*', action: 'create' }, '', userInfo);
  const valid = !!project && (env || checkName.test(name)) && (env?.fixed || clusters.length > 0);
  const options = (offered || []).map((c) => ({ value: c.name, label: clusterName(c) }));
  // One it already deploys to stays listed when the Tenant is no longer allowed it.
  clusters.filter((c) => !options.some((o) => o.value === c)).forEach((c) => options.push({ value: c, label: c }));

  const save = () => {
    setSaving(true);
    const p = { name, alias, description, project, clusters: env?.fixed ? undefined : clusters };
    (env ? updateEnv(p) : createEnv({ ...p, namespace: namespace || undefined }))
      .then((r: any) => {
        if (r) {
          Message.success(env ? t('Environment updated successfully') : t('Environment created successfully'));
          onOK();
          onClose();
        }
      })
      .finally(() => setSaving(false));
  };
  return (
    <Dialog
      v2
      visible
      width={560}
      title={env ? t('Edit Environment') : t('New Environment')}
      locale={locale().Dialog}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose} style={{ marginRight: 8 }}>
            <Translation>Cancel</Translation>
          </Button>
          <Button type="primary" disabled={!valid} loading={saving} onClick={save}>
            {env ? <Translation>Update</Translation> : <Translation>Create</Translation>}
          </Button>
        </>
      }
    >
      <Form labelAlign="top">
        <Form.Item label={<Translation>Project</Translation>} required>
          <Select
            showSearch
            style={{ width: '100%' }}
            disabled={!!env}
            value={project || undefined}
            placeholder={t('Please select')}
            dataSource={
              env
                ? [{ value: project, label: env.project.alias || project }]
                : projects.map((p) => ({ value: p.name, label: p.alias ? `${p.alias} (${p.name})` : p.name }))
            }
            onChange={(v: string) => {
              setProject(v);
              setClusters([]);
            }}
          />
        </Form.Item>
        <Form.Item
          label={<Translation>Name</Translation>}
          required
          validateState={name && !env && !checkName.test(name) ? 'error' : undefined}
          help={name && !env && !checkName.test(name) ? t('Lower case letters, numbers and hyphens') : undefined}
        >
          <Input disabled={!!env} value={name} placeholder="prod" onChange={(v: string) => setName(v)} />
        </Form.Item>
        <Form.Item label={<Translation>Clusters</Translation>} required>
          <Loading visible={!!project && !offered} style={{ width: '100%' }}>
            <Select
              mode="multiple"
              style={{ width: '100%' }}
              disabled={!project || env?.fixed}
              value={clusters}
              placeholder={project ? t('Please select') : t('Choose a project first')}
              dataSource={options}
              locale={locale().Select}
              onChange={(v: string[]) => setClusters(v)}
            />
          </Loading>
          {env?.fixed && <div className="env-hint">{t('Set by hub admins')}</div>}
        </Form.Item>
        <Form.Item label={<Translation>Alias</Translation>}>
          <Input value={alias} maxLength={64} onChange={(v: string) => setAlias(v)} />
        </Form.Item>
        <Form.Item label={<Translation>Description</Translation>}>
          <Input value={description} maxLength={256} onChange={(v: string) => setDescription(v)} />
        </Form.Item>
        {mayAdopt && (
          <Form.Item label={<Translation>Use an existing namespace</Translation>} help={t('Needs a hub admin')}>
            <Input value={namespace} placeholder={t('None')} onChange={(v: string) => setNamespace(v)} />
          </Form.Item>
        )}
      </Form>
    </Dialog>
  );
};

export default TenantEnvDialog;
