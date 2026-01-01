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

import type { ApprovalRequest, Sessions } from '../../api/sessions';
import i18n from '../../i18n';
import { momentDate } from '../../utils/common';
import { locale } from '../../utils/locale';
import { Translation } from '../Translation';
import './index.less';

type StoreProps = {
  project: string;
  current: string;
  sessions?: Sessions;
  dialog: boolean;
  approvalsOpen: boolean;
  requests: ApprovalRequest[];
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

/** AssumeDialog asks which role to assume, for how long and why; past the role's limits it asks for an exemption. */
const AssumeDialog = ({ sessions, dialog, dispatch }: StoreProps) => {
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

  const roles = sessions?.roles || [];
  const picked = roles.find((r) => r.name === role) || (roles.length === 1 ? roles[0] : undefined);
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
            value={picked?.name}
            disabled={exemption}
            onChange={(v: string) => {
              setRole(v);
              setRefusal(undefined);
            }}
            dataSource={roles.map((r) => ({ value: r.name, label: r.name }))}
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

/** ApprovalsDialog lists the assumptions waiting for the person's answer. */
const ApprovalsDialog = ({ approvalsOpen, requests, dispatch }: StoreProps) => {
  const [busy, setBusy] = useState<string>();
  const close = () => dispatch({ type: 'sessions/set', payload: { approvalsOpen: false } });
  const answer = (id: string, decision: 'Approve' | 'Deny') => {
    setBusy(id + decision);
    Promise.resolve(dispatch({ type: 'sessions/decide', payload: { id, decision } }))
      .then(() => Message.success(i18n.t(decision === 'Approve' ? 'Approved' : 'Denied').toString()))
      .finally(() => setBusy(undefined));
  };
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
      {requests.length === 0 && (
        <div className="approvals-empty">
          <Translation>Nothing is waiting for you.</Translation>
        </div>
      )}
      {requests.map((r) => (
        <div className="approval-request" key={r.id}>
          <div className="approval-request-main">
            <div className="approval-request-head">
              <span className="approval-request-user">{r.user}</span>
              <Translation>asks for</Translation>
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
            <div className="approval-request-meta">{momentDate(r.asked)}</div>
          </div>
          <div className="approval-request-actions">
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
          </div>
        </div>
      ))}
    </Dialog>
  );
};

/** SessionStatus shows, at the top bar's left, the role the person holds or waits on, and what waits for their approval. */
export const SessionStatus = connect(fromStore)((props: StoreProps) => {
  const { project, current, sessions, requests, dispatch } = props;
  const [, tick] = useState(0);

  useEffect(() => {
    dispatch({ type: 'sessions/load', payload: current });
  }, [current, dispatch]);

  useEffect(() => {
    dispatch({ type: 'sessions/loadApprovals' });
    const timer = setInterval(() => dispatch({ type: 'sessions/loadApprovals' }), 30000);
    return () => clearInterval(timer);
  }, [dispatch]);

  const held = sessions?.open || [];
  const open = held.filter((o) => o.phase === 'Open');
  const waiting = held.filter((o) => o.phase === 'Pending');
  const until = open.map((o) => o.expiresAt || '').sort()[0];
  useEffect(() => {
    if (!until && waiting.length === 0) {
      return;
    }
    // A waiting session is read again until it is answered; an open one, until it ends.
    const timer = setInterval(() => {
      if (waiting.length > 0 || (until && new Date(until).getTime() <= Date.now())) {
        dispatch({ type: 'sessions/load', payload: project });
      }
      tick((n) => n + 1);
    }, 15000);
    return () => clearInterval(timer);
  }, [until, waiting.length, project, dispatch]);

  const end = (
    <span
      className="session-status-end"
      title={i18n.t('End').toString()}
      onClick={() => dispatch({ type: 'sessions/end' })}
    >
      <AiOutlineClose size={12} />
    </span>
  );
  return (
    <>
      {open.length > 0 && (
        <span className="session-status" title={i18n.t('Assumed role').toString()}>
          <AiOutlineSafetyCertificate size={16} />
          <span className="session-status-role">{open[0].role}</span>
          <span>
            {timeLeft(until)} <Translation>left</Translation>
          </span>
          {end}
        </span>
      )}
      {open.length === 0 && waiting.length > 0 && (
        <span className="session-status" title={waiting[0].message}>
          <AiOutlineClockCircle size={16} />
          <span className="session-status-role">{waiting[0].role}</span>
          <span>
            <Translation>waiting for approval</Translation>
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
export const AssumeRoleItems = connect(fromStore)(({ sessions, requests, dispatch }: StoreProps) => {
  const held = sessions?.open || [];
  const items: React.ReactNode[] = [];
  if (held.length > 0) {
    const waiting = held.every((o) => o.phase === 'Pending');
    items.push(
      <div key="end" className="user-flyout-item" onClick={() => dispatch({ type: 'sessions/end' })}>
        <AiOutlineUserSwitch size={16} />
        <Translation>{waiting ? 'Withdraw request' : 'End assumed role'}</Translation>
      </div>
    );
  } else if ((sessions?.roles || []).length > 0) {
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
  if (requests.length > 0) {
    items.push(
      <div
        key="approvals"
        className="user-flyout-item"
        onClick={() => dispatch({ type: 'sessions/set', payload: { approvalsOpen: true } })}
      >
        <AiOutlineAudit size={16} />
        <Translation>Approvals</Translation>
        <span className="user-flyout-count">{requests.length}</span>
      </div>
    );
  }
  return <>{items}</>;
});
