import { Loading } from '@alifd/next';
import React, { useCallback, useLayoutEffect, useRef, useState } from 'react';

import {
  getClusterMap,
  getFleetMap,
  getPlaneResource,
  getPoolMap,
  getSharedMap,
  listClusterResources,
  listSharedResources,
} from '../../api/clusterInfra';
import Empty from '../../components/Empty';
import { GraphFrame } from '../../components/GraphFrame';
import { ListTitle } from '../../components/ListTitle';
import { Translation } from '../../components/Translation';
import { TreeGraph } from '../../components/TreeGraph';
import type { ResourceTreeNode } from '@velaux/data';
import type { TreeNode } from '../../components/TreeGraph/interface';
import { ProjectContext } from '../../context';
import { ShowResource } from '../ApplicationStatus/components/ApplicationGraph/resource-show';
import { ClusterTabs } from './clusters';
import { clusterTree, fleetTree, poolTree, resourceTree } from './maps';
import { namespaceOf, placed } from './model';
import { Loaded } from './shared';
import type { FleetCluster, Pool } from './types';

// MapOf draws a tree of clusters, planes or resources as an application's graphs are drawn.
// It begins as large as fits the page, down to a size its text can still be read at, or with whole, down to all of it.
export const MapOf = (props: {
  root: TreeNode;
  nodesep?: number;
  whole?: boolean;
  // onDetail opens a resource, and opens says which can be.
  onDetail?: (r: ResourceTreeNode) => void;
  opens?: (r: ResourceTreeNode) => boolean;
}) => {
  const box = useRef<HTMLDivElement>(null);
  const [start, setStart] = useState<number>();
  useLayoutEffect(() => {
    const canvas = box.current?.querySelector<HTMLElement>('.graph-container');
    if (start !== undefined || !canvas) {
      return;
    }
    const { left } = canvas.getBoundingClientRect();
    const nodes = Array.from(canvas.querySelectorAll('.graph-node'));
    const right = Math.max(0, ...nodes.map((n) => n.getBoundingClientRect().right - left));
    const fits = Math.floor((canvas.clientWidth / (right + 80)) * 20) / 20;
    setStart(Math.max(props.whole ? 0.2 : 0.5, Math.min(0.9, fits)));
  }, [start, props.whole]);
  return (
    <div ref={box}>
      <GraphFrame key={start} start={start}>
        {(zoom) => (
          <ProjectContext.Provider value="">
            <TreeGraph
              node={props.root}
              zoom={zoom}
              appName=""
              envName=""
              nodesep={props.nodesep || 24}
              showsDetail={(r) => !!props.opens?.(r)}
              onResourceDetailClick={(r) => props.onDetail?.(r)}
            />
          </ProjectContext.Provider>
        )}
      </GraphFrame>
    </div>
  );
};

// FleetMap is every cluster, and what each gives those that require it.
export const FleetMap = () => (
  <div>
    <ListTitle title="Clusters" />
    <ClusterTabs active="graph" />
    <Loaded of="fleet-map" load={getFleetMap}>
      {(map) =>
        map.clusters.length > 1 ? (
          <MapOf root={fleetTree(map)} />
        ) : (
          <Empty message={<Translation>No clusters yet</Translation>} />
        )
      }
    </Loaded>
  </div>
);

export const ClusterMapOf = ({ c }: { c: FleetCluster }) => (
  <Loaded
    of={`${c.metadata.name}/graph`}
    load={() => (c.kind ? getSharedMap(namespaceOf(c.metadata), c.metadata.name) : getClusterMap(c.metadata.name))}
  >
    {(map) => {
      const root = clusterTree(map, c.metadata.name);
      return root ? <MapOf root={root} nodesep={36} /> : <Loading visible className="op-loading" />;
    }}
  </Loaded>
);

export const PoolMapOf = ({ pool }: { pool: Pool }) => (
  <Loaded
    of={`${namespaceOf(pool.metadata)}/${pool.metadata.name}/graph`}
    load={() => getPoolMap(namespaceOf(pool.metadata), pool.metadata.name)}
  >
    {(map) =>
      pool.status.members?.length ? (
        <MapOf root={poolTree(pool, map)} />
      ) : (
        <Empty message={<Translation>No clusters yet</Translation>} />
      )
    }
  </Loaded>
);

// ResourceMapOf is what the planes of a cluster made there, or only one of them.
export const ResourceMapOf = ({ c, plane }: { c: FleetCluster; plane?: string }) => {
  const [shown, setShown] = useState<ResourceTreeNode>();
  const { of, name, namespace } = placed(c);
  // The panel reads again when this changes, so it does not with each read of the cluster.
  const load = useCallback(
    (r: ResourceTreeNode) => getPlaneResource({ of, name, namespace }, r),
    [of, name, namespace]
  );
  return (
    <>
      <Loaded
        of={`${c.metadata.name}/resources`}
        load={() =>
          c.kind ? listSharedResources(namespaceOf(c.metadata), c.metadata.name) : listClusterResources(c.metadata.name)
        }
      >
        {({ resources: every }) => {
          const resources = every.filter((r) => !plane || r.plane === plane);
          const absent = new Set(resources.filter((r) => r.missing || r.unread).map((r) => r.resourceTree.uid));
          return resources.length ? (
            <MapOf
              root={resourceTree(c, resources, plane)}
              // A Secret has its name and no more.
              opens={(r) => !!r.apiVersion && r.kind !== 'Secret' && !absent.has(r.uid)}
              onDetail={setShown}
            />
          ) : (
            <Empty message={<Translation>No resources yet</Translation>} />
          );
        }}
      </Loaded>
      {shown && <ShowResource project="" resource={shown} load={load} onClose={() => setShown(undefined)} />}
    </>
  );
};
