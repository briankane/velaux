import { Dialog, Form, Input, Select } from '@alifd/next';
import { connect } from 'dva';
import React, { useEffect, useState } from 'react';
import { AiOutlineClose, AiOutlineSafetyCertificate, AiOutlineUserSwitch } from 'react-icons/ai';

import type { Sessions } from '../../api/sessions';
import i18n from '../../i18n';
import { locale } from '../../utils/locale';
import { Translation } from '../Translation';
import './index.less';

type StoreProps = {
  project: string;
  current: string;
  sessions?: Sessions;
  dialog: boolean;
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

/** SessionStatus shows the role the person holds for a while in the current project, and asks which role to assume. */
export const SessionStatus = connect(fromStore)(({ project, current, sessions, dialog, dispatch }: StoreProps) => {
  const [, tick] = useState(0);
  const [role, setRole] = useState<string>();
  const [duration, setDuration] = useState('15m');
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    dispatch({ type: 'sessions/load', payload: current });
  }, [current, dispatch]);

  const active = sessions?.open || [];
  const until = active.map((o) => o.expiresAt).sort()[0];
  useEffect(() => {
    if (!until) {
      return;
    }
    const timer = setInterval(() => {
      if (new Date(until).getTime() <= Date.now()) {
        dispatch({ type: 'sessions/load', payload: project });
        dispatch({ type: 'user/getLoginUserInfo' });
      }
      tick((n) => n + 1);
    }, 30000);
    return () => clearInterval(timer);
  }, [until, project, dispatch]);

  const roles = sessions?.roles || [];
  const picked = roles.find((r) => r.name === role) || (roles.length === 1 ? roles[0] : undefined);
  const max = minutes(picked?.maxDuration);
  const allowed = durations.filter((d) => !max || minutes(d) <= max);
  const close = () => dispatch({ type: 'sessions/set', payload: { dialog: false } });

  return (
    <>
      {active.length > 0 && (
        <span className="session-status" title={i18n.t('Assumed role').toString()}>
          <AiOutlineSafetyCertificate size={16} />
          <span className="session-status-role">{active[0].role}</span>
          <span className="session-status-left">
            {timeLeft(until)} <Translation>left</Translation>
          </span>
          <span
            className="session-status-end"
            title={i18n.t('End session').toString()}
            onClick={() => dispatch({ type: 'sessions/end' })}
          >
            <AiOutlineClose size={12} />
          </span>
        </span>
      )}
      <Dialog
        v2
        visible={dialog}
        title={<Translation>Assume role</Translation>}
        locale={locale().Dialog}
        onClose={close}
        okProps={{ loading: busy, disabled: !picked || (picked.requireReason && !reason) }}
        onOk={() => {
          if (!picked) {
            return;
          }
          setBusy(true);
          dispatch({
            type: 'sessions/assume',
            payload: { role: picked.name, duration: allowed.includes(duration) ? duration : allowed[0], reason },
          });
          setTimeout(() => setBusy(false), 500);
        }}
        onCancel={close}
      >
        <Form labelAlign="top" className="assume-role-form">
          <Form.Item label={<Translation>Role</Translation>}>
            <Select
              value={picked?.name}
              onChange={(v: string) => setRole(v)}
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
          {picked?.requireReason && (
            <Form.Item label={<Translation>Reason</Translation>} required>
              <Input value={reason} onChange={(v: string) => setReason(v)} />
            </Form.Item>
          )}
        </Form>
      </Dialog>
    </>
  );
});

/** AssumeRoleItem is the profile menu's entry for assuming a role in the current project, or ending the one held. */
export const AssumeRoleItem = connect(fromStore)(({ sessions, dispatch }: StoreProps) => {
  if ((sessions?.open || []).length > 0) {
    return (
      <div className="user-flyout-item" onClick={() => dispatch({ type: 'sessions/end' })}>
        <AiOutlineUserSwitch size={16} />
        <Translation>End assumed role</Translation>
      </div>
    );
  }
  if ((sessions?.roles || []).length === 0) {
    return null;
  }
  return (
    <div className="user-flyout-item" onClick={() => dispatch({ type: 'sessions/set', payload: { dialog: true } })}>
      <AiOutlineUserSwitch size={16} />
      <Translation>Assume role</Translation>
    </div>
  );
});
