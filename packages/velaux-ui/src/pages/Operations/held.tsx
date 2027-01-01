import { Link } from 'dva/router';
import moment from 'moment';
import React, { useEffect, useState } from 'react';
import { AiOutlineCheck, AiOutlineUser } from 'react-icons/ai';

import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import type { Acts } from './actions';
import { ActButton } from './actions';
import {
  begun,
  cutOff,
  duration,
  hasMoved,
  isOver,
  operationLink,
  parentOf,
  person,
  removerOf,
  targetName,
  targetWent,
  templateOf,
  titleAt,
  when,
} from './model';
import { messageOf } from './restarts';
import type { Actor, Operation, Point, StepRef } from './types';

type Props = {
  op: Operation;
  acts: Acts;
  onRestart: () => void;
  onSkip: () => void;
  // onDue is called once a delayed start is due.
  onDue: () => void;
};

// Card says what something waits for, or came to, and has the buttons for it.
export const Card = (props: {
  tone: string;
  title: React.ReactNode;
  aside?: React.ReactNode;
  children?: React.ReactNode;
  actions?: React.ReactNode;
}) => (
  <div className={`op-held tone-${props.tone}`}>
    <div className="op-held-head">
      <span className="op-held-title">{props.title}</span>
      {props.aside && <span className="op-held-aside">{props.aside}</span>}
    </div>
    {props.children && <div className="op-held-body">{props.children}</div>}
    {props.actions && <div className="op-held-actions">{props.actions}</div>}
  </div>
);

const each = (names: string[]) => Array.from(new Set(names)).join(', ');

// clustersOf are the clusters refs are in, where the Operation runs in others too.
const clustersOf = (op: Operation, refs: StepRef[]) =>
  op.spec.clusters.length > 1 ? each(refs.map((r) => r.cluster)) : '';

// whyNotApprove is why the signed-in person may not approve op.
export const whyNotApprove = (op: Operation): string | undefined => {
  if (!op.approvalRefused) {
    return undefined;
  }
  if (op.status.approval?.approvals?.some((a) => a.by === op.you)) {
    return 'You have approved this. Somebody else must too.';
  }
  const isYou = (who?: Actor) => !!who && [who.user, who.person].includes(op.you);
  if (isYou(removerOf(op))) {
    return 'You removed this, so somebody else must approve it.';
  }
  if (isYou(op.spec.upgrade?.changedBy)) {
    return 'You moved this to its new version, so somebody else must approve it.';
  }
  switch (op.you) {
    case op.spec.invoker?.user:
    case op.spec.invoker?.person:
      return 'You started this, so somebody else must approve it.';
    case op.spec.migration?.changedBy:
      return op.spec.migration?.part
        ? 'You last changed the component, so somebody else must approve it.'
        : 'You changed the type, so somebody else must approve it.';
    case op.status.approval?.restartedBy:
      return 'You restarted this, so somebody else must approve it.';
    default:
      return op.approvalRefused;
  }
};

const Approval = ({ op, acts }: Props) => {
  const a = op.status.approval;
  const at = a?.waitingFor || [];
  const given = a?.approvals || [];
  const needed = a?.needed || 1;
  const irreversible = at.some((ref) => {
    const w = op.status.workflows?.find((one) => one.cluster === ref.cluster);
    return w && templateOf(op, w, ref.step)?.meta?.impact === 'Irreversible';
  });
  const clusters = clustersOf(op, at);
  const why = whyNotApprove(op);
  return (
    <Card
      tone="suspended"
      title={
        <>
          <Translation>Waiting for Approval</Translation>: {each(at.map((ref) => titleAt(op, ref)))}
          {clusters && ` (${clusters})`}
        </>
      }
      aside={
        a?.expiresAt && (
          <>
            <Translation>Cancelled if not approved by</Translation> {when(a.expiresAt)} (
            {duration(Date.parse(a.expiresAt) - Date.now())})
          </>
        )
      }
      actions={
        <>
          <ActButton op={op} acts={acts} action="approve" label="Approve" primary />
          <ActButton op={op} acts={acts} action="terminate" label="Terminate" />
          {why && (
            <span className="op-held-why">
              <Translation>{why}</Translation>
            </span>
          )}
        </>
      }
    >
      <p>
        <Translation>Once approved, it goes on through the steps below.</Translation>{' '}
        {irreversible && (
          <strong className="op-warn">
            <Translation>This step can&apos;t be undone.</Translation>
          </strong>
        )}
      </p>
      <div className="op-approvers">
        <span className="op-approvers-count">
          {given.length} <Translation>of</Translation> {needed}{' '}
          <Translation>{needed === 1 ? 'approval' : 'approvals'}</Translation>
        </span>
        {given.map((g) => (
          <span key={g.by} className="op-approver given">
            <AiOutlineCheck />
            {person(g.by)}
            <span className="row-list-muted">{when(g.time)}</span>
          </span>
        ))}
        {Array.from({ length: Math.max(0, needed - given.length) }).map((_, i) => (
          <span key={i} className="op-approver">
            <AiOutlineUser />
            <Translation>Needed</Translation>
          </span>
        ))}
      </div>
    </Card>
  );
};

