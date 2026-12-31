import React from 'react';

import type { PublishedTemplate, TemplateDefinition } from '../../api/appTemplate';
import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { sentence } from '../Library/library';
import { kindOf } from './templates';

// Definitions are the definitions a version uses, at the versions it is held to.
export const Definitions = (props: { definitions: TemplateDefinition[] }) => (
  <div className="app-templates-definitions">
    {props.definitions.map((d) => (
      <div key={`${d.kind}/${d.type}`}>
        <span className="row-list-muted">
          <Translation>{kindOf(d)}</Translation>
        </span>
        <code className="row-list-code">{d.type}</code>
        <span>{d.version}</span>
        {d.changed && (
          <StatusBadge
            tone={d.gone ? 'failed' : 'suspended'}
            label={d.gone ? 'Removed' : 'Changed'}
            title={d.now && i18n.t('This hub has {{version}} now', { version: d.now }).toString()}
          />
        )}
      </div>
    ))}
  </div>
);

// TemplateState is whether a template is published, whether the version last sent was, and whether what it uses has changed.
export const TemplateState = (props: { template: PublishedTemplate }) => {
  const { version, problem, changed } = props.template;
  if (problem) {
    return <StatusBadge tone="failed" label={version ? 'Latest Refused' : 'Refused'} title={sentence(problem)} />;
  }
  if (!version) {
    return <StatusBadge tone="progressing" label="Publishing" />;
  }
  return changed ? <StatusBadge tone="suspended" label="Definitions Changed" /> : null;
};

// installsOf says how many applications a template has, and how many could move up.
export const installsOf = (installs: { total: number; behind: number }): string =>
  installs.behind
    ? i18n.t('{{total}} ({{behind}} on an older version)', { total: installs.total, behind: installs.behind }).toString()
    : String(installs.total);
