import { Button } from '@alifd/next';
import React, { useState } from 'react';

import { act } from '../../api/operation';
import { Translation } from '../../components/Translation';
import type { Failure } from '../../utils/polling';
import { failureOf } from '../../utils/polling';
import { isOver } from './model';
import type { ActionRequest, Operation, OperationAction } from './types';

// Acts is what the buttons of an Operation's page share: what is being asked for, and how to ask.
export type Acts = {
  // asked is the action on its way to KubeVela, or that KubeVela has yet to do.
  asked?: OperationAction;
  // sending is whether KubeVela has yet to answer.
  sending?: boolean;
  ask: (action: OperationAction, request?: ActionRequest) => Promise<boolean>;
};

// useActs asks for actions on op one at a time, and reads it again once KubeVela has answered.
export function useActs(op: Operation, reload: () => Promise<void>): Acts & { failure?: Failure } {
  const [sending, setSending] = useState<OperationAction>();
  const [failure, setFailure] = useState<Failure>();
  const ask = async (action: OperationAction, request?: ActionRequest) => {
    setSending(action);
    setFailure(undefined);
    let done = true;
    try {
      await act(op, action, request);
    } catch (e) {
      done = false;
      setFailure(failureOf(e));
    }
    await reload();
    setSending(undefined);
    return done;
  };
  return { asked: sending || op.status.request?.action, sending: !!sending, ask, failure };
}

// ActButton asks for an action. It shows where the person may take it, and while it is on its way.
export const ActButton = (props: {
  op: Operation;
  acts: Acts;
  action: OperationAction;
  label: string;
  primary?: boolean;
  onClick?: () => void;
}) => {
  const { op, acts, action, label, primary, onClick } = props;
  const asked = acts.asked === action;
  if (!asked && !op.may.includes(action)) {
    return null;
  }
  return (
    <Button
      type={primary ? 'primary' : 'normal'}
      warning={action === 'terminate' || action === 'skip'}
      loading={asked}
      disabled={acts.sending}
      onClick={onClick || (() => acts.ask(action))}
      data-action={action}
    >
      <Translation>{label}</Translation>
    </Button>
  );
};

// HeaderActions are what may be done to a run that waits for nobody.
export const HeaderActions = (props: { op: Operation; acts: Acts; onRestart: () => void }) => {
  const { op, acts, onRestart } = props;
  if (isOver(op)) {
    return <ActButton op={op} acts={acts} action="restart" label="Restart" onClick={onRestart} />;
  }
  return (
    <>
      <ActButton op={op} acts={acts} action="resume" label="Resume" />
      <ActButton op={op} acts={acts} action="suspend" label="Suspend" />
      <ActButton op={op} acts={acts} action="terminate" label="Terminate" />
    </>
  );
};
