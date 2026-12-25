import { Link } from 'dva/router';
import React, { useState } from 'react';
import { AiOutlineDown, AiOutlineRight } from 'react-icons/ai';

import { listPlanes } from '../../api/clusterInfra';
import { PropertyList } from '../../components/RowList';
import { StatusBadge } from '../../components/StatusBadge';
import type { Tone } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import { ago } from '../Operations/model';
import { firingState, inOrder, namespaceOf, planeTone, placeLink, versionOf } from './model';
import { Badge, Loaded, PlaneGraph, t, Tag } from './shared';
import type { BlueprintPlane, ClusterPlaneStatus, FleetCluster, Plane, SourceStatus } from './types';

const sourceState = (s: SourceStatus): { tone: Tone; label: string } => {
  if (s.message) {
    return { tone: 'unhealthy', label: 'Not Readable' };
  }
  return { tone: 'healthy', label: 'Up to Date' };
};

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
          {s.message || (s.readAt && `${t('Last updated')} ${ago(s.readAt)}`)}
        </span>
      </div>
    ))}
  </>
);

// Detail is all there is of a plane on a cluster: what it is made of, what it gave, what it read and what it starts.
const Detail = ({ c, p, of }: { c: FleetCluster; p: ClusterPlaneStatus; of?: Plane }) => {
  const components = of?.revisions.find((r) => r.name === p.revision)?.spec.components || [];
  const triggers = (c.status.triggers || []).filter((x) => x.plane === p.name);
  const link = placeLink({ name: c.metadata.name, kind: c.kind }, c.metadata.namespace);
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

const Row = (props: {
  c: FleetCluster;
  p: ClusterPlaneStatus;
  at?: BlueprintPlane;
  of?: Plane;
  open: boolean;
  onToggle: () => void;
}) => {
  const { c, p, at, of, open } = props;
  const newer = of?.latest && of.latest !== p.revision;
  return (
    <div className={`row-list-row ${open ? 'expanded' : ''}`} data-plane={p.name}>
      <div className="row-list-main">
        <span className="row-list-chevron" onClick={props.onToggle}>
          {open ? <AiOutlineDown /> : <AiOutlineRight />}
        </span>
        <Link
          className="row-list-title"
          to={`${placeLink({ name: c.metadata.name, kind: c.kind }, c.metadata.namespace)}/planes/${p.name}`}
        >
          {p.name}
        </Link>
        <span>
          {versionOf(p.revision)}
          {newer && <Tag>{`${t('Newest')}: ${versionOf(of!.latest)}`}</Tag>}
        </span>
        <span>
          <StatusBadge tone={planeTone[p.phase]} label={p.phase} />
        </span>
        <span>{(at?.dependsOn || []).join(', ') || none}</span>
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
            {['', 'Plane', 'Version', 'Status', 'After', 'Message'].map((h) => (
              <span key={h}>{h && <Translation>{h}</Translation>}</span>
            ))}
          </div>
          {status.map((p) => (
            <Row
              key={p.name}
              c={c}
              p={p}
              at={at(p.name)}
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

// PlanesSummary is how many of a cluster's planes are healthy, and which are not.
export const PlanesSummary = ({ c }: { c: FleetCluster }) => {
  const all = c.status.planes || [];
  if (!all.length) {
    return <Empty c={c} />;
  }
  const others = all.filter((p) => p.phase !== 'Healthy');
  return (
    <div className="op-panel ci-planes-summary">
      <span>
        <strong>{all.length - others.length}</strong> {t('of')} {all.length} {t('Healthy')}
      </span>
      {others.map((p) => (
        <span key={p.name} className="ci-part-row">
          <StatusBadge tone={planeTone[p.phase]} label={p.phase} />
          <strong>{p.name}</strong>
          <span className="row-list-type">{p.message}</span>
        </span>
      ))}
    </div>
  );
};
