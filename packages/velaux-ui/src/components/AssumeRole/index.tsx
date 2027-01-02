import { Button, Dialog, Form, Input, Message, Select } from '@alifd/next';
import { connect } from 'dva';
import React, { useEffect, useState } from 'react';
import {
  AiOutlineAudit,
  AiOutlineClockCircle,
  AiOutlineClose,
  AiOutlineSafetyCertificate,
  AiOutlineUserSwitch,
} from 'react-icons/ai';

import type { ApprovalRequest } from '../../api/sessions';
import i18n from '../../i18n';
import { momentDate } from '../../utils/common';
import { locale } from '../../utils/locale';
import { countsHere, hubRoles, roleKey, shownSession } from '../../utils/sessions';
import type { AssumableRole, HeldSession } from '../../utils/sessions';
import { Translation } from '../Translation';
import './index.less';

type StoreProps = {
  project: string;
  current: string;
  offered: Array<{ project: string; roles: AssumableRole[] }>;
  held?: HeldSession[];
  dialog: boolean;
  approvalsOpen: boolean;
  requests: ApprovalRequest[];
  others: ApprovalRequest[];
  dispatch: (action: any) => void;
};

const durations = ['15m', '30m', '1h', '4h'];

const minutes = (d?: string) => {
  const m = /^(?:(\d+)h)?(?:(\d+)m)?/.exec(d || '');
  return m ? Number(m[1] || 0) * 60 + Number(m[2] || 0) : 0;
};

const timeLeft = (until: string) => {
  const m = Math.max(0, Math.round((new Date(until).getTime() - Date.now()) / 60000));
  return m >= 60 ? `${Math.floor(m / 60)}h ${m % 60}m` : `${m}m`;
};

const fromStore = (store: any) => ({ ...store.sessions, current: store.currentProject.current });

/** placeName is what a project, or the whole hub, is called. */
const placeName = (project?: string) => (project === hubRoles ? i18n.t('Whole hub').toString() : project);

/** AssumeDialog asks which role to assume, for how long and why; past the role's limits it asks for an exemption. */
const AssumeDialog = ({ offered, held, current, dialog, dispatch }: StoreProps) => {
  const [role, setRole] = useState<string>();
  const [duration, setDuration] = useState('15m');
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  const [refusal, setRefusal] = useState<string>();
  const [exemption, setExemption] = useState(false);

  useEffect(() => {
    if (dialog) {
      setRefusal(undefined);
      setExemption(false);
    }
  }, [dialog]);

  // One held or waited on is not asked for again.
  const groups = offered.filter((g) => !(held || []).some((o) => o.project === g.project));
  const roles = groups.flatMap((g) => g.roles);
  const picked = roles.find((r) => roleKey(r) === role) || (roles.length === 1 ? roles[0] : undefined);
  const max = minutes(picked?.maxDuration);
  const allowed = durations.filter((d) => !max || minutes(d) <= max);
  const needReason = picked?.requireReason || exemption;
  const close = () => dispatch({ type: 'sessions/set', payload: { dialog: false } });

  return (
    <Dialog
      v2
      visible={dialog}
      title={<Translation>{exemption ? 'Ask for an exemption' : 'Assume role'}</Translation>}
      locale={locale().Dialog}
      onClose={close}
      okProps={{
        loading: busy,
        disabled: !picked || (needReason && !reason) || (!!refusal && !exemption),
        children: i18n.t(exemption ? 'Ask' : 'OK').toString(),
      }}
      onOk={() => {
        if (!picked) {
          return;
        }
        setBusy(true);
        dispatch({
          type: 'sessions/assume',
          payload: {
            project: picked.project,
            role: picked.name,
            duration: allowed.includes(duration) ? duration : allowed[0],
            reason,
            exemption,
          },
          callback: (err?: string) => {
            setBusy(false);
            if (err) {
              setRefusal(err);
            }
          },
        });
      }}
      onCancel={close}
    >
      <Form labelAlign="top" className="assume-role-form">
        {refusal && (
          <div className="assume-role-note assume-role-refusal">
            {refusal}
            {picked?.limited && !exemption && refusal.endsWith('the limit') && (
              <div>
                <a onClick={() => setExemption(true)}>
                  <Translation>Ask for an exemption</Translation>
                </a>
              </div>
            )}
          </div>
        )}
        {exemption && (
          <div className="assume-role-note">
            <Translation>An exemption is approved by someone above this role, not by a peer.</Translation>
          </div>
        )}
        {!exemption && picked?.requireApproval && (
          <div className="assume-role-note">
            <Translation>This role starts once an approver approves it; the time starts then.</Translation>
          </div>
        )}
        <Form.Item label={<Translation>Role</Translation>}>
          <Select
            locale={locale().Select}
            value={picked && roleKey(picked)}
            disabled={exemption}
            onChange={(v: string) => {
              setRole(v);
              setRefusal(undefined);
            }}
            dataSource={groups.map((g) => ({
              label: placeName(g.project),
              children: g.roles.map((r) => ({ value: roleKey(r), label: r.name })),
            }))}
            valueRender={(item: any) =>
              picked && picked.project !== current ? `${item.label} (${placeName(picked.project)})` : item.label
            }
          />
        </Form.Item>
        <Form.Item label={<Translation>For</Translation>}>
          <Select
            value={allowed.includes(duration) ? duration : allowed[0]}
            onChange={(v: string) => setDuration(v)}
            dataSource={allowed.map((d) => ({ value: d, label: d }))}
          />
        </Form.Item>
        {needReason && (
          <Form.Item label={<Translation>Reason</Translation>} required>
            <Input value={reason} onChange={(v: string) => setReason(v)} />
          </Form.Item>
        )}
      </Form>
    </Dialog>
  );
};

