import { Button, Input, Message, Select } from '@alifd/next';
import React, { useCallback, useEffect, useState } from 'react';

import type { Sessions } from '../../api/sessions';
import { assumeRole, endSessions, loadSessions } from '../../api/sessions';
import { momentDate } from '../../utils/common';
import { Translation } from '../Translation';
import './index.less';

type Props = {
  project: string;
  /** onChange runs once a session opens or ends, so the page reloads what the person may do. */
  onChange: () => void;
};

const durations = ['15m', '30m', '1h', '4h'];

/** SessionBar lets a person assume a project role, where the project's Tenant gives members no standing role. */
export const SessionBar = ({ project, onChange }: Props) => {
  const [sessions, setSessions] = useState<Sessions>();
  const [role, setRole] = useState<string>();
  const [duration, setDuration] = useState('30m');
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
      if (s) {
        setSessions(s);
        onChange();
      }
    },
    [onChange]
  );

  if (!sessions || sessions.standingGrants) {
    return null;
  }
  const open = sessions.open || [];
  const roles = sessions.roles || [];
  const picked = roles.find((r) => r.name === role);
  if (open.length > 0) {
    const until = open.map((o) => o.expiresAt).sort()[0];
    return (
      <Message type="success" className="session-bar">
        <Translation>Working as</Translation> <strong>{open[0].role}</strong> <Translation>in</Translation>{' '}
        {open.map((o) => o.namespace).join(', ')}, <Translation>until</Translation> {momentDate(until)}
        <Button
          size="small"
          warning
          loading={busy}
          className="session-bar-action"
          onClick={() => {
            setBusy(true);
            endSessions(project).then(done, () => setBusy(false));
          }}
        >
          <Translation>End session</Translation>
        </Button>
      </Message>
    );
  }
  return (
    <Message type="notice" className="session-bar">
      {roles.length === 0 ? (
        <Translation>This project gives no standing roles, and you may assume none of its roles.</Translation>
      ) : (
        <span className="session-bar-form">
          <Translation>This project gives no standing roles. Assume one to work in it:</Translation>
          <Select
            size="small"
            style={{ width: 200 }}
            value={role}
            placeholder="Role"
            onChange={(v: string) => setRole(v)}
            dataSource={roles.map((r) => ({ value: r.name, label: r.role ? `${r.name} (${r.role})` : r.name }))}
          />
          <Select
            size="small"
            style={{ width: 110 }}
            value={duration}
            onChange={(v: string) => setDuration(v)}
            dataSource={durations.map((d) => ({ value: d, label: `for ${d}` }))}
          />
          {picked?.requireReason && (
            <Input size="small" style={{ width: 220 }} placeholder="Reason" value={reason} onChange={(v: string) => setReason(v)} />
          )}
          <Button
            size="small"
            type="primary"
            loading={busy}
            disabled={!role || (picked?.requireReason && !reason)}
            onClick={() => {
              if (!role) {
                return;
              }
              setBusy(true);
              assumeRole(project, { role, duration, reason }).then(done, () => setBusy(false));
            }}
          >
            <Translation>Assume</Translation>
          </Button>
        </span>
      )}
    </Message>
  );
};
