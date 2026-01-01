import { Button, Checkbox, Dialog, Form, Message, Select } from '@alifd/next';
import { connect } from 'dva';
import { routerRedux } from 'dva/router';
import React, { useEffect, useRef, useState } from 'react';

import { getStrategySteps, listStrategies, startRollout } from '../../api/clusterInfra';
import { Translation } from '../../components/Translation';
import { locale } from '../../utils/locale';
import { lostBy, namespaceOf, refusedFor, rolloutLink, versionOf } from './model';
import { t, unread } from './shared';
import { PlaneMoves } from './planes';
import { countOf } from './data';
import { Preview, usePreview } from './preview';
import type { Blueprint, RolloutDraft, Strategy } from './types';

// losesAny is whether a rollout takes planes away from applications that need them.
export const losesAny = (preview: ReturnType<typeof usePreview>) =>
  !!preview?.losses?.length || !!preview?.hiddenLosses;

// Breaks says which clusters would lose what they require, and which applications a plane they need, and asks to go on all
// the same. refused is what KubeVela said of them, where it would not start the rollout.
export const Breaks = (props: {
  breaks?: ReturnType<typeof lostBy>;
  preview?: ReturnType<typeof usePreview>;
  refused?: string;
  anyway: boolean;
  onChange: (anyway: boolean) => void;
}) => {
  const { breaks = [], refused } = props;
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (refused) {
      box.current?.scrollIntoView({ block: 'nearest' });
    }
  }, [refused]);
  return breaks.length || losesAny(props.preview) || refused ? (
    <div className="op-notice tone-failed ci-breaks" ref={box}>
      {refused && (
        <>
          <strong>
            <Translation>KubeVela refused this rollout</Translation>
          </strong>
          <p>{refused[0].toUpperCase() + refused.slice(1)}</p>
        </>
      )}
      {!!breaks.length && (
        <>
          <strong>
            <Translation>Other clusters require the current version</Translation>
          </strong>
          <ul>
            {breaks.map((x) => (
              <li key={`${x.cluster}/${x.of}/${x.version}`}>
                {x.kind === 'ClusterPool' && `${t('Pool')} `}
                <strong>{x.cluster}</strong> {x.blueprint && `(${x.blueprint}) `}
                <Translation>needs</Translation> {x.of} {x.version}
              </li>
            ))}
          </ul>
        </>
      )}
      {losesAny(props.preview) && (
        <>
          <strong>
            <Translation>Applications need planes this version removes</Translation>
          </strong>
          <ul>
            {(props.preview?.losses || []).map((x) => (
              <li key={`${x.name}/${x.env}`} data-loses={x.name}>
                <strong>{x.alias || x.name}</strong> {x.env && `(${x.env}) `}
                <Translation>needs</Translation> {x.planes.join(', ')} <Translation>on</Translation>{' '}
                {x.clusters.join(', ')}
              </li>
            ))}
            {!!props.preview?.hiddenLosses && (
              <li>
                {t('Applications outside your projects')}: {props.preview.hiddenLosses}
              </li>
            )}
          </ul>
        </>
      )}
      <Checkbox checked={props.anyway} onChange={props.onChange}>
        <Translation>Roll out anyway</Translation>
      </Checkbox>
    </div>
  ) : null;
};

