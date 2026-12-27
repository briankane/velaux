import { Button, Checkbox, Dialog, Form, Message, Select } from '@alifd/next';
import { connect } from 'dva';
import { routerRedux } from 'dva/router';
import React, { useEffect, useState } from 'react';
import type { Dispatch } from 'redux';

import { getStrategySteps, listClusterBlueprints, listStrategies, startRollout } from '../../api/clusterInfra';
import Permission from '../../components/Permission';
import { Translation } from '../../components/Translation';
import { locale } from '../../utils/locale';
import { chainOf, lostBy, namespaceOf, refusedFor, rolloutLink, targeting, versionOf } from './model';
import { t, unread } from './shared';
import { Preview, usePreview } from './preview';
import { Breaks, losesAny } from './start';
import type { Blueprint, RolloutDraft, Strategy } from './types';

const keyOf = (x: Blueprint | Strategy) => `${namespaceOf(x.metadata)}/${x.metadata.name}`;

const Choose = (props: { onClose: () => void; dispatch?: Dispatch<any> }) => {
  const [blueprints, setBlueprints] = useState<Blueprint[]>([]);
  const [strategies, setStrategies] = useState<Strategy[]>([]);
  const [strategy, setStrategy] = useState('');
  // versions is the version chosen for each blueprint that is picked.
  const [versions, setVersions] = useState<Record<string, string | undefined>>({});
  const [starting, setStarting] = useState(false);
  const [anyway, setAnyway] = useState(false);
  const [refused, setRefused] = useState<string>();
  useEffect(() => {
    listClusterBlueprints()
      .then((r) => setBlueprints((r?.blueprints || []).filter((b) => b.revisions.length)))
      .catch(unread);
    listStrategies()
      .then((r) => setStrategies(r?.strategies || []))
      .catch(unread);
  }, []);
  const plan = strategies.find((s) => keyOf(s) === strategy);
  const picked = blueprints
    .filter((b) => keyOf(b) in versions)
    .map((b) => ({ b, revision: versions[keyOf(b)] || b.latest }));
  // A rollout, its strategy and its blueprints are all in one namespace.
  const first = plan || picked[0]?.b;
  const elsewhere = (b: Blueprint) => !!first && namespaceOf(b.metadata) !== namespaceOf(first.metadata);
  const targets = picked.map(({ b, revision }) => ({ name: b.metadata.name, revision }));
  const preview = usePreview(first && namespaceOf(first.metadata), targets);
  const chain = !plan && picked.length > 1 ? chainOf(picked) : undefined;
  const breaks = lostBy(preview, picked);
  const breaking = breaks.length > 0 || losesAny(preview) || !!refused;
  const held = !picked.length || (breaking && !anyway);
  const pick = (b: Blueprint, revision?: string) => {
    const next = { ...versions };
    delete next[keyOf(b)];
    setVersions(revision ? { ...next, [keyOf(b)]: revision } : next);
    setAnyway(false);
    setRefused(undefined);
  };
  const choose = (key: string) => {
    const to = strategies.find((s) => keyOf(s) === key);
    setStrategy(key);
    if (to && first && namespaceOf(to.metadata) !== namespaceOf(first.metadata)) {
      setVersions({});
    }
  };
  const go = (to: any) => {
    props.onClose();
    props.dispatch?.(routerRedux.push(to));
  };
  const request = {
    namespace: first && namespaceOf(first.metadata),
    strategy: plan?.metadata.name,
    breakRequirements: (breaking && anyway) || undefined,
  };
  const start = () => {
    setStarting(true);
    startRollout({ ...request, ...targeting(targets), steps: chain })
      .then((made) => go(rolloutLink(made.name, made.namespace)))
      .catch((e: any) => {
        setStarting(false);
        setRefused(refusedFor(e));
        return refusedFor(e) || Message.error(e?.Message || t('Could not start the rollout'));
      });
  };
  const editSteps = async () => {
    const copied = plan && (await getStrategySteps(namespaceOf(plan.metadata), plan.metadata.name));
    const draft: RolloutDraft = { ...request, targets, steps: copied?.steps || chain || [] };
    go({ pathname: '/cluster-rollouts/new', state: draft });
  };
  return (
    <Dialog
      v2
      visible
      width={720}
      title={t('New Rollout')}
      locale={locale().Dialog}
      onClose={props.onClose}
      onCancel={props.onClose}
      onOk={start}
      okProps={{ children: t('Start Rollout'), loading: starting, disabled: held }}
    >
      <Form labelAlign="top" className="ci-dialog">
        <Form.Item label={t('Strategy')}>
          <Select
            value={strategy}
            style={{ width: '100%' }}
            dataSource={[
              { value: '', label: t('No Strategy') },
              ...strategies.map((s) => ({ value: keyOf(s), label: s.metadata.name })),
            ]}
            onChange={choose}
            aria-label="Strategy"
          />
          <div className="op-help">
            {plan
              ? plan.description
              : t(picked.length > 1 ? 'Rolls out required blueprints first' : 'All at once, with rollback on failure')}
          </div>
          {!!(plan?.steps || chain) && (
            <span className="ci-sequence">
              {(plan?.steps || chain)!.map((s) => (
                <span className="ci-tag" key={s.name}>
                  {s.alias || s.name}
                </span>
              ))}
            </span>
          )}
        </Form.Item>
        <Form.Item label={t('Blueprints')}>
          <div className="row-list ci-chain">
            <div className="row-list-head">
              {['', 'Blueprint', 'Version', 'Clusters'].map((h) => (
                <span key={h}>{h && <Translation>{h}</Translation>}</span>
              ))}
            </div>
            {blueprints.map((b) => {
              const key = keyOf(b);
              return (
                <div className="row-list-row" key={key} data-pick={b.metadata.name}>
                  <div className="row-list-main">
                    <Checkbox
                      checked={key in versions}
                      disabled={elsewhere(b)}
                      aria-label={b.metadata.name}
                      onChange={(v: boolean) => pick(b, v ? b.latest : undefined)}
                    />
                    <strong>{b.metadata.name}</strong>
                    <Select
                      value={versions[key] || b.latest}
                      disabled={!(key in versions)}
                      dataSource={b.revisions.map((r) => ({
                        value: r.name,
                        label: r.name === b.latest ? `${versionOf(r.name)} (${t('Latest')})` : versionOf(r.name),
                      }))}
                      onChange={(v: string) => pick(b, v)}
                      aria-label={`${b.metadata.name} version`}
                    />
                    <span className="row-list-muted">{b.clusters.length || '-'}</span>
                  </div>
                </div>
              );
            })}
          </div>
        </Form.Item>
        <Button text type="primary" disabled={held} onClick={() => editSteps().catch(unread)}>
          <Translation>Edit Steps</Translation>
        </Button>
      </Form>
      {!!targets.length && <Preview of={preview} namespace={first && namespaceOf(first.metadata)} />}
      <Breaks breaks={breaks} preview={preview} refused={refused} anyway={anyway} onChange={setAnyway} />
    </Dialog>
  );
};

const Connected = connect()(Choose) as unknown as (props: { onClose: () => void }) => JSX.Element;

// NewRollout starts a rollout: how it goes, then the blueprints it is for, one or several, and the version of each.
export const NewRollout = () => {
  const [open, setOpen] = useState(false);
  return (
    <Permission request={{ resource: 'cluster:*', action: 'update' }} project="">
      <Button type="primary" onClick={() => setOpen(true)}>
        <Translation>New Rollout</Translation>
      </Button>
      {open && <Connected onClose={() => setOpen(false)} />}
    </Permission>
  );
};
