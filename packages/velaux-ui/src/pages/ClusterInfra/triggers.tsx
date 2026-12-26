import { Link } from 'dva/router';
import React, { useState } from 'react';
import { AiOutlineDown, AiOutlineRight } from 'react-icons/ai';

import { Translation } from '../../components/Translation';
import { describeCron } from '../../utils/schedule';
import { operationLink, when } from '../Operations/model';
import { firingState, placed } from './model';
import { Badge, t } from './shared';
import type { FleetCluster, TriggerFiring, TriggerStatus } from './types';

const Heads = ({ of }: { of: string[] }) => (
  <div className="row-list-head">
    {of.map((h, i) => (
      <span key={h || i}>{h && <Translation>{h}</Translation>}</span>
    ))}
  </div>
);

const Firings = ({ c, all }: { c: FleetCluster; all: TriggerFiring[] }) => (
  <div className="row-list ci-firings">
    <Heads of={['Date', 'Status', 'Operation', 'Message']} />
    {all.map((f) => (
      <div className="row-list-row" key={`${f.time}/${f.operation || ''}`} data-firing={f.operation}>
        <div className="row-list-main">
          <span className="row-list-muted">{when(f.time)}</span>
          <span>
            <Badge state={firingState(c, f)} />
          </span>
          <span>
            {f.operation ? (
              // One whose record is no longer kept has no page.
              c.status.operations?.[f.operation] ? (
                <Link to={operationLink({ on: placed(c), env: '' }, f.operation)}>{f.operation}</Link>
              ) : (
                f.operation
              )
            ) : (
              <span className="row-list-muted">-</span>
            )}
          </span>
          <span className={f.result === 'Failed' ? 'op-error' : 'row-list-type'}>{f.message}</span>
        </div>
      </div>
    ))}
  </div>
);

const Trigger = ({ c, x, only }: { c: FleetCluster; x: TriggerStatus; only: boolean }) => {
  const [open, setOpen] = useState(only);
  const last = x.history?.[0];
  return (
    <div className={`row-list-row ${open ? 'expanded' : ''}`} data-trigger={`${x.plane}/${x.name}`}>
      <div className="row-list-main">
        <span className="row-list-chevron" onClick={() => setOpen(!open)}>
          {open ? <AiOutlineDown /> : <AiOutlineRight />}
        </span>
        <span className="row-list-name" onClick={() => setOpen(!open)}>
          <span>
            <span className="row-list-title">{x.name}</span>
          </span>
        </span>
        {!c.kind && <span>{x.plane}</span>}
        {x.schedule ? (
          <span className="ci-stack" title={x.schedule}>
            <span>{describeCron(x.schedule) || x.schedule}</span>
            <span className="row-list-type">{x.timeZone || 'UTC'}</span>
          </span>
        ) : (
          <span className="ci-stack">
            <span>{t('When a resource changes')}</span>
            <span className="row-list-type">{x.watches}</span>
          </span>
        )}
        <span>{x.template}</span>
        <span className="row-list-muted">{x.nextFire ? when(x.nextFire) : '-'}</span>
        {last ? (
          <span className="ci-stack">
            <span>
              <Badge state={firingState(c, last)} />
            </span>
            <span className="row-list-type">{when(last.time)}</span>
          </span>
        ) : (
          <span className="row-list-muted">{t('Never')}</span>
        )}
      </div>
      {x.message && <div className="ci-trigger-message op-error">{x.message}</div>}
      {open && (
        <div className="row-list-detail">
          <div className="row-list-detail-title">
            <Translation>Recent Runs</Translation>
          </div>
          {x.history?.length ? (
            <Firings c={c} all={x.history} />
          ) : (
            <span className="row-list-muted">{t('No runs yet')}</span>
          )}
        </div>
      )}
    </div>
  );
};

// TriggersOf is the Operations that a cluster's planes start there, and what came of the last few times each did.
export const TriggersOf = ({ c, plane }: { c: FleetCluster; plane?: string }) => {
  const all = (c.status.triggers || []).filter((x) => !plane || x.plane === plane);
  if (!all.length) {
    const of = plane ? 'No triggers in this plane' : 'No triggers in this blueprint';
    return <div className="ci-none">{t(c.kind ? 'No triggers' : of)}</div>;
  }
  return (
    <div className={`row-list ci-triggers ${c.kind ? 'of-one' : ''}`}>
      <Heads of={['', 'Trigger', ...(c.kind ? [] : ['Plane']), 'Runs', 'Operation Template', 'Next Run', 'Last Run']} />
      {all.map((x) => (
        <Trigger key={`${x.plane}/${x.name}`} c={c} x={x} only={all.length === 1} />
      ))}
    </div>
  );
};
