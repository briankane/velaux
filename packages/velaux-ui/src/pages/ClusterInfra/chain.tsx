import { Button, Checkbox, Dialog, Message, Select } from '@alifd/next';
import { connect } from 'dva';
import { routerRedux } from 'dva/router';
import React, { useEffect, useState } from 'react';
import type { Dispatch } from 'redux';

import type { WorkflowStep } from '@velaux/data';
import { listClusterBlueprints, listStrategies, startRollout } from '../../api/clusterInfra';
import { Translation } from '../../components/Translation';
import { locale } from '../../utils/locale';
import { chainOf, rolloutLink } from './model';
import { t, unread } from './shared';
import type { Blueprint, RolloutDraft, Strategy } from './types';

type Choice = { revision?: string; strategy?: string };

const Chain = (props: { onClose: () => void; dispatch?: Dispatch<any> }) => {
  const [blueprints, setBlueprints] = useState<Blueprint[]>([]);
  const [strategies, setStrategies] = useState<Strategy[]>([]);
  const [picked, setPicked] = useState<Record<string, Choice>>({});
  const [starting, setStarting] = useState(false);
  useEffect(() => {
    listClusterBlueprints()
      .then((r) => setBlueprints((r?.blueprints || []).filter((b) => b.revisions.length)))
      .catch(unread);
    listStrategies()
      .then((r) => setStrategies(r?.strategies || []))
      .catch(unread);
  }, []);
  const steps: WorkflowStep[] = chainOf(
    blueprints.filter((b) => picked[b.metadata.name]).map((b) => ({ b, ...picked[b.metadata.name] }))
  );
  const set = (name: string, choice?: Choice) => {
    const next = { ...picked };
    delete next[name];
    setPicked(choice ? { ...next, [name]: choice } : next);
  };
  const go = (to: any) => {
    props.onClose();
    props.dispatch?.(routerRedux.push(to));
  };
  const start = () => {
    setStarting(true);
    startRollout({ steps })
      .then((r: any) => go(rolloutLink(r.name)))
      .catch((e: any) => {
        setStarting(false);
        Message.error(e?.Message || t('The hub refused the rollout'));
      });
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
      okProps={{ children: t('Start Rollout'), loading: starting, disabled: !steps.length }}
    >
      <div className="row-list ci-chain">
        <div className="row-list-head">
          {['', 'Blueprint', 'Version', 'Strategy'].map((h) => (
            <span key={h}>{h && <Translation>{h}</Translation>}</span>
          ))}
        </div>
        {blueprints.map((b) => {
          const name = b.metadata.name;
          const at = picked[name];
          return (
            <div className="row-list-row" key={name} data-pick={name}>
              <div className="row-list-main">
                <Checkbox
                  checked={!!at}
                  aria-label={name}
                  onChange={(v: boolean) => set(name, v ? { revision: b.latest } : undefined)}
                />
                <strong>{name}</strong>
                <Select
                  value={at?.revision || b.latest}
                  disabled={!at}
                  dataSource={b.revisions.map((r) => ({ value: r.name, label: r.version }))}
                  onChange={(v: string) => set(name, { ...at, revision: v })}
                  aria-label={`${name} version`}
                />
                <Select
                  value={at?.strategy || ''}
                  disabled={!at}
                  dataSource={[
                    { value: '', label: t('All at Once') },
                    ...strategies.map((s) => ({ value: s.metadata.name, label: s.metadata.name })),
                  ]}
                  onChange={(v: string) => set(name, { ...at, strategy: v || undefined })}
                  aria-label={`${name} strategy`}
                />
              </div>
            </div>
          );
        })}
      </div>
      {steps.length > 0 && (
        <div className="op-notice tone-progressing ci-order">
          <span className="ci-sequence">
            {steps.map((s) => (
              <span className="ci-tag" key={s.name}>
                {s.name}
              </span>
            ))}
          </span>
          {steps.length > 1 && (
            <Translation>
              Each starts once the one before it is done. The order comes from what each blueprint requires.
            </Translation>
          )}
          <Button
            text
            type="primary"
            onClick={() => go({ pathname: '/cluster-rollouts/new', state: { steps } as RolloutDraft })}
          >
            <Translation>Edit Steps</Translation>
          </Button>
        </div>
      )}
    </Dialog>
  );
};

const Connected = connect()(Chain) as unknown as (props: { onClose: () => void }) => JSX.Element;

// NewRollout starts a rollout of one or more blueprints, in the order they require each other.
export const NewRollout = () => {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button type="primary" onClick={() => setOpen(true)}>
        <Translation>New Rollout</Translation>
      </Button>
      {open && <Connected onClose={() => setOpen(false)} />}
    </>
  );
};
