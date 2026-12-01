import React from 'react';

import type { AddonPlanDiff, AddonRenderDrift, AddonScenario } from '@velaux/data';
import { StatusBadge } from '../../../../components/StatusBadge';
import type { Tone } from '../../../../components/StatusBadge';
import { Translation } from '../../../../components/Translation';
import i18n from '../../../../i18n';
import { scenarioName, triggerText } from '../../../../utils/addonDrift';

import '../plan/index.less';

type Change = { title: string; key: keyof AddonPlanDiff; label: string; tone: Tone };

// changes are a plan difference's rows, in the order the plan card shows them.
const changes: Change[] = [
  { title: 'Scenarios', key: 'scenariosOn', label: 'On', tone: 'healthy' },
  { title: 'Scenarios', key: 'scenariosOff', label: 'Off', tone: 'progressing' },
  { title: 'Addons', key: 'dependenciesAdded', label: 'Install', tone: 'healthy' },
  { title: 'Addons', key: 'dependenciesLeftOut', label: 'Left out', tone: 'progressing' },
  { title: 'API Lines', key: 'crateLinesAdded', label: 'Install', tone: 'healthy' },
  { title: 'API Lines', key: 'crateLinesLeftOut', label: 'Left out', tone: 'progressing' },
  { title: 'Definitions', key: 'definitionsAdded', label: 'Install', tone: 'healthy' },
  { title: 'Definitions', key: 'definitionsLeftOut', label: 'Left out', tone: 'progressing' },
];

const PlanChanges = (props: { plan: AddonPlanDiff; scenarios?: Record<string, AddonScenario> }) => {
  const titles = Array.from(new Set(changes.map((c) => c.title)));
  return (
    <div>
      {titles.map((title) => {
        const rows = changes
          .filter((c) => c.title === title)
          .flatMap((c) =>
            (props.plan[c.key] || []).map((name) => ({
              name: c.title === 'Scenarios' ? scenarioName(name, props.scenarios) : name,
              change: c,
            }))
          );
        if (rows.length === 0) {
          return null;
        }
        return (
          <div className="addon-plan-section" key={title}>
            <div className="addon-plan-title">
              <Translation>{title}</Translation>
            </div>
            {rows.map(({ name, change }) => (
              <div className="addon-plan-row" key={`${change.key}/${name}`}>
                <span className="addon-plan-name">{name}</span>
                <StatusBadge tone={change.tone} label={change.label} />
              </div>
            ))}
          </div>
        );
      })}
    </div>
  );
};

// AddonDriftCard is how the cluster has changed since the addon last rendered,
// and what rendering it again would change. Nothing re-renders on its own.
export const AddonDriftCard = (props: {
  drift?: AddonRenderDrift;
  error?: string;
  scenarios?: Record<string, AddonScenario>;
}) => {
  const { drift, error } = props;
  if (!drift && !error) {
    return null;
  }
  return (
    <div className="addon-plan">
      <div className="addon-plan-header">
        <span className="addon-plan-heading">
          <Translation>Cluster changed since this addon rendered</Translation>
        </span>
        {drift && (
          <StatusBadge
            tone={drift.unmet ? 'failed' : drift.planUnaffected ? 'neutral' : 'suspended'}
            label={drift.unmet ? 'next render fails' : drift.planUnaffected ? 'plan unchanged' : 'plan changes'}
          />
        )}
      </div>
      {error && <div className="addon-plan-error">{error}</div>}
      {drift && (
        <div>
          <div className="addon-plan-section">
            <div className="addon-plan-title">
              <Translation>Changes</Translation>
            </div>
            {drift.changes.map((c) => (
              <div className="addon-plan-row" key={c.fact}>
                <span className="addon-plan-name">{c.fact}</span>
                <span className="addon-plan-detail">
                  {c.from} → {c.to}
                </span>
              </div>
            ))}
          </div>
          {drift.unmet && (
            <div className="addon-plan-section">
              <div className="addon-plan-title">
                <Translation>Requirements</Translation>
              </div>
              <div className="addon-plan-row">
                <span className="addon-plan-name">{drift.unmet}</span>
                <StatusBadge tone="failed" label="Incompatible" />
              </div>
            </div>
          )}
          {drift.plan && <PlanChanges plan={drift.plan} scenarios={props.scenarios} />}
          {drift.planUnknown && <div className="addon-plan-checked">{drift.planUnknown}</div>}
          {drift.appliesAt.length > 0 && (
            <div className="addon-plan-checked">
              <Translation>Applies at</Translation>: {drift.appliesAt.map((t) => i18n.t(triggerText(t))).join('; ')}
            </div>
          )}
        </div>
      )}
    </div>
  );
};
