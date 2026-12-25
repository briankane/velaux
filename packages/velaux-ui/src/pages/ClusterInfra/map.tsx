import { Loading } from '@alifd/next';
import React, { useLayoutEffect, useRef, useState } from 'react';

import {
  getClusterMap,
  getFleetMap,
  getSharedMap,
  listClusterResources,
  listSharedResources,
} from '../../api/clusterInfra';
import Empty from '../../components/Empty';
import { GraphFrame } from '../../components/GraphFrame';
import { ListTitle } from '../../components/ListTitle';
import { Translation } from '../../components/Translation';
import { TreeGraph } from '../../components/TreeGraph';
import type { TreeNode } from '../../components/TreeGraph/interface';
import { ProjectContext } from '../../context';
import { ClusterTabs } from './clusters';
import { clusterTree, fleetTree, resourceTree } from './maps';
import { namespaceOf } from './model';
import { Loaded } from './shared';
import type { FleetCluster } from './types';

// MapOf draws a tree of clusters, planes or resources as an application's graphs are drawn.
// It begins as large as fits the page, down to a size its text can still be read at.
export const MapOf = (props: { root: TreeNode; nodesep?: number }) => {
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
    setStart(Math.max(0.5, Math.min(0.9, Math.floor((canvas.clientWidth / (right + 40)) * 10) / 10)));
  }, [start]);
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
              showsDetail={() => false}
              onResourceDetailClick={() => undefined}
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

export const ResourceMapOf = ({ c }: { c: FleetCluster }) => (
  <Loaded
    of={`${c.metadata.name}/resources`}
    load={() =>
      c.kind ? listSharedResources(namespaceOf(c.metadata), c.metadata.name) : listClusterResources(c.metadata.name)
    }
  >
    {({ resources }) =>
      resources.length ? (
        <MapOf root={resourceTree(c, resources)} />
      ) : (
        <Empty message={<Translation>No resources yet</Translation>} />
      )
    }
  </Loaded>
);
