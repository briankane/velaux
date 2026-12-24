import { Link } from 'dva/router';
import moment from 'moment';
import React, { useEffect, useState } from 'react';
import { AiOutlineCheck, AiOutlineUser } from 'react-icons/ai';

import { Translation } from '../../components/Translation';
import type { Acts } from './actions';
import { ActButton } from './actions';
import { begun, duration, isOver, operationLink, person, stepTitle, templateOf, when } from './model';
import type { Operation, StepRef } from './types';

type Props = {
  op: Operation;
  acts: Acts;
  onRestart?: () => void;
  // onDue is called once a delayed start is due.
  onDue: () => void;
};

const Card = (props: {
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

// titleOf is a step's name to people. A loop's pass keeps its own name, which says which item it is for.
const titleOf = (op: Operation, ref: StepRef) => {
  const w = op.status.workflows?.find((one) => one.cluster === ref.cluster);
  const loop = w?.steps.find((s) => s.subSteps?.some((p) => p.name === ref.step));
  const step = w && templateOf(op, w, ref.step);
  return loop && step?.name !== ref.step ? ref.step : step?.meta?.alias || stepTitle(op, ref.step);
};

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
  switch (op.you) {
    case op.spec.invoker?.user:
      return 'You started this, so somebody else must approve it.';
    case op.spec.migration?.changedBy:
      return 'You changed the type, so somebody else must approve it.';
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
          <Translation>Waiting for Approval</Translation>: {each(at.map((ref) => titleOf(op, ref)))}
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
    <p>{op.status.message || <Translation>It waits for somebody to resume it.</Translation>}</p>
  </Card>
);

const Interrupted = ({ op, acts }: Props) => {
  const at = op.status.starting || [];
  return (
    <Card
      tone="failed"
      title={
        <>
          <Translation>Needs Checking</Translation>: {each(at.map((ref) => titleOf(op, ref)))}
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

// ahead is the Operation op waits for, as KubeVela's message names it.
export const ahead = (op: Operation) => op.status.message?.match(/^waiting for operation ([^\s,]+)/)?.[1];

const Pending = ({ op, acts }: Props) => {
  const other = ahead(op);
  return (
    <Card
      tone="neutral"
      title={<Translation>{other ? 'Waiting for Another Operation' : 'Not Started'}</Translation>}
      actions={<ActButton op={op} acts={acts} action="terminate" label={begun(op) ? 'Terminate' : 'Cancel'} />}
    >
      {other ? (
        <p>
          <Link to={operationLink(op, other)}>{other}</Link>{' '}
          <Translation>is running on the same target. This starts by itself when that one is over.</Translation>
        </p>
      ) : (
        <p>{op.status.message || <Translation>KubeVela has yet to take it up.</Translation>}</p>
      )}
    </Card>
  );
};

const Failed = ({ op, acts, onRestart }: Props) => {
  const m = op.spec.migration;
  return (
    <Card
      tone="failed"
      title={
        m ? (
          <>
            {op.spec.target?.name} <Translation>was not migrated in</Translation> {op.spec.clusters.join(', ')}
          </>
        ) : (
          <Translation>Failed</Translation>
        )
      }
      actions={
        <>
          {onRestart && <ActButton op={op} acts={acts} action="restart" label="Restart" primary onClick={onRestart} />}
          {m && op.appName && (
            <Link className="next-btn next-medium next-btn-normal" to={`/applications/${op.appName}/revisions`}>
              <Translation>Go Back to the Old Type</Translation>
            </Link>
          )}
        </>
      }
    >
      <p className="op-error">{op.status.message}</p>
      {m && (
        <p>
          <Translation>It still runs as</Translation> <code>{m.from}</code>.{' '}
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
  if (s.phase === 'Failed') {
    return Failed;
  }
  if (isOver(op)) {
    return undefined;
  }
  if (s.starting?.length) {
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
