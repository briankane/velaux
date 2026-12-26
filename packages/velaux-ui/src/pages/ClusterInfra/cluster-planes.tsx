import { Link } from 'dva/router';
import React, { useState } from 'react';
import { AiOutlineDown, AiOutlineRight } from 'react-icons/ai';

import { listPlanes } from '../../api/clusterInfra';
import { PropertyList } from '../../components/RowList';
import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import { ago } from '../Operations/model';
import {
  clusterLink,
  firingState,
  inOrder,
  namespaceOf,
  planeTone,
  sourceState,
  stageLabel,
  stageOf,
  versionOf,
} from './model';
import { Badge, Heads, Loaded, PlaneGraph, t, Tag } from './shared';
import type { ClusterPlaneStatus, FleetCluster, Plane } from './types';

const Part = (props: { title: string; aside?: React.ReactNode; children: React.ReactNode }) => (
  <div className="ci-part">
    <div className="row-list-detail-title">
      <Translation>{props.title}</Translation> {props.aside}
    </div>
    {props.children}
  </div>
);

const none = <span className="row-list-muted">-</span>;

export const SourcesOf = ({ p }: { p: ClusterPlaneStatus }) => (
  <>
    {(p.sources || []).map((s) => (
      <div className="ci-part-row" key={s.name} data-source={s.name}>
        <strong>{s.name}</strong>
        <Badge state={sourceState(s)} />
        <span className={s.message ? 'op-error' : 'row-list-type'}>
          {s.message ||
            [
              s.readAt && `${t('Last updated')} ${ago(s.readAt)}`,
              s.updateAvailable && t('Applied when the plane next runs'),
            ]
              .filter(Boolean)
              .join(' · ')}
        </span>
      </div>
    ))}
  </>
);

// Detail is all there is of a plane on a cluster: what it is made of, what it gave, what it read and what it starts.
const Detail = ({ c, p, of }: { c: FleetCluster; p: ClusterPlaneStatus; of?: Plane }) => {
  const components = of?.revisions.find((r) => r.name === p.revision)?.spec.components || [];
  const triggers = (c.status.triggers || []).filter((x) => x.plane === p.name);
  const link = clusterLink(c.metadata.name);
  return (
    <div className="row-list-detail ci-plane-detail">
      <Part title="Components">
        {components.map((x) => {
          const phase = p.components?.find((y) => y.name === x.name)?.phase;
          return (
            <div className="ci-part-row" key={x.name}>
              <strong>{x.name}</strong>
              {phase && <StatusBadge tone={planeTone[phase]} label={phase} />}
              <span className="row-list-type">{x.type}</span>
            </div>
          );
        })}
        {!components.length && none}
      </Part>
      <Part title="Outputs">{p.outputs ? <PropertyList properties={p.outputs} /> : none}</Part>
      <Part title="Sources">
        <SourcesOf p={p} />
        {!p.sources?.length && none}
      </Part>
      <Part title="Triggers" aside={!!triggers.length && <Link to={`${link}/triggers`}>{t('View Triggers')}</Link>}>
        {triggers.map((x) => (
          <div className="ci-part-row" key={x.name}>
            <strong>{x.name}</strong>
            {x.history?.[0] ? (
              <>
                <Badge state={firingState(c, x.history[0])} />
                <span className="row-list-type">{ago(x.history[0].time)}</span>
              </>
            ) : (
              <span className="row-list-muted">{t('No runs yet')}</span>
            )}
          </div>
        ))}
        {!triggers.length && none}
      </Part>
    </div>
  );
};

