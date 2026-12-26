import { Checkbox, Dialog, Form, Radio, Select } from '@alifd/next';
import React, { useEffect, useState } from 'react';

import { checkRestart } from '../../api/operation';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import type { Failure } from '../../utils/polling';
import { failureOf } from '../../utils/polling';
import { locale } from '../../utils/locale';
import type { Choice } from './restarts';
import {
  clusterChoices,
  failedChildren,
  firstChoice,
  needsApproval,
  obstaclesOf,
  partsOf,
  requestOf,
  sentence,
  stepsToRestart,
} from './restarts';
import { Refused } from './state';
import type { ActionRequest, Operation, RestartCheck } from './types';

const Listed = ({ items }: { items: string[] }) => (
  <ul>
    {items.map((i) => (
      <li key={i}>{i}</li>
    ))}
  </ul>
);

// Verdict is what KubeVela says to the restart that is picked: why it can't be done, or what has to be agreed to first.
export const Verdict = (props: {
  op: Operation;
  check: RestartCheck;
  sure: boolean;
  onSure: (sure: boolean) => void;
}) => {
  const { op, check } = props;
  const found = obstaclesOf(op, check.causes);
  if (check.refused) {
    return (
      <div className="op-notice tone-suspended">
        {found?.alone.length ? (
          <>
            <Translation>This step can&apos;t run alone:</Translation>
            <Listed items={found.alone} />
            <Translation>Restart from it instead.</Translation>
          </>
        ) : (
          sentence(check.refused)
        )}
      </div>
    );
  }
  if (!check.needsForce) {
    return null;
  }
  return (
    <div className="op-notice tone-failed">
      {!found && <div>{sentence(check.reason || '')}</div>}
      {!!found?.done.length && (
        <div>
          {op.spec.clusters.length > 1 ? (
            <>
              <Translation>It has already succeeded in</Translation> {found.done.join(', ')}.
            </>
          ) : (
            <Translation>It has already succeeded.</Translation>
          )}
        </div>
      )}
      {!!found?.unsafe.length && (
        <>
          <Translation>These steps would run again, and are not marked safe to run twice:</Translation>
          <Listed items={found.unsafe} />
        </>
      )}
      <Checkbox checked={props.sure} onChange={(v: boolean) => props.onSure(v)}>
        <Translation>Run Again Anyway</Translation>
      </Checkbox>
    </div>
  );
};

// mayGo is whether the restart that is picked can be asked for.
export const mayGo = (check: RestartCheck | undefined, sure: boolean) =>
  !!check && !check.refused && (!check.needsForce || sure);

// Fields are the choices a restart offers.
export const Fields = (props: { op: Operation; choice: Choice; onChange: (choice: Choice) => void }) => {
  const { op, choice } = props;
  const change = (c: Partial<Choice>) => props.onChange({ ...choice, sure: false, ...c });
  const clusters = clusterChoices(op);
  const steps = stepsToRestart(op, choice.cluster);
  const parts = partsOf(op, choice.cluster, choice.step);
  const named = choice.scope === 'step' || choice.scope === 'only';
  return (
    <>
      <Form.Item label={<Translation>What to Run Again</Translation>}>
        <Radio.Group value={choice.scope} onChange={(v: any) => change({ scope: v })} direction="ver">
          {failedChildren(op) && (
            <Radio value="failed">
              <Translation>Only What Failed</Translation>
            </Radio>
          )}
          <Radio value="step">
            <Translation>From a Step Onward</Translation>
          </Radio>
          <Radio value="only">
            <Translation>Just This Step</Translation>
          </Radio>
          <Radio value="all">
            <Translation>Everything</Translation>
          </Radio>
        </Radio.Group>
      </Form.Item>
      {named && (
        <Form.Item label={<Translation>Step</Translation>}>
          <Select dataSource={steps} value={choice.step} onChange={(v: string) => change({ step: v, part: '' })} />
        </Form.Item>
      )}
      {named && parts && (
        <Form.Item label={<Translation>{parts.label}</Translation>}>
          <Select
            showSearch
            dataSource={[{ value: '', label: i18n.t(parts.every) }, ...parts.parts]}
            value={choice.part}
            onChange={(v: string) => change({ part: v })}
          />
        </Form.Item>
      )}
      {clusters.length > 0 && (
        <Form.Item label={<Translation>Clusters</Translation>}>
          <Select
            dataSource={[
              { value: '', label: i18n.t('All Clusters') },
              ...clusters.map((c) => ({ value: c, label: c })),
            ]}
            value={choice.cluster}
            onChange={(v: string) => change({ cluster: v })}
          />
        </Form.Item>
      )}
      <Form.Item>
        <Checkbox checked={choice.refresh} onChange={(v: boolean) => change({ refresh: v })}>
          <Translation>Read the Sources Again</Translation>
        </Checkbox>
        <div className="op-help op-under-tick">
          <Translation>
            Uses what the template&apos;s sources hold now, not what they held when this first ran.
          </Translation>
        </div>
      </Form.Item>
    </>
  );
};

// RestartDialog asks what to run again and where, and has KubeVela check each choice before it can be asked for.
export const RestartDialog = (props: {
  op: Operation;
  failure?: Failure;
  onClose: () => void;
  // onRestart resolves to whether KubeVela took it.
  onRestart: (request: ActionRequest) => Promise<boolean>;
}) => {
  const { op } = props;
  const [choice, setChoice] = useState(() => firstChoice(op));
  const [checked, setChecked] = useState<{ of?: string; check?: RestartCheck; failure?: Failure }>({});
  const [tried, setTried] = useState(false);
  const [sending, setSending] = useState(false);
  const { force: _, ...request } = requestOf(choice);
  const asking = JSON.stringify(request);
  useEffect(() => {
    let current = true;
    const settle = (c: { check?: RestartCheck; failure?: Failure }) => current && setChecked({ of: asking, ...c });
    checkRestart(op, JSON.parse(asking)).then(
      (check) => settle({ check }),
      (e) => settle({ failure: failureOf(e) })
    );
    return () => {
      current = false;
    };
    // The run is read anew every few seconds; only its phase bears on what KubeVela says.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [asking, op.status.phase]);
  // What was said of another choice says nothing of this one.
  const { check, failure } = checked.of === asking ? checked : { check: undefined, failure: undefined };
  const restart = async () => {
    setSending(true);
    const taken = await props.onRestart(requestOf(choice));
    setSending(false);
    setTried(true);
    if (taken) {
      props.onClose();
    }
  };
  return (
    <Dialog
      v2
      visible
      width={560}
      title={
        <>
          <Translation>Restart</Translation> {op.spec.template}
        </>
      }
      locale={{ ...locale().Dialog, ok: <Translation>Restart</Translation> } as any}
      okProps={{
        disabled: !mayGo(check, choice.sure),
        warning: !!check?.needsForce,
        loading: sending || (!check && !failure),
      }}
      onOk={restart}
      onCancel={props.onClose}
      onClose={props.onClose}
    >
      <Form labelAlign="top" className="op-restart">
        <Refused failure={failure || (tried ? props.failure : undefined)} />
        <Fields op={op} choice={choice} onChange={setChoice} />
        <div className="op-help">
          <Translation>It runs with the same parameters as before.</Translation>
          {needsApproval(op) && (
            <>
              {' '}
              <Translation>Where it needs approving again, somebody other than you must do that.</Translation>
            </>
          )}
        </div>
        {check && (
          <Verdict op={op} check={check} sure={choice.sure} onSure={(sure) => setChoice({ ...choice, sure })} />
        )}
      </Form>
    </Dialog>
  );
};
