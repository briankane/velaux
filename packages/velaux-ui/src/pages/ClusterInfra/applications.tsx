import { Input, Select } from '@alifd/next';
import { Link } from 'dva/router';
import React, { useState } from 'react';

import { listClusterApplications } from '../../api/clusterInfra';
import { StatusBadge } from '../../components/StatusBadge';
import type { Tone } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import { ago } from '../Operations/model';
import { clusterLink } from './model';
import { Loaded, t } from './shared';
import type { ClusterApplication, FleetCluster } from './types';

const tones: Record<ClusterApplication['health'], Tone> = {
  Healthy: 'healthy',
  Unhealthy: 'unhealthy',
  Progressing: 'progressing',
  Unknown: 'neutral',
};

const Row = ({ a }: { a: ClusterApplication }) => (
  <div className="row-list-row" data-application={a.name}>
    <div className="row-list-main">
      <span className="ci-stack">
        <Link className="row-list-title" to={`/applications/${a.name}`}>
          {a.alias || a.name}
        </Link>
        <span className="row-list-type">{a.project}</span>
      </span>
      <span>
        <StatusBadge tone={tones[a.health]} label={t(a.health)} />
      </span>
      <span>{a.env}</span>
      <span className="ci-stack">
        <span>{a.components.map((c) => c.name).join(', ')}</span>
        {a.components
          .filter((c) => c.message)
          .map((c) => (
            <span key={c.name} className="op-error">
              {c.name}: {c.message}
            </span>
          ))}
      </span>
      <span className="op-chips">
        {a.alsoOn.map((c) => (
          <Link key={c} className="ci-tag" to={clusterLink(c)}>
            {c}
          </Link>
        ))}
        {!a.alsoOn.length && <span className="row-list-muted">{t('Only Here')}</span>}
      </span>
      <span className="row-list-muted">{ago(a.deployedAt)}</span>
    </div>
  </div>
);

const every = '';

// ApplicationsOf is the applications that have something on a cluster, of those the person may see.
export const ApplicationsOf = ({ c }: { c: FleetCluster }) => {
  const [query, setQuery] = useState('');
  const [health, setHealth] = useState(every);
  const [project, setProject] = useState(every);
  return (
    <Loaded of={`${c.metadata.name}/applications`} load={() => listClusterApplications(c.metadata.name)}>
      {({ applications, hidden }) => {
        const choices = (all: string, of: string[]) => [
          { value: every, label: t(all) },
          ...Array.from(new Set(of)).map((x) => ({ value: x, label: t(x) })),
        ];
        const shown = applications.filter(
          (a) =>
            [a.name, a.alias].some((x) => (x || '').includes(query)) &&
            (!health || a.health === health) &&
            (!project || a.project === project)
        );
        const more = !!hidden && (
          <div className="ci-hidden row-list-muted">
            {t('Applications outside your projects')}: {hidden}
          </div>
        );
        if (!applications.length) {
          return (
            <>
              <div className="ci-none">{t('No applications from your projects on this cluster')}</div>
              {more}
            </>
          );
        }
        return (
          <>
            <div className="app-tab-toolbar ci-toolbar">
              <Input hasClear placeholder={t('Search')} value={query} onChange={(v: string) => setQuery(v)} />
              <Select
                value={health}
                dataSource={choices(
                  'All Statuses',
                  applications.map((a) => a.health)
                )}
                onChange={(v: string) => setHealth(v)}
                aria-label="Status"
              />
              <Select
                value={project}
                dataSource={choices(
                  'All Projects',
                  applications.map((a) => a.project)
                )}
                onChange={(v: string) => setProject(v)}
                aria-label="Project"
              />
            </div>
            <div className="row-list ci-applications">
              <div className="row-list-head">
                {['Application', 'Status', 'Environment', 'Components Here', 'Also On', 'Deployed'].map((h) => (
                  <span key={h}>
                    <Translation>{h}</Translation>
                  </span>
                ))}
              </div>
              {shown.map((a) => (
                <Row key={`${a.name}/${a.env}`} a={a} />
              ))}
            </div>
            {more}
          </>
        );
      }}
    </Loaded>
  );
};
