import { Button, Checkbox } from '@alifd/next';
import React, { useState } from 'react';
import { AiOutlineDown, AiOutlineRight } from 'react-icons/ai';

import type { TenantRule } from '../../api/tenantSettings';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { ruleLines, ruleSummary, ruleTitle } from '../../utils/platformRules';

const t = (s: string) => i18n.t(s).toString();

/** ruleId tells a rule from one of the other kind with its name. */
export const ruleId = (r: TenantRule) => `${r.kind}/${r.name}`;

/** Rules ticks which of the Platform's rules are taken. One tick is one rule, with what it allows listed under it. */
export const Rules = (props: {
  tenant: string;
  rules: TenantRule[];
  taken: string[];
  query: string;
  frozen: boolean;
  onChange: (taken: string[]) => void;
}) => {
  const { tenant, taken, frozen, onChange } = props;
  const [open, setOpen] = useState<Record<string, boolean>>({});
  const q = props.query.trim().toLowerCase();
  const text = (r: TenantRule) =>
    `${r.name} ${r.title || ''} ${ruleLines(r, tenant)
      .map((l) => l.text)
      .join(' ')}`.toLowerCase();
  const shown = props.rules.filter((r) => !q || text(r).includes(q));
  return (
    <>
      {shown.map((r) => {
        const id = ruleId(r);
        return (
          <React.Fragment key={id}>
            <div className="access-row module">
              <Button text className="access-twist" onClick={() => setOpen({ ...open, [id]: !open[id] })}>
                {open[id] ? <AiOutlineDown size={12} /> : <AiOutlineRight size={12} />}
              </Button>
              <Checkbox
                checked={!!r.from || taken.includes(id)}
                disabled={!!r.from || frozen}
                onChange={(v: boolean) => onChange(v ? [...taken, id] : taken.filter((x) => x !== id))}
              >
                {ruleTitle(r)}
              </Checkbox>
              <span className="access-count">{ruleSummary(r)}</span>
              {r.from && <span className="access-from">{`${t('From')} ${r.from}`}</span>}
            </div>
            {open[id] &&
              ruleLines(r, tenant).map((l) => (
                <div className="access-facet nested" key={l.label}>
                  <span className="access-facet-name">{t(l.label)}</span>
                  <span>{l.text}</span>
                </div>
              ))}
          </React.Fragment>
        );
      })}
      {shown.length === 0 && (
        <div className="access-row">
          <Translation>Nothing matches</Translation>
        </div>
      )}
    </>
  );
};
