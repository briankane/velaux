import { Link } from 'dva/router';
import React from 'react';

import type { ComponentPlacement } from '@velaux/data';
import '../../../../components/RowList';
import { StatusBadge } from '../../../../components/StatusBadge';
import { Translation } from '../../../../components/Translation';
import i18n from '../../../../i18n';
import { placementNote, placementState } from '../../../../utils/placement';
import './index.less';

const Clusters = ({ of, link }: { of: string[]; link: boolean }) => (
  <span>
    {of.map((name, i) => (
      <React.Fragment key={name}>
        {i > 0 && ', '}
        {link && name !== 'local' ? <Link to={`/clusters/${name}`}>{name}</Link> : name === 'local' ? 'Local' : name}
      </React.Fragment>
    ))}
    {!of.length && <span className="row-list-muted">-</span>}
  </span>
);

// PlacementList is the clusters that the application's topologies chose for each component.
const PlacementList = (props: { placements: ComponentPlacement[]; link: boolean }) => (
  <div className="row-list placement-list">
    <div className="row-list-head">
      {['Component', 'Status', 'Clusters', 'Minimum Clusters', 'Topology'].map((h) => (
        <span key={h}>
          <Translation>{h}</Translation>
        </span>
      ))}
    </div>
    {props.placements.map((p) => {
      const { tone, label, ...counts } = placementState(p);
      const note = placementNote(p);
      return (
        <div key={`${p.topology}/${p.component}`} className="row-list-row" data-placed={p.component}>
          <div className="row-list-main">
            <span className="row-list-title">{p.component}</span>
            <span>
              <StatusBadge tone={tone} label={i18n.t(label, counts).toString()} />
            </span>
            <span className="placement-clusters">
              <Clusters of={p.clusters || []} link={props.link} />
              {note && (
                <span className="row-list-type">{i18n.t(note.text, { clusters: note.clusters }).toString()}</span>
              )}
              {!note && !!p.suitable?.length && (
                <span className="row-list-type">
                  {i18n.t('Chosen from {{count}}', { count: p.suitable.length }).toString()}
                </span>
              )}
            </span>
            <span>{p.minClusters || '-'}</span>
            <span className="row-list-type">{p.topology}</span>
          </div>
        </div>
      );
    })}
  </div>
);

export default PlacementList;