/** ApprovalRow is one assumption of somebody else's, with what the person may do about it. */
const ApprovalRow = ({
  r,
  says,
  when,
  children,
}: {
  r: ApprovalRequest;
  says: string;
  when: React.ReactNode;
  children: React.ReactNode;
}) => (
  <div className="approval-request">
    <div className="approval-request-main">
      <div className="approval-request-head">
        <span className="approval-request-user">{r.user}</span>
        <Translation>{says}</Translation>
        <span className="approval-request-role">{r.role}</span>
        <Translation>in</Translation>
        <span className="approval-request-role">{r.project}</span>
        {r.exemption && (
          <span className="approval-request-tag">
            <Translation>Exemption</Translation>
          </span>
        )}
      </div>
      {r.reason && <div className="approval-request-reason">{r.reason}</div>}
      <div className="approval-request-meta">{when}</div>
    </div>
    <div className="approval-request-actions">{children}</div>
  </div>
);

/** ApprovalsDialog lists the assumptions waiting for the person's answer, and the open ones they may end. */
const ApprovalsDialog = ({ approvalsOpen, requests, others, dispatch }: StoreProps) => {
  const [busy, setBusy] = useState<string>();
  const close = () => dispatch({ type: 'sessions/set', payload: { approvalsOpen: false } });
  const answer = (id: string, decision: 'Approve' | 'Deny') => {
    setBusy(id + decision);
    Promise.resolve(dispatch({ type: 'sessions/decide', payload: { id, decision } }))
      .then(() => Message.success(i18n.t(decision === 'Approve' ? 'Approved' : 'Denied').toString()))
      .finally(() => setBusy(undefined));
  };
  const end = (r: ApprovalRequest) =>
    Dialog.confirm({
      v2: true,
      title: i18n.t('End Session').toString(),
      content: i18n
        .t("End {{user}}'s {{role}} role in {{project}}? They lose it within seconds.", {
          user: r.user,
          role: r.role,
          project: r.project,
        })
        .toString(),
      okProps: { warning: true, children: i18n.t('End').toString() },
      onOk: () =>
        Promise.resolve(dispatch({ type: 'sessions/endOther', payload: r.id })).then(() => {
          Message.success(i18n.t('Session ended').toString());
        }),
      locale: locale().Dialog,
    });
  return (
    <Dialog
      v2
      visible={approvalsOpen}
      title={<Translation>Approvals</Translation>}
      locale={locale().Dialog}
      onClose={close}
      footer={false}
      width={640}
    >
      {requests.length + others.length === 0 && (
        <div className="approvals-empty">
          <Translation>Nothing is waiting for you.</Translation>
        </div>
      )}
      {requests.length > 0 && (
        <section className="approvals-section">
          <h4>
            <Translation>Waiting for You</Translation>
          </h4>
          {requests.map((r) => (
            <ApprovalRow key={r.id} r={r} says="asks for" when={momentDate(r.asked)}>
              <Button
                type="primary"
                size="small"
                loading={busy === r.id + 'Approve'}
                onClick={() => answer(r.id, 'Approve')}
              >
                <Translation>Approve</Translation>
              </Button>
              <Button size="small" warning loading={busy === r.id + 'Deny'} onClick={() => answer(r.id, 'Deny')}>
                <Translation>Deny</Translation>
              </Button>
            </ApprovalRow>
          ))}
        </section>
      )}
      {others.length > 0 && (
        <section className="approvals-section">
          <h4>
            <Translation>Open Sessions</Translation>
          </h4>
          {others.map((r) => (
            <ApprovalRow
              key={r.id}
              r={r}
              says="has"
              when={
                <>
                  {timeLeft(r.expiresAt || '')} <Translation>left</Translation>
                </>
              }
            >
              <Button size="small" warning onClick={() => end(r)}>
                <Translation>End</Translation>
              </Button>
            </ApprovalRow>
          ))}
        </section>
      )}
    </Dialog>
  );
};

