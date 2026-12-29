import React from 'react';

import { Heads, t } from './shared';
import type { ClusterData } from './types';

// DataList is the volume claims on each cluster, or that nobody can tell.
export const DataList = ({ of }: { of: ClusterData[] }) => (
  <div className="row-list ci-data">
    <Heads of={['Cluster', 'Volume Claims']} />
    {of.map((d) => (
      <div className="row-list-row" key={d.cluster} data-kept={d.cluster}>
        <div className="row-list-main">
          <span className="row-list-title">{d.cluster}</span>
          <span className="row-list-type" title={d.unknown}>
            {d.unknown ? t('Could not check') : (d.claims || []).join(', ')}
          </span>
        </div>
      </div>
    ))}
  </div>
);