const Start = (props: { b: Blueprint; onClose: () => void; dispatch?: (a: any) => void }) => {
  const { b, onClose, dispatch } = props;
  const [revision, setRevision] = useState(b.latest);
  const [strategies, setStrategies] = useState<Strategy[]>([]);
  const [strategy, setStrategy] = useState('');
  const [starting, setStarting] = useState(false);
  const [anyway, setAnyway] = useState(false);
  const [refused, setRefused] = useState<string>();
  useEffect(() => {
    listStrategies()
      .then((r) => setStrategies(r?.strategies || []))
      .catch(unread);
  }, []);
  const moved = b.clusters.filter((c) => !c.pinned && c.revision !== revision);
  const preview = usePreview(namespaceOf(b.metadata), revision ? [{ name: b.metadata.name, revision }] : []);
  const breaks = lostBy(preview, [{ b, revision }]);
  const breaking = breaks.length > 0 || losesAny(preview) || !!refused;
  const held = breaking && !anyway;
  // Until it is known what would happen, or where that can't be read, those on another version are there to be moved.
  const none = preview?.changes ? !countOf(preview.changes, 'replaced', 'updated', 'waiting') : !moved.length;
  // A rollout goes by a strategy of its own namespace.
  const near = strategies.filter((s) => namespaceOf(s.metadata) === namespaceOf(b.metadata));
  const plan = near.find((s) => s.metadata.name === strategy);
  const start = () => {
    setStarting(true);
    startRollout({
      targetBlueprint: { name: b.metadata.name, revision },
      namespace: b.metadata.namespace,
      strategy: strategy || undefined,
      breakRequirements: (breaking && anyway) || undefined,
    })
      .then((made) => {
        onClose();
        dispatch?.(routerRedux.push(rolloutLink(made.name, made.namespace)));
      })
      .catch((e: any) => {
        setStarting(false);
        setRefused(refusedFor(e));
        return refusedFor(e) || Message.error(e?.Message || t('Could not start the rollout'));
      });
  };
  const editSteps = async () => {
    const copied = plan && (await getStrategySteps(namespaceOf(plan.metadata), plan.metadata.name));
    const draft: RolloutDraft = {
      targets: [{ name: b.metadata.name, revision }],
      namespace: b.metadata.namespace,
      strategy: strategy || undefined,
      breakRequirements: (breaking && anyway) || undefined,
      steps: copied?.steps || [],
    };
    onClose();
    dispatch?.(routerRedux.push({ pathname: '/cluster-rollouts/new', state: draft }));
  };
  return (
    <Dialog
      v2
      visible
      width={720}
      title={`${t('Roll Out')} ${b.metadata.name}`}
      locale={locale().Dialog}
      onClose={onClose}
      onCancel={onClose}
      onOk={start}
      okProps={{
        children: t('Start Rollout'),
        loading: starting,
        disabled: none || held,
      }}
    >
      <Form labelAlign="top" className="ci-dialog">
        <Form.Item label={t('Version')}>
          <Select
            value={revision}
            style={{ width: '100%' }}
            dataSource={b.revisions.map((r) => ({
              value: r.name,
              label: r.name === b.latest ? `${versionOf(r.name)} (${t('Latest')})` : versionOf(r.name),
            }))}
            onChange={(v: string) => {
              setRevision(v);
              setAnyway(false);
              setRefused(undefined);
            }}
          />
        </Form.Item>
        <Form.Item label={t('Strategy')}>
          <Select
            value={strategy}
            style={{ width: '100%' }}
            dataSource={[
              { value: '', label: t('All at Once') },
              ...near.map((s) => ({ value: s.metadata.name, label: s.metadata.name })),
            ]}
            onChange={(v: string) => setStrategy(v)}
            aria-label="Strategy"
          />
          <Button
            text
            type="primary"
            className="ci-edit-steps"
            disabled={none || held}
            onClick={() => editSteps().catch(unread)}
          >
            <Translation>Edit Steps</Translation>
          </Button>
          <div className="op-help">{plan ? plan.description : t('All at once, with rollback on failure')}</div>
        </Form.Item>
      </Form>
      {plan && (
        <ol className="op-plan">
          {plan.steps.map((s) => (
            <li key={s.name}>{s.alias || s.name}</li>
          ))}
        </ol>
      )}
      <Preview of={preview} namespace={b.metadata.namespace} />
      <PlaneMoves b={b} from={moved.map((c) => c.revision)} to={revision} />
      <Breaks breaks={breaks} preview={preview} refused={refused} anyway={anyway} onChange={setAnyway} />
    </Dialog>
  );
};

// StartRollout moves a blueprint's clusters to one of its versions.
export const StartRollout = connect()(Start) as unknown as (props: {
  b: Blueprint;
  onClose: () => void;
}) => JSX.Element;
