import { Button, Dialog, Form, Input, Message, Select } from '@alifd/next';
import React, { useEffect, useState } from 'react';

import { getEnvs } from '../../../api/env';
import { createTarget, updateTarget } from '../../../api/target';
import { Translation } from '../../../components/Translation';
import i18n from '../../../i18n';
import type { Cluster, Env, LoginUserInfo, Target } from '@velaux/data';
import { checkName } from '../../../utils/common';
import { locale } from '../../../utils/locale';

const t = (s: string) => i18n.t(s).toString();

type Props = {
  target?: Target;
  clusterList: Cluster[];
  userInfo?: LoginUserInfo;
  onOK: () => void;
  onClose: () => void;
};

/** TenantTargetDialog names an env and some of its clusters for topologies to use. */
const TenantTargetDialog = ({ target, clusterList, userInfo, onOK, onClose }: Props) => {
  const [name, setName] = useState(target?.name || '');
  const [alias, setAlias] = useState(target?.alias || '');
  const [description, setDescription] = useState(target?.description || '');
  const [project, setProject] = useState(target?.project?.name || '');
  const [environment, setEnvironment] = useState(target?.environment || '');
  const [clusters, setClusters] = useState<string[]>([]);
  const [envs, setEnvs] = useState<Env[]>([]);
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    if (project) {
      getEnvs({ project, page: 0, pageSize: 0 } as any).then((r: any) => setEnvs(r?.envs || []));
    }
  }, [project]);
  const has = envs.find((e) => e.name === environment)?.clusters || [];
  const label = (c: string) => clusterList.find((x) => x.name === c)?.alias || c;
  const valid = target || (checkName.test(name) && !!environment);

  const save = () => {
    setSaving(true);
    const p = { name, alias, description, project: project as any };
    (target
      ? updateTarget({ ...p, cluster: target.cluster, variable: target.variable })
      : createTarget({ ...p, environment, clusters })
    )
      .then((r: any) => {
        if (r) {
          Message.success(target ? t('Target updated successfully') : t('Target created successfully'));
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
      title={target ? t('Edit Target') : t('New Target')}
      locale={locale().Dialog}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose} style={{ marginRight: 8 }}>
            <Translation>Cancel</Translation>
          </Button>
          <Button type="primary" disabled={!valid} loading={saving} onClick={save}>
            {target ? <Translation>Update</Translation> : <Translation>Create</Translation>}
          </Button>
        </>
      }
    >
      <Form labelAlign="top">
        <Form.Item label={<Translation>Project</Translation>} required>
          <Select
            showSearch
            style={{ width: '100%' }}
            disabled={!!target}
            value={project || undefined}
            placeholder={t('Please select')}
            dataSource={(userInfo?.projects || []).map((p) => ({
              value: p.name,
              label: p.alias ? `${p.alias} (${p.name})` : p.name,
            }))}
            onChange={(v: string) => {
              setProject(v);
              setEnvironment('');
              setClusters([]);
            }}
          />
        </Form.Item>
        <Form.Item
          label={<Translation>Name</Translation>}
          required
          validateState={name && !target && !checkName.test(name) ? 'error' : undefined}
          help={name && !target && !checkName.test(name) ? t('Lower case letters, numbers and hyphens') : undefined}
        >
          <Input disabled={!!target} value={name} placeholder="eu-prod" onChange={(v: string) => setName(v)} />
        </Form.Item>
        <Form.Item label={<Translation>Environment</Translation>} required>
          <Select
            style={{ width: '100%' }}
            disabled={!!target || !project}
            value={environment || undefined}
            placeholder={project ? t('Please select') : t('Choose a project first')}
            dataSource={envs.map((e) => ({ value: e.name, label: e.alias || e.name }))}
            onChange={(v: string) => {
              setEnvironment(v);
              setClusters([]);
            }}
          />
        </Form.Item>
        <Form.Item label={<Translation>Clusters</Translation>}>
          <Select
            mode="multiple"
            style={{ width: '100%' }}
            disabled={!!target || !environment}
            value={target?.cluster?.clusterName ? [target.cluster.clusterName] : clusters}
            placeholder={t('Every cluster of the environment')}
            dataSource={(target?.cluster?.clusterName ? [target.cluster.clusterName] : has).map((c) => ({
              value: c,
              label: label(c),
            }))}
            locale={locale().Select}
            onChange={(v: string[]) => setClusters(v)}
          />
        </Form.Item>
        <Form.Item label={<Translation>Alias</Translation>}>
          <Input value={alias} maxLength={64} onChange={(v: string) => setAlias(v)} />
        </Form.Item>
        <Form.Item label={<Translation>Description</Translation>}>
          <Input value={description} maxLength={256} onChange={(v: string) => setDescription(v)} />
        </Form.Item>
      </Form>
    </Dialog>
  );
};

export default TenantTargetDialog;