const Row = (props: { c: FleetCluster; p: ClusterPlaneStatus; of?: Plane; open: boolean; onToggle: () => void }) => {
  const { c, p, of, open } = props;
  const newer = of?.latest && of.latest !== p.revision;
  return (
    <div className={`row-list-row ${open ? 'expanded' : ''}`} data-plane={p.name}>
      <div className="row-list-main">
        <span className="row-list-chevron" onClick={props.onToggle}>
          {open ? <AiOutlineDown /> : <AiOutlineRight />}
        </span>
        <Link className="row-list-title" to={`${clusterLink(c.metadata.name)}/planes/${p.name}`}>
          {p.name}
        </Link>
        <span className="row-list-type">{t(stageLabel[stageOf(p)])}</span>
        <span>
          {versionOf(p.revision)}
          {newer && <Tag>{`${t('Latest')}: ${versionOf(of!.latest)}`}</Tag>}
        </span>
        <span>
          <StatusBadge tone={planeTone[p.phase]} label={p.phase} />
        </span>
        <span className={p.phase === 'Degraded' || p.phase === 'Failed' ? 'op-error' : 'row-list-type'}>
          {p.message}
        </span>
      </div>
      {open && <Detail c={c} p={p} of={of} />}
    </div>
  );
};

const Empty = ({ c }: { c: FleetCluster }) => (
  <div className="ci-none">{t(c.spec.blueprintRef ? 'Blueprint not installed yet' : 'No blueprint assigned')}</div>
);

// PlanesOf is what a cluster's blueprint set up there, plane by plane.
export const PlanesOf = ({ c }: { c: FleetCluster }) => {
  const [picked, setPicked] = useState<string>();
  const planes = c.blueprint?.planes || [];
  const at = (name: string) => planes.find((p) => p.name === name);
  const status = inOrder(c.status.planes || [], (p) => at(p.name)?.dependsOn || []);
  const toggle = (name: string) => setPicked(name === picked ? undefined : name);
  if (!status.length) {
    return <Empty c={c} />;
  }
  return (
    <Loaded of={`${c.metadata.name}/planes`} load={listPlanes}>
      {({ planes: all }) => (
        <div className="row-list ci-planes">
          {!!planes.length && <PlaneGraph planes={planes} status={c.status.planes} selected={picked} onPick={toggle} />}
          <div className="row-list-head">
            {['', 'Plane', 'Plane Stage', 'Version', 'Status', 'Message'].map((h) => (
              <span key={h}>{h && <Translation>{h}</Translation>}</span>
            ))}
          </div>
          {status.map((p) => (
            <Row
              key={p.name}
              c={c}
              p={p}
              of={all.find(
                (x) =>
                  x.metadata.name === (at(p.name)?.ref.name || p.name) &&
                  namespaceOf(x.metadata) === namespaceOf(c.metadata)
              )}
              open={p.name === picked}
              onToggle={() => toggle(p.name)}
            />
          ))}
        </div>
      )}
    </Loaded>
  );
};

// PlanesSummary is each of a cluster's planes, with what it gave.
export const PlanesSummary = ({ c }: { c: FleetCluster }) => {
  const after = new Map((c.blueprint?.planes || []).map((p) => [p.name, p.dependsOn || []]));
  const planes = inOrder(c.status.planes || [], (p) => after.get(p.name) || []);
  if (!planes.length) {
    return <Empty c={c} />;
  }
  return (
    <div className="row-list ci-planes-summary-list">
      <Heads of={['Plane', 'Plane Stage', 'Status', 'Version', 'Outputs']} />
      {planes.map((p) => (
        <div className="row-list-row" key={p.name} data-plane={p.name}>
          <div className="row-list-main">
            <Link className="row-list-title" to={`${clusterLink(c.metadata.name)}/planes/${p.name}`}>
              {p.name}
            </Link>
            <span className="row-list-type">{t(stageLabel[stageOf(p)])}</span>
            <span>
              <StatusBadge tone={planeTone[p.phase]} label={p.phase} title={p.message} />
            </span>
            <span className="row-list-type">{versionOf(p.revision)}</span>
            {p.outputs ? (
              <span className="row-list-code">
                {Object.entries(p.outputs)
                  .map(([k, v]) => `${k}: ${v}`)
                  .join(', ')}
              </span>
            ) : (
              none
            )}
          </div>
        </div>
      ))}
    </div>
  );
};
