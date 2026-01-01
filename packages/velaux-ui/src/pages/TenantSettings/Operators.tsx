import { Button, Checkbox, Loading, Message } from '@alifd/next';
import React, { useCallback, useEffect, useState } from 'react';

import { loadOperators, setOperators } from '../../api/tenantSettings';
import type { Impact, TenantOperators } from '../../api/tenantSettings';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';

const t = (s: string) => i18n.t(s).toString();

export const impacts: Array<[Impact, string]> = [
  ['safe', 'Safe'],
  ['disruptive', 'Disruptive'],
  ['irreversible', 'Irreversible'],
];

const roleNames: Record<string, string> = { admin: 'Admin', developer: 'Developer', operator: 'Operator' };

const flip = <T extends string>(list: T[], one: T) =>
  list.includes(one) ? list.filter((x) => x !== one) : [...list, one];

/** Operators is who runs and approves the operations a Tenant's projects are given, or for one project, on which clusters. */
export const Operators = ({ tenant, project }: { tenant: string; project?: string }) => {
  const [was, setWas] = useState<TenantOperators>();
  const [now, setNow] = useState<TenantOperators>();
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  const show = (o: TenantOperators) => {
    setWas(o);
    setNow(o);
  };
  const load = useCallback(() => {
    setNow(undefined);
    loadOperators(tenant, project)
      .then(show)
      .catch((e: any) => setError(e?.Message || t('This could not be read')));
  }, [tenant, project]);
  useEffect(load, [load]);
  if (error) {
    return <div className="tenant-settings-empty">{error}</div>;
  }
  if (!now || !was) {
    return <Loading visible style={{ width: '100%', height: 80 }} />;
  }
  const can = project ? now.canClusters : now.canRoles;
  const frozen = !can || saving;
  const save = () => {
    setSaving(true);
    setOperators(
      tenant,
      project
        ? { project, wasClusters: was.clusters, clusters: now.clusters }
        : { wasRoles: was.roles, roles: now.roles }
    )
      .then((o) => {
        show(o);
        Message.success(t('Saved'));
      })
      .catch((e: any) => Message.error(e?.Message || t('The hub refused the change')))
      .finally(() => setSaving(false));
  };
  const box = (label: string, checked: boolean, change: () => void, last?: boolean) => (
    <Checkbox
      aria-label={label}
      checked={checked}
      disabled={frozen || last}
      onChange={change}
      title={last ? t('At least one role runs operations on a cluster') : undefined}
    />
  );
  const role = (r: string, kind: 'run' | 'approve', i: Impact) =>
    setNow({ ...now, roles: now.roles.map((x) => (x.role === r ? { ...x, [kind]: flip(x[kind], i) } : x)) });
  return (
    <>
      <div className="access-list access-operators">
        <h4>{t(project ? 'Where They May Run Them' : 'Who May Run and Approve Them')}</h4>
        {project ? (
          <table>
            <thead>
              <tr>
                <th>
                  <Translation>Cluster</Translation>
                </th>
                {now.roles.map((r) => (
                  <th key={r.role}>{t(roleNames[r.role] || r.role)}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {(now.clusters || []).map((c) => (
                <tr key={c.name}>
                  <td>{c.name === 'local' ? t('The Hub') : c.name}</td>
                  {now.roles.map((r) => (
                    <td key={r.role}>
                      {box(
                        `${c.name} ${r.role}`,
                        c.roles.includes(r.role),
                        () =>
                          setNow({
                            ...now,
                            clusters: (now.clusters || []).map((x) =>
                              x.name === c.name ? { ...x, roles: flip(x.roles, r.role) } : x
                            ),
                          }),
                        c.roles.length === 1 && c.roles[0] === r.role
                      )}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        ) : (
          <table>
            <thead>
              <tr>
                <th />
                <th colSpan={3}>
                  <Translation>May Run</Translation>
                </th>
                <th colSpan={3} className="next">
                  <Translation>May Approve</Translation>
                </th>
              </tr>
              <tr>
                <th>
                  <Translation>Project Role</Translation>
                </th>
                {(['run', 'approve'] as const).map((kind) =>
                  impacts.map(([i, name]) => (
                    <th key={kind + i} className={kind === 'approve' && i === 'safe' ? 'next' : ''}>
                      {t(name)}
                    </th>
                  ))
                )}
              </tr>
            </thead>
            <tbody>
              {now.roles.map((r) => (
                <tr key={r.role}>
                  <td>{t(roleNames[r.role] || r.role)}</td>
                  {(['run', 'approve'] as const).map((kind) =>
                    impacts.map(([i]) => (
                      <td key={kind + i} className={kind === 'approve' && i === 'safe' ? 'next' : ''}>
                        {box(`${r.role} ${kind} ${i}`, r[kind].includes(i), () => role(r.role, kind, i))}
                      </td>
                    ))
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        )}
        {!project && (
          <p>
            {t('Nobody approves an operation they started, so a project needs a second person who may approve')}
            {!can && `. ${t('Set by whoever is above this Tenant')}`}
          </p>
        )}
      </div>
      {can && (
        <div className="access-save">
          <span />
          <Button disabled={now === was || saving} onClick={() => setNow(was)}>
            <Translation>Discard</Translation>
          </Button>
          <Button type="primary" disabled={now === was} loading={saving} onClick={save}>
            <Translation>Save</Translation>
          </Button>
        </div>
      )}
    </>
  );
};
