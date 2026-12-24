import type { ResourceTreeNode } from '@velaux/data';

import type { TenantGraph, TenantResource } from '../api/tenantSettings';
import type { TreeNode } from '../components/TreeGraph/interface';

/** ProjectResource is a resource with the project it is read in, where someone of the Tenant may read it. */
export type ProjectResource = ResourceTreeNode & { project?: string };

/** keyOf is how the graph names a node with no uid. */
const keyOf = (r: ResourceTreeNode) => [r.cluster, r.apiVersion, r.kind, r.namespace, r.name].join('/');

/** planeTree is a Tenant with the Tenants below it and the planes in each place, each after those it waits for. What is set
 * up once is under whose it is, since its planes may put it in any namespace. */
export function planeTree(g: TenantGraph, pathOf: (tenant: string) => string): TreeNode {
  return {
    nodeType: 'tenant',
    resource: { name: g.alias, kind: 'Tenant', namespace: g.name },
    caption: 'Tenant',
    leafNodes: [
      ...g.places.map((p): TreeNode => {
        const once = !p.project;
        const key = `${p.project || ''}@${p.place}`;
        const resource = (name: string, title: string): ResourceTreeNode => ({
          name: title,
          kind: `Plane ${name}`,
          namespace: once ? '' : p.place,
          cluster: key,
        });
        return {
          nodeType: 'target',
          resource: { name: once ? p.sharedWith || g.alias : p.place, kind: 'Place', cluster: key },
          caption: p.sharedWith ? 'Shared, Set Up Once' : once ? 'Set Up Once' : `Project ${p.project}`,
          leafNodes: p.planes.map((x) => ({
            nodeType: 'plane',
            resource: resource(x.name, x.title),
            plane: { version: x.version, health: x.health, message: x.message },
            linksFrom: p.planes
              .filter((o) => (x.after || []).includes(o.name))
              .map((o) => keyOf(resource(o.name, o.title))),
          })),
        };
      }),
      ...g.children.map(
        (c): TreeNode => ({
          nodeType: 'tenant',
          resource: { name: c.alias, kind: 'Tenant', namespace: c.name },
          caption: 'Child Tenant',
          to: pathOf(c.name),
        })
      ),
    ],
  };
}

/** resourceTree is a Tenant with the resources in each namespace of each cluster, and what was made for each. */
export function resourceTree(alias: string, resources: TenantResource[]): TreeNode {
  const node = (r: ResourceTreeNode, project?: string): TreeNode => ({
    nodeType: r.kind === 'Pod' ? 'pod' : 'resource',
    resource: { ...r, project } as ProjectResource,
    leafNodes: (r.leafNodes || []).map((l) => node(l)),
  });
  const clusters = new Map<string, TreeNode>();
  const namespaces = new Map<string, TreeNode>();
  resources.forEach((r) => {
    const cluster = r.tree.cluster || 'local';
    let at = clusters.get(cluster);
    if (!at) {
      at = { nodeType: 'cluster', resource: { name: cluster }, leafNodes: [] };
      clusters.set(cluster, at);
    }
    if (r.tree.namespace) {
      const key = `${cluster}/${r.tree.namespace}`;
      let ns = namespaces.get(key);
      if (!ns) {
        ns = { nodeType: 'target', resource: { name: key }, caption: r.project ? `Project ${r.project}` : 'Namespace', leafNodes: [] };
        namespaces.set(key, ns);
        at.leafNodes?.push(ns);
      }
      at = ns;
    }
    // What an object made is not what the plane says may be read.
    const top = node(r.tree, r.exposed === 'Detail' ? r.readAs : undefined);
    if (r.missing || r.unread) {
      top.resource = {
        ...top.resource,
        healthStatus: r.missing
          ? { statusCode: 'UnHealthy', reason: 'Missing', message: 'It was set up and is not there now' }
          : { statusCode: 'UnKnown', reason: 'Unread', message: 'The cluster did not answer, or does not let it be read' },
      } as ResourceTreeNode;
    }
    if (r.plane) {
      top.origin = { component: r.plane + (r.exposed === 'Hidden' ? ' (Hidden)' : '') };
    }
    at.leafNodes?.push(top);
  });
  return {
    nodeType: 'tenant',
    resource: { name: alias, kind: 'Tenant' },
    caption: 'Tenant',
    leafNodes: Array.from(clusters.values()),
  };
}
