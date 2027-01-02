import { Checkbox, Dialog } from '@alifd/next';
import React, { useState } from 'react';

import { Translation } from '../../components/Translation';
import { locale } from '../../utils/locale';
import type { Failure } from '../../utils/polling';
import { hasMoved, notDone, targetName } from './model';
import { Refused } from './state';
import type { Operation } from './types';

// Skipping is what comes of skipping op, and the tick that agrees to it.
export const Skipping = (props: { op: Operation; sure: boolean; onSure: (sure: boolean) => void }) => {
  const { op } = props;
  const m = op.spec.migration;
  const up = op.spec.upgrade;
  const left = notDone(op);
  return (
    <div className="op-skip">
      <p>
        {targetName(op)}{' '}
        {m ? (
          <>
            <Translation>{hasMoved(op) ? 'stays on' : 'moves to'}</Translation> <code>{m.to}</code>
            {!hasMoved(op) && (
              <>
                {' '}
                <Translation>now</Translation>
              </>
            )}
          </>
        ) : up ? (
          <>
            <Translation>moves to</Translation> {up.to} <Translation>now</Translation>
          </>
        ) : (
          <Translation>is removed now</Translation>
        )}
        {left.length > 0 ? <Translation>, without the steps that have not succeeded:</Translation> : '.'}
      </p>
      {left.length > 0 && (
        <ul>
          {left.map((title) => (
            <li key={title}>{title}</li>
          ))}
        </ul>
      )}
      <p>
        {m && (
          <>
            <Translation>Anything those steps would have moved or cleared is left for you to do.</Translation>{' '}
          </>
        )}
        <Translation>A skipped Operation can&apos;t be restarted. Your name is kept in its history.</Translation>
      </p>
      <Checkbox checked={props.sure} onChange={(v: boolean) => props.onSure(v)}>
        {m ? (
          <Translation>{left.length ? 'Migrate Without Them' : 'Migrate Without It'}</Translation>
        ) : (
          <>
            <Translation>{up ? 'Upgrade' : 'Remove'}</Translation> {targetName(op)}{' '}
            <Translation>{left.length ? 'Without Them' : 'Without It'}</Translation>
          </>
        )}
      </Checkbox>
    </div>
  );
};

// SkipDialog asks before what waits for op goes on without it.
export const SkipDialog = (props: {
  op: Operation;
  failure?: Failure;
  onClose: () => void;
  // onSkip resolves to whether KubeVela took it.
  onSkip: () => Promise<boolean>;
}) => {
  const { op, onClose } = props;
  const [sure, setSure] = useState(false);
  const [sending, setSending] = useState(false);
  const [tried, setTried] = useState(false);
  const skip = async () => {
    setSending(true);
    const taken = await props.onSkip();
    setSending(false);
    setTried(true);
    if (taken) {
      onClose();
    }
  };
  return (
    <Dialog
      v2
      visible
      width={560}
      title={
        <>
          <Translation>Skip</Translation> {op.spec.template}?
        </>
      }
      locale={{ ...locale().Dialog, ok: <Translation>Skip Operation</Translation> } as any}
      okProps={{ disabled: !sure, warning: true, loading: sending }}
      onOk={skip}
      onCancel={onClose}
      onClose={onClose}
    >
      <Refused failure={tried ? props.failure : undefined} />
      <Skipping op={op} sure={sure} onSure={setSure} />
    </Dialog>
  );
};
