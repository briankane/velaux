import { Button, Dialog, Form, Input, Select } from '@alifd/next';
import React, { useCallback, useEffect, useState } from 'react';

import type { Sessions } from '../../api/sessions';
import { assumeRole, endSessions, loadSessions } from '../../api/sessions';
import { locale } from '../../utils/locale';
import { Translation } from '../Translation';
import './index.less';

type Props = {
  project: string;
  /** onChange runs once a session opens or ends, so the page reloads what the person may do. */
  onChange: () => void;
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

/** AssumeRole is the project header's control for assuming a role the person may assume there. */
export const AssumeRole = ({ project, onChange }: Props) => {
  const [sessions, setSessions] = useState<Sessions>();
  const [open, setOpen] = useState(false);
  const [role, setRole] = useState<string>();
  const [duration, setDuration] = useState('15m');
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    setSessions(undefined);
    loadSessions(project)
      .then((s) => setSessions(s))
      .catch(() => {});
  }, [project]);

  const done = useCallback(
    (s?: Sessions) => {
      setBusy(false);
      setOpen(false);
      if (s) {
        setSessions(s);
        onChange();
      }
    },
    [onChange]
  );

  const roles = sessions?.roles || [];
  const active = sessions?.open || [];
  if (active.length > 0) {
    const until = active.map((o) => o.expiresAt).sort()[0];
    return (
      <span className="assume-role-active">
        <span className="assume-role-tag">
          {active[0].role} · {timeLeft(until)} <Translation>left</Translation>
        </span>
        <Button
          size="small"
          warning
          loading={busy}
          onClick={() => {
            setBusy(true);
            endSessions(project).then(done, () => setBusy(false));
          }}
        >
          <Translation>End</Translation>
        </Button>
      </span>
    );
  }
  if (roles.length === 0) {
    return null;
  }
  const picked = roles.find((r) => r.name === role) || (roles.length === 1 ? roles[0] : undefined);
  const max = minutes(picked?.maxDuration);
  const allowed = durations.filter((d) => !max || minutes(d) <= max);
  return (
    <>
      <Button size="small" onClick={() => setOpen(true)}>
        <Translation>Assume role</Translation>
      </Button>
      <Dialog
        v2
        visible={open}
        title={<Translation>Assume role</Translation>}
        locale={locale().Dialog}
        onClose={() => setOpen(false)}
        okProps={{ loading: busy, disabled: !picked || (picked.requireReason && !reason) }}
        onOk={() => {
          if (!picked) {
            return;
          }
          setBusy(true);
          assumeRole(project, {
            role: picked.name,
            duration: allowed.includes(duration) ? duration : allowed[0],
            reason,
          }).then(done, () => setBusy(false));
        }}
        onCancel={() => setOpen(false)}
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
};
