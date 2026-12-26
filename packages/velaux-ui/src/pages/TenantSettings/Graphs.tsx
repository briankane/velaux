import { Loading } from '@alifd/next';
import React, { useEffect, useMemo, useState } from 'react';

import { loadTenantGraph, loadTenantResources } from '../../api/tenantSettings';
import Empty from '../../components/Empty';
import { GraphFrame } from '../../components/GraphFrame';
import { TreeGraph } from '../../components/TreeGraph';
import type { TreeNode } from '../../components/TreeGraph/interface';
import { ProjectContext } from '../../context';
import i18n from '../../i18n';
import { hubBase } from '../../utils/hubBase';
import { planeTree, resourceTree } from '../../utils/tenantGraph';
import type { ProjectResource } from '../../utils/tenantGraph';
import { ShowResource } from '../ApplicationStatus/components/ApplicationGraph/resource-show';

const t = (s: string) => i18n.t(s).toString();

const graphPath = (tenant: string) =>
  `${hubBase()}/tenants/${encodeURIComponent(tenant)}/tenant-settings/tenant-graph`;

/** TenantGraphs draws what the Platform set up for a Tenant as an application's graphs are: its planes in each place, or
 * the resources they made. */
export const TenantGraphs = ({ tenant, alias, type }: { tenant: string; alias: string; type: 'planes' | 'resources' }) => {
  const [root, setRoot] = useState<TreeNode>();
  const [error, setError] = useState('');
  const [all, setAll] = useState(false);
  const [shown, setShown] = useState<ProjectResource>();
  useEffect(() => {
    let left = false;
    setRoot(undefined);
    setError('');
    const read =
      type === 'planes'
        ? loadTenantGraph(tenant).then((g) => planeTree(g, graphPath))
        : loadTenantResources(tenant).then((r) => {
            setAll(!!r.all);
            return resourceTree(alias, r.resources);
          });
    read
      .then((n) => !left && setRoot(n))
      .catch((e: any) => !left && setError(e?.Message || t('This could not be read')));
    return () => {
      left = true;
    };
  }, [tenant, alias, type]);
  const empty = useMemo(() => root && !root.leafNodes?.length, [root]);
  if (error) {
    return <div className="tenant-settings-empty">{error}</div>;
  }
  if (empty) {
    return <Empty message={t('The Platform has set nothing up for this Tenant')} />;
  }
  return (
    <Loading visible={!root} style={{ width: '100%', minHeight: 200 }}>
      {root && (
        <GraphFrame start={0.8}>
          {(zoom) => (
            <ProjectContext.Provider value="">
              <TreeGraph
                node={root}
                zoom={zoom}
                appName=""
                envName=""
                nodesep={24}
                showsDetail={(r) => all || !!(r as ProjectResource).project}
                onResourceDetailClick={(r) => setShown(r as ProjectResource)}
              />
            </ProjectContext.Provider>
          )}
        </GraphFrame>
      )}
      {shown && (
        <ShowResource
          project={all ? '' : shown.project || ''}
          resource={shown}
          onClose={() => setShown(undefined)}
        />
      )}
    </Loading>
  );
};