/** SessionStatus shows, at the top bar's left, the role the person holds or waits on, and what waits for their approval. */
export const SessionStatus = connect(fromStore)((props: StoreProps) => {
  const { current, held, requests, dispatch } = props;
  const [, tick] = useState(0);

  useEffect(() => {
    dispatch({ type: 'sessions/load', payload: current });
  }, [current, dispatch]);

  useEffect(() => {
    dispatch({ type: 'sessions/loadApprovals' });
    const timer = setInterval(() => dispatch({ type: 'sessions/loadApprovals' }), 30000);
    return () => clearInterval(timer);
  }, [dispatch]);

  const shown = shownSession(current, held);
  const elsewhere = shown && !countsHere(current, shown);
  const waits = (held || []).some((o) => o.phase === 'Pending');
  const until = (held || [])
    .filter((o) => o.phase === 'Open')
    .map((o) => o.expiresAt || '')
    .sort()[0];
  useEffect(() => {
    if (!until && !waits) {
      return;
    }
    // A waiting session is read again until it is answered. An open one is read each minute, since others may end it.
    let ticks = 0;
    const timer = setInterval(() => {
      ticks++;
      if (waits || ticks % 4 === 0 || (until && new Date(until).getTime() <= Date.now())) {
        dispatch({ type: 'sessions/load', payload: current });
      }
      tick((n) => n + 1);
    }, 15000);
    return () => clearInterval(timer);
  }, [until, waits, current, dispatch]);

  const end = (
    <span
      className="session-status-end"
      title={i18n.t('End').toString()}
      onClick={() => dispatch({ type: 'sessions/end', payload: shown?.project })}
    >
      <AiOutlineClose size={12} />
    </span>
  );
  const full = shown && (elsewhere ? `${shown.role} ${i18n.t('in')} ${placeName(shown.project)}` : shown.role);
  const place = elsewhere && (
    <span className="session-status-place">
      <Translation>in</Translation> {placeName(shown.project)}
    </span>
  );
  return (
    <>
      {shown?.phase === 'Open' && (
        <span className="session-status" title={`${i18n.t('Assumed role')}: ${full}`}>
          <AiOutlineSafetyCertificate size={16} />
          <span className="session-status-role">{shown.role}</span>
          {place}
          <span>
            {timeLeft(shown.expiresAt || '')} <Translation>left</Translation>
          </span>
          {end}
        </span>
      )}
      {shown?.phase === 'Pending' && (
        <span className="session-status" title={[full, shown.message].filter(Boolean).join(': ')}>
          <AiOutlineClockCircle size={16} />
          <span className="session-status-role">{shown.role}</span>
          {place}
          <span>
            <Translation>{elsewhere ? 'pending' : 'waiting for approval'}</Translation>
          </span>
          {end}
        </span>
      )}
      {requests.length > 0 && (
        <span
          className="session-status session-status-approvals"
          onClick={() => dispatch({ type: 'sessions/set', payload: { approvalsOpen: true } })}
        >
          <AiOutlineAudit size={16} />
          <span className="session-status-role">{requests.length}</span>
          <span>
            <Translation>to approve</Translation>
          </span>
        </span>
      )}
      <AssumeDialog {...props} />
      <ApprovalsDialog {...props} />
    </>
  );
});

/** AssumeRoleItems are the profile menu's entries: assume a role, end or withdraw one, and approvals. */
export const AssumeRoleItems = connect(fromStore)(
  ({ offered, held, current, requests, others, dispatch }: StoreProps) => {
    const shown = shownSession(current, held);
    const here = !!shown && countsHere(current, shown);
    const mayAssume = offered.some((g) => !(held || []).some((o) => o.project === g.project));
    const items: React.ReactNode[] = [];
    if (shown) {
      items.push(
        <div
          key="end"
          className="user-flyout-item"
          onClick={() => dispatch({ type: 'sessions/end', payload: shown.project })}
        >
          <AiOutlineUserSwitch size={16} />
          <Translation>{shown.phase === 'Pending' ? 'Withdraw request' : 'End assumed role'}</Translation>
        </div>
      );
    }
    if (!here && mayAssume) {
      items.push(
        <div
          key="assume"
          className="user-flyout-item"
          onClick={() => dispatch({ type: 'sessions/set', payload: { dialog: true } })}
        >
          <AiOutlineUserSwitch size={16} />
          <Translation>Assume role</Translation>
        </div>
      );
    }
    if (requests.length + others.length > 0) {
      items.push(
        <div
          key="approvals"
          className="user-flyout-item"
          onClick={() => dispatch({ type: 'sessions/set', payload: { approvalsOpen: true } })}
        >
          <AiOutlineAudit size={16} />
          <Translation>Approvals</Translation>
          {requests.length > 0 && <span className="user-flyout-count">{requests.length}</span>}
        </div>
      );
    }
    return <>{items}</>;
  }
);
