import { Loading, Message } from '@alifd/next';
import React, { useMemo, useState } from 'react';
import { AiOutlineLock } from 'react-icons/ai';

import { setPrivate } from '../../api/tenantSettings';
import type { Readable, TenantReadables } from '../../api/tenantSettings';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';

const t = (s: string) => i18n.t(s).toString();

const kindLabels: Record<string, string> = { ConfigTemplate: 'Config Template', Project: 'Everything in a Project' };

const reading = (r: Readable) => (r.use ? 'Reads and Changes' : 'Reads');

/** Readables lists what is read from elsewhere, by who holds it, with a switch for what this Tenant holds itself. */
export const Readables = (props: {
  tenant: string;
  data?: TenantReadables;
  query: string;
  onChange: (d: TenantReadables) => void;
}) => {
  const { data, tenant, onChange } = props;
  const [saving, setSaving] = useState(false);
  const groups = useMemo(() => {
    const q = props.query.trim().toLowerCase();
    const by = new Map<string, Readable[]>();
    (data?.items || [])
      .filter(
        (r) => !q || `${r.name} ${r.alias || ''} ${r.kind} ${r.template || ''} ${r.from}`.toLowerCase().includes(q)
      )
      .forEach((r) => by.set(r.from, [...(by.get(r.from) || []), r]));
    const own = (rs: Readable[]) => (rs[0].own ? 0 : 1);
    return Array.from(by).sort((a, b) => own(a[1]) - own(b[1]) || a[0].localeCompare(b[0]));
  }, [data, props.query]);

  const set = (r: Readable, hide: boolean) => {
    setSaving(true);
    setPrivate(tenant, { kind: r.kind, name: r.name, private: hide })
      .then((d) => {
        onChange(d);
        Message.success(t('Saved'));
      })
      .catch((e: any) => Message.error(e?.Message || t('The hub refused the change')))
      .finally(() => setSaving(false));
  };

  if (!data) {
    return <Loading visible style={{ width: '100%', minHeight: 80 }} />;
  }
  return (
    <>
      {groups.map(([from, items]) => (
        <React.Fragment key={from}>
          <div className="access-row">
            <span className="access-name">
              {from}
              <small>{items[0].namespace}</small>
            </span>
          </div>
          {items.map((r) => (
            <div className="access-row child" key={`${r.kind}/${r.name}`}>
              <span className="access-name">
                {r.name === '*' ? t('All of Them') : r.alias || r.name}
                <small>
                  {t(kindLabels[r.kind] || r.kind)}
                  {r.template ? `, ${r.template}` : ''}
                </small>
              </span>
              {r.own && data.canShare ? (
                <span className="access-choice">
                  <button
                    type="button"
                    className={r.private ? 'on notAllowed' : ''}
                    disabled={saving}
                    onClick={() => !r.private && set(r, true)}
                  >
                    <Translation>Private</Translation>
                  </button>
                  <button
                    type="button"
                    className={r.private ? '' : 'on given'}
                    disabled={saving}
                    onClick={() => r.private && set(r, false)}
                  >
                    <Translation>Shared with All</Translation>
                  </button>
                </span>
              ) : (
                <span className="access-fixed">
                  {r.private ? <AiOutlineLock size={13} /> : null}
                  {t(r.private ? 'Private' : reading(r))}
                </span>
              )}
            </div>
          ))}
        </React.Fragment>
      ))}
      {groups.length === 0 && (
        <div className="access-row">
          <Translation>Nothing is read from elsewhere</Translation>
        </div>
      )}
    </>
  );
};