const Countdown = ({ op, acts, onDue }: Props) => {
  const at = Date.parse(op.status.startsAt || '');
  const [now, setNow] = useState(Date.now());
  const left = Math.max(0, at - now);
  const due = left === 0;
  useEffect(() => {
    if (due) {
      onDue();
      return undefined;
    }
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
    // onDue is new on every render, and is owed one call.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [due, at]);
  const whole = at - Date.parse(op.status.startTime || op.metadata.creationTimestamp);
  const share = whole > 0 ? Math.min(100, (left / whole) * 100) : 0;
  return (
    <Card
      tone="suspended"
      title={
        due ? (
          <Translation>Starting</Translation>
        ) : (
          <>
            <Translation>Starts in</Translation> <span className="op-countdown">{duration(left)}</span>
          </>
        )
      }
      aside={
        <>
          <Translation>at</Translation> {moment(at).format('HH:mm:ss')}
        </>
      }
      actions={
        <>
          <ActButton op={op} acts={acts} action="terminate" label="Cancel" />
          <ActButton op={op} acts={acts} action="resume" label="Start Now" />
        </>
      }
    >
      <div className="op-bar" role="progressbar" aria-valuenow={Math.round(share)}>
        <span style={{ width: `${share}%` }} />
      </div>
      <p>
        <Translation>Nothing has been done yet. Cancel now and nothing will be.</Translation>
      </p>
    </Card>
  );
};

const Ready = ({ op, acts }: Props) => (
  <Card
    tone="suspended"
    title={<Translation>Ready to Start</Translation>}
    actions={
      <>
        <ActButton op={op} acts={acts} action="resume" label="Start" primary />
        <ActButton op={op} acts={acts} action="terminate" label="Cancel" />
      </>
    }
  >
    <p>
      <Translation>
        It is set up and waits for somebody to start it. No other Operation runs on this target meanwhile.
      </Translation>
    </p>
  </Card>
);

const Suspended = ({ op, acts }: Props) => (
  <Card
    tone="suspended"
    title={<Translation>Suspended</Translation>}
    actions={
      <>
        <ActButton op={op} acts={acts} action="resume" label="Resume" primary />
        <ActButton op={op} acts={acts} action="terminate" label="Terminate" />
      </>
    }
  >
    <p>{messageOf(op) || <Translation>It waits for somebody to resume it.</Translation>}</p>
  </Card>
);

const Interrupted = ({ op, acts }: Props) => {
  const at = cutOff(op);
  return (
    <Card
      tone="failed"
      title={
        <>
          <Translation>Needs Checking</Translation>: {each(at.map((ref) => titleAt(op, ref)))}
        </>
      }
      aside={each(at.map((ref) => ref.cluster))}
      actions={
        <>
          <ActButton op={op} acts={acts} action="resume" label="Run the Step Again" primary />
          <ActButton op={op} acts={acts} action="terminate" label="Terminate" />
        </>
      }
    >
      <p>
        <Translation>
          KubeVela stopped while this step ran, and can&apos;t tell whether it finished. Check what it did before you
          run it again.
        </Translation>
      </p>
    </Card>
  );
};

const Pending = ({ op, acts }: Props) => {
  const other = op.status.waitsFor;
  return (
    <Card
      tone="neutral"
      title={<Translation>{other ? 'Waiting for Another Operation' : 'Not Started'}</Translation>}
      actions={<ActButton op={op} acts={acts} action="terminate" label={begun(op) ? 'Terminate' : 'Cancel'} />}
    >
      {other ? (
        <p>
          <Link to={operationLink(op, other.operation)}>{other.operation}</Link>{' '}
          <Translation>has the same target in</Translation> {other.cluster}.{' '}
          <Translation>This starts by itself when that one is over.</Translation>
        </p>
      ) : (
        <p>{messageOf(op) || <Translation>KubeVela has yet to take it up.</Translation>}</p>
      )}
    </Card>
  );
};

// Unremoved is the card of a removal that is over without having succeeded.
const Unremoved = ({ op, acts, onRestart, onSkip }: Props) => {
  const name = targetName(op);
  const went = targetWent(op);
  return (
    <Card
      tone="failed"
      title={
        <>
          {name} <Translation>{went ? 'was removed, but a step after it failed' : 'has not been removed'}</Translation>
        </>
      }
      actions={
        <>
          <ActButton op={op} acts={acts} action="restart" label="Restart" primary onClick={onRestart} />
          <ActButton op={op} acts={acts} action="skip" label="Skip" onClick={onSkip} />
        </>
      }
    >
      <p className="op-error">{messageOf(op)}</p>
      {!went && op.spec.target?.kind === 'Addon' && (
        <p>
          <Translation>Nothing it installed has been taken down.</Translation>{' '}
          <Translation>It goes once this Operation succeeds or is skipped.</Translation>
        </p>
      )}
      {!went && op.spec.target?.kind === 'Application' && (
        <p>
          <Translation>Everything it runs is still up.</Translation>{' '}
          <Translation>It goes once this Operation succeeds or is skipped.</Translation>
        </p>
      )}
      {!went && op.spec.target?.kind === 'Component' && (
        <p>
          <Translation>It is still up there. It goes once the Operation succeeds, or somebody skips it.</Translation>
        </p>
      )}
      {!went && op.spec.target?.kind === 'Cluster' && (
        <p>
          <Translation>The cluster is as it was.</Translation>{' '}
          <Translation>It goes once this Operation succeeds or is skipped.</Translation>
        </p>
      )}
      {!went && !['Addon', 'Application', 'Component', 'Cluster'].includes(op.spec.target?.kind || '') && (
        <p>
          <Translation>Nothing of</Translation> {name} <Translation>has been taken down.</Translation>{' '}
          <Translation>People can still use it until this Operation succeeds or is skipped.</Translation>
        </p>
      )}
    </Card>
  );
};

// Unupgraded is the card of an upgrade that is over without having succeeded.
const Unupgraded = ({ op, acts, onRestart, onSkip }: Props) => {
  const { from, to } = op.spec.upgrade!;
  const went = targetWent(op);
  return (
    <Card
      tone="failed"
      title={
        <>
          {targetName(op)}{' '}
          <Translation>{went ? 'was upgraded, but a step after it failed' : 'has not been upgraded'}</Translation>
        </>
      }
      actions={
        <>
          <ActButton op={op} acts={acts} action="restart" label="Restart" primary onClick={onRestart} />
          <ActButton op={op} acts={acts} action="skip" label="Skip" onClick={onSkip} />
        </>
      }
    >
      <p className="op-error">{messageOf(op)}</p>
      {!went && op.dropped && (
        <p>
          <Translation>
            {['Tenant', 'Cluster'].includes(op.spec.target?.kind || '')
              ? 'The version it is to move to has changed since, so nothing waits for this.'
              : 'Its upgrade was cancelled or asked for again since, so nothing waits for this.'}
          </Translation>
        </p>
      )}
      {!went && !op.dropped && (
        <p>
          <Translation>It stays at</Translation> {from}. <Translation>It moves to</Translation> {to}{' '}
          <Translation>once this Operation succeeds or is skipped.</Translation>
        </p>
      )}
    </Card>
  );
};

// Skipped is the card of a run whose change went on without it.
const Skipped = ({ op }: Props) => {
  const { by, time } = op.status.skipped!;
  const { migration: m, pool, upgrade: up } = op.spec;
  return (
    <Card
      tone="neutral"
      title={
        by ? (
          <>
            <Translation>Skipped by</Translation> {person(by)}
          </>
        ) : (
          <Translation>Skipped After Its Timeout</Translation>
        )
      }
      aside={when(time)}
    >
      <p>
        {pool ? pool.cluster : targetName(op)}{' '}
        {pool ? (
          <Translation>went on without this Operation.</Translation>
        ) : m ? (
          <>
            <Translation>moved to</Translation> <code>{m.to}</code> <Translation>without this Operation.</Translation>
          </>
        ) : up ? (
          <>
            <Translation>moved to</Translation> {up.to} <Translation>without this Operation.</Translation>
          </>
        ) : (
          <Translation>was removed without this Operation.</Translation>
        )}{' '}
        <Translation>The steps below that failed or did not run were not done.</Translation>
      </p>
    </Card>
  );
};

// waiting is what a cluster of a pool waits to do until its Operation succeeds.
const waiting: Record<Point, string> = {
  join: '{{cluster}} waits for this before applications are placed on it',
  beforeUpdate: '{{cluster}} waits for this before it is updated',
  afterUpdate: 'The pool waits for this after updating {{cluster}}',
  beforeRemove: '{{cluster}} waits for this before it is removed',
};

const Failed = ({ op, acts, onRestart, onSkip }: Props) => {
  const parent = parentOf(op)?.name;
  const { migration: m, pool } = op.spec;
  return (
    <Card
      tone="failed"
      title={
        pool && !op.dropped ? (
          i18n.t(waiting[pool.when], { cluster: pool.cluster })
        ) : m ? (
          <>
            {m.part || op.spec.target?.name}{' '}
            <Translation>{hasMoved(op) ? 'moved, but a step after it failed in' : 'was not migrated in'}</Translation>{' '}
            {op.spec.clusters.join(', ')}
          </>
        ) : (
          <Translation>Failed</Translation>
        )
      }
      actions={
        <>
          <ActButton op={op} acts={acts} action="restart" label="Restart" primary onClick={onRestart} />
          {m && !m.part && !op.dropped && op.appName && (
            <Link className="next-btn next-medium next-btn-normal" to={`/applications/${op.appName}/revisions`}>
              <Translation>Go Back to the Old Type</Translation>
            </Link>
          )}
          <ActButton op={op} acts={acts} action="skip" label="Skip" onClick={onSkip} />
        </>
      }
    >
      <p className="op-error">{messageOf(op)}</p>
      {parent && !op.may.includes('restart') && (
        <p>
          <Translation>To run it again, restart</Translation> <Link to={operationLink(op, parent)}>{parent}</Link>.
        </p>
      )}
      {pool && op.dropped && <p>{i18n.t('{{cluster}} no longer waits for this.', { cluster: pool.cluster })}</p>}
      {m && op.dropped && (
        <p>
          <Translation>The application has changed since, so nothing waits for this.</Translation>
        </p>
      )}
      {m && !op.dropped && (
        <p>
          {hasMoved(op) ? (
            <>
              <Translation>It runs as</Translation> <code>{m.to}</code>.
            </>
          ) : (
            <>
              <Translation>It still runs as</Translation> <code>{m.from}</code>.
            </>
          )}{' '}
          <Translation>
            Changes to it wait, and drift is not corrected, until it is migrated or goes back. Going back does not undo
            what the steps did to its data.
          </Translation>
        </p>
      )}
    </Card>
  );
};

// holding is the card for what op needs from somebody now, or undefined while it goes on by itself or is over and fine.
export function holding(op: Operation): React.ComponentType<Props> | undefined {
  const s = op.status;
  if (isOver(op) && s.skipped) {
    return Skipped;
  }
  // One that was cancelled still holds the change it is for.
  const cancelled = s.phase === 'Cancelled';
  if (op.spec.removal && (s.phase === 'Failed' || (cancelled && !targetWent(op)))) {
    return Unremoved;
  }
  if (op.spec.upgrade && (s.phase === 'Failed' || (cancelled && !op.dropped && !targetWent(op)))) {
    return Unupgraded;
  }
  if (s.phase === 'Failed' || (cancelled && (op.spec.migration || op.spec.pool) && !op.dropped)) {
    return Failed;
  }
  if (isOver(op)) {
    return undefined;
  }
  if (cutOff(op).length) {
    return Interrupted;
  }
  if (s.phase === 'Suspended' && s.startsAt) {
    return Countdown;
  }
  if (s.approval?.waitingFor?.length) {
    return Approval;
  }
  if (s.phase === 'Suspended') {
    return begun(op) ? Suspended : Ready;
  }
  return !s.phase || s.phase === 'Pending' ? Pending : undefined;
}
