import { Link } from 'dva/router';
import React from 'react';
import { AiOutlineThunderbolt } from 'react-icons/ai';

import { RelativeTime } from '../../../../components/RelativeTime';
import { StatusBadge } from '../../../../components/StatusBadge';
import { Translation } from '../../../../components/Translation';
import type { ApplicationTrigger } from '@velaux/data';
import { actionSummary, sourceSummary } from '../../../../utils/appTrigger';
import { firingResult, triggerOverview } from '../../../../utils/triggerStatus';
import type { EnvironmentStatus } from '../../../ApplicationList/components/AppStatus/health';
import './index.less';

type Props = {
  appName: string;
  triggers: ApplicationTrigger[];
  statuses: EnvironmentStatus[];
  // to is where the triggers are changed, the Triggers tab when not given.
  to?: string;
};

// TriggerOverviewList is the overview's short read of the application's
// triggers: what fires each and what it does, and its latest firing in any
// environment. Each links to where it is changed; how a trigger ran in one
// environment is on that environment's status page.
const TriggerOverviewList = ({ appName, triggers, statuses, to }: Props) => {
  const overview = triggerOverview(
    triggers.map((t) => t.name),
    statuses
  );
  return (
    <div className="trigger-overview">
      {triggers.map((t, i) => {
        const o = overview[i];
        const result = firingResult(o.lastResult);
        return (
          <Link key={t.name} className="trigger-overview-row" to={to || `/applications/${appName}/config/triggers`}>
            <AiOutlineThunderbolt className="trigger-overview-icon" />
            <span className="trigger-overview-name">{t.name}</span>
            <span className="trigger-overview-what">
              {sourceSummary(t)} <span className="trigger-overview-arrow">→</span> <code>{actionSummary(t)}</code>
            </span>
            <span className="trigger-overview-last">
              {t.suspend ? (
                <StatusBadge tone="suspended" label="Suspended" />
              ) : o.lastFired ? (
                <>
                  <StatusBadge tone={result.tone} label={result.label} />
                  <RelativeTime time={o.lastFired} />
                  {statuses.length > 1 && <span className="trigger-overview-env">{o.lastEnv}</span>}
                </>
              ) : (
                <span className="trigger-overview-muted">
                  <Translation>Not fired yet</Translation>
                </span>
              )}
              {o.failing.length > 0 && o.lastResult !== 'Failed' && (
                <StatusBadge tone="failed" label="Failed" title={o.failing.join(', ')} />
              )}
            </span>
          </Link>
        );
      })}
    </div>
  );
};

export default TriggerOverviewList;
