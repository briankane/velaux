import React, { useState } from 'react';
import { AiOutlineDown, AiOutlineRight, AiOutlineThunderbolt } from 'react-icons/ai';

import '../../../../components/RowList';
import { StatusBadge } from '../../../../components/StatusBadge';
import { Translation } from '../../../../components/Translation';
import type { ApplicationTriggerStatus } from '@velaux/data';
import { momentDate } from '../../../../utils/common';
import { firingResult, observedSummary, triggerState } from '../../../../utils/triggerStatus';
import '../SourceStatusList/index.less';
import './index.less';

const When = (props: { at?: string }) =>
  props.at ? <span>{momentDate(props.at)}</span> : <span className="row-list-muted">-</span>;

// TriggerStatusList is how an environment's triggers run: whether each is
// watching, waiting or suspended, when it last fired and how that went, when a
// schedule fires next, and what a registry source last found. A row expands to
// its last firings.
const TriggerStatusList = (props: { triggers: ApplicationTriggerStatus[] }) => {
  const [open, setOpen] = useState<Record<string, boolean>>({});
  const toggle = (name: string) => setOpen({ ...open, [name]: !open[name] });
  return (
    <div className="row-list trigger-status-list">
      <div className="row-list-head">
        <span />
        <span>
          <Translation>Name</Translation>
        </span>
        <span>
          <Translation>State</Translation>
        </span>
        <span>
          <Translation>Last Fired</Translation>
        </span>
        <span>
          <Translation>Next</Translation>
        </span>
        <span>
          <Translation>Found</Translation>
        </span>
      </div>
      {props.triggers.map((t) => {
        const expanded = !!open[t.name];
        const state = triggerState(t);
        const found = observedSummary(t.observed);
        return (
          <div key={t.name} className={`row-list-row ${expanded ? 'expanded' : ''}`}>
            <div className="row-list-main">
              <span className="row-list-chevron" onClick={() => toggle(t.name)}>
                {expanded ? <AiOutlineDown /> : <AiOutlineRight />}
              </span>
              <span className="row-list-name" onClick={() => toggle(t.name)}>
                <AiOutlineThunderbolt className="row-list-icon" />
                <span className="row-list-title">{t.name}</span>
              </span>
              <span>
                <StatusBadge tone={state.tone} label={state.label} title={t.message} />
              </span>
              <span>
                <When at={t.lastFired} />
              </span>
              <span>
                <When at={t.nextFire} />
              </span>
              <span>
                {found ? <code className="row-list-code">{found}</code> : <span className="row-list-muted">-</span>}
              </span>
            </div>
            {expanded && (
              <div className="row-list-detail">
                {t.message && <p className="row-list-description">{t.message}</p>}
                {t.observed && Object.keys(t.observed).length > 0 && (
                  <>
                    <div className="row-list-detail-title">
                      <Translation>Last found</Translation>
                    </div>
                    <table className="source-status-table">
                      <tbody>
                        {Object.entries(t.observed).map(([k, v]) => (
                          <tr key={k}>
                            <td>
                              <code className="row-list-code">
                                triggers.{t.name}.{k}
                              </code>
                            </td>
                            <td className="source-status-value" title={v}>
                              {v}
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </>
                )}
                <div className="row-list-detail-title trigger-status-history">
                  <Translation>Last firings</Translation>
                </div>
                {(t.history || []).length === 0 ? (
                  <span className="row-list-muted">
                    <Translation>Not fired yet</Translation>
                  </span>
                ) : (
                  <table className="source-status-table">
                    <thead>
                      <tr>
                        <th>
                          <Translation>Time</Translation>
                        </th>
                        <th>
                          <Translation>Result</Translation>
                        </th>
                        <th>
                          <Translation>Message</Translation>
                        </th>
                      </tr>
                    </thead>
                    <tbody>
                      {(t.history || []).map((f, i) => {
                        const r = firingResult(f.result);
                        return (
                          <tr key={`${f.time}-${i}`}>
                            <td>{momentDate(f.time)}</td>
                            <td>
                              <StatusBadge tone={r.tone} label={r.label} />
                            </td>
                            <td>{f.message || <span className="row-list-muted">-</span>}</td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                )}
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
};

export default TriggerStatusList;
