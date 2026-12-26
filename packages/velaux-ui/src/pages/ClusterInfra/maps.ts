import { sortBy, uniqBy } from 'lodash';

import type { DataFlow, ResourceTreeNode } from '@velaux/data';

import type { TreeNode } from '../../components/TreeGraph/interface';
import { nodeKey } from '../../components/TreeGraph/keys';
import {
  blueprintLink,
  clusterState,
  lost,
  memberLabel,
  memberTone,
  placeLink,
  revisionOn,
  sourceState,
  unmet,
  unready,
  versionOf,
} from './model';
import type {
  Blueprint,
  BlueprintRevision,
  ClusterMap,
  FleetCluster,
  PlaneDetail,
  PlaneFlow,
  PlanePhase,
  PlaneRead,
  PlaneResource,
  Pool,
} from './types';

const health: Record<PlanePhase, NonNullable<TreeNode['plane']>['health']> = {
  Healthy: 'healthy',
  Progressing: 'progressing',
  Degraded: 'notReady',
  Failed: 'notReady',
  Waiting: 'waiting',
  Held: 'waiting',
  Removing: 'waiting',
};

// spokeOf is a cluster on a map. here is whether it is the one the map is of, which leads nowhere.
export function spokeOf(c: FleetCluster, here = false): TreeNode {
  const waits = [...unmet(c), ...unready(c)];
  return {
    nodeType: 'spoke',
    resource: { name: c.metadata.name, kind: c.kind || 'SpokeCluster' },
    spoke: {
      ...clusterState(c),
      line: c.spec.blueprintRef ? `${c.spec.blueprintRef.name} ${versionOf(revisionOn(c))}` : '',
      to:
        here || c.unmanaged
          ? undefined
          : `${placeLink({ name: c.metadata.name, kind: c.kind }, c.metadata.namespace)}/graph`,
      message: waits[0]?.message || c.status.health?.message,
      shared: !!c.kind,
    },
  };
}

const planeNode = (cluster: string, name: string, version: string, phase?: PlanePhase, message?: string): TreeNode => ({
  nodeType: 'plane',
  resource: { name, kind: 'Plane', namespace: cluster },
  plane: { version, health: phase ? health[phase] : 'unknown', message },
});

// passing is what moves from one node to another, as a label on the line between them. With no items it is order alone.
function passing(from: TreeNode, to: TreeNode, items: DataFlow['items']): TreeNode {
  const ends = [from, to].map((n) => nodeKey(n));
  return {
    nodeType: 'flow',
    resource: { name: ends.join('->'), kind: 'DataFlow' },
    flow: {
      from: { kind: 'component', name: from.resource.name },
      to: { kind: 'component', name: to.resource.name },
      via: items.length ? 'expression' : 'dependsOn',
      items,
    },
    linksFrom: [ends[0]],
    links: [ends[1]],
  };
}

// inPlane says which plane reads each value, where the line ends at a whole cluster or blueprint.
const inPlane = (flows: PlaneFlow[]) =>
  flows.flatMap((f) => f.items.map((i) => ({ ...i, property: [f.to.plane, i.property].filter(Boolean).join('.') })));

// into is what a cluster reads, and in which of its planes. Shared infrastructure has only the one.
const into = (c: FleetCluster | undefined, flows: PlaneFlow[]) =>
  c?.kind ? flows.flatMap((f) => f.items) : inPlane(flows);

// pairs are the lines between whole clusters: one from each a cluster requires, and from the shared infrastructure it
// uses, with all that its planes read there.
const pairs = (c: FleetCluster) =>
  Array.from(
    new Set([
      ...(c.status.requirements || []).flatMap((r) => (r.clusters || []).map((x) => x.name)),
      ...(c.status.shared || []).map((s) => s.infrastructure),
    ])
  );

// fleetTree is every cluster joined to the hub: those that require none under it, the rest after those they require.
export function fleetTree({ clusters, flows }: ClusterMap): TreeNode {
  const nodes = new Map(clusters.map((c) => [c.metadata.name, spokeOf(c)]));
  const first: TreeNode[] = [];
  const later: TreeNode[] = [];
  clusters.forEach((c) => {
    const name = c.metadata.name;
    if (c.alias === 'local' || name === 'local') {
      return;
    }
    const node = nodes.get(name)!;
    const needs = pairs(c).filter((x) => nodes.has(x));
    (needs.length ? later : first).push(node);
    needs.forEach((x) =>
      later.push(
        passing(
          nodes.get(x)!,
          node,
          into(
            c,
            flows.filter((f) => f.from.of === x && f.to.of === name)
          )
        )
      )
    );
  });
  // Those that others require come first, next to what they feed.
  const feeds = new Set(clusters.flatMap(pairs));
  return {
    nodeType: 'target',
    resource: { name: 'local', kind: 'Hub' },
    caption: 'Hub',
    leafNodes: sortBy(first, (n) => (feeds.has(n.resource.name) ? 0 : 1)),
    detached: later,
  };
}

// poolTree is a pool's clusters, those still being made too, and what each requires.
export function poolTree(pool: Pool, { clusters, flows }: ClusterMap): TreeNode {
  const nodes = new Map(clusters.map((c) => [c.metadata.name, spokeOf(c)]));
  const members = (pool.status.members || []).map(
    (m): TreeNode =>
      nodes.get(m.name) || {
        nodeType: 'spoke',
        resource: { name: m.name, kind: 'SpokeCluster' },
        spoke: { tone: memberTone[m.phase], label: memberLabel(m.phase), line: '', message: m.message },
      }
  );
  const names = new Set(members.map((n) => n.resource.name));
  const others = new Set<TreeNode>();
  const lines = clusters
    .filter((c) => names.has(c.metadata.name))
    .flatMap((c) =>
      pairs(c)
        .filter((x) => nodes.has(x))
        .map((x) => {
          const from = nodes.get(x)!;
          !names.has(x) && others.add(from);
          const reads = flows.filter((f) => f.from.of === x && f.to.of === c.metadata.name);
          return passing(from, nodes.get(c.metadata.name)!, inPlane(reads));
        })
    );
  return {
    nodeType: 'target',
    resource: { name: pool.metadata.name, kind: 'ClusterPool' },
    caption: 'Pool',
    leafNodes: members,
    detached: [...Array.from(others), ...lines],
  };
}

// clusterTree is one cluster's planes and what passes between them, and the clusters it requires or is required by.
export function clusterTree({ clusters, flows }: ClusterMap, name: string): TreeNode | undefined {
  const c = clusters.find((x) => x.metadata.name === name);
  if (!c) {
    return undefined;
  }
  const root = spokeOf(c, true);
  const planes = c.blueprint?.planes || [];
  const nodes = new Map(
    planes.map((p) => {
      const s = c.status.planes?.find((x) => x.name === p.name);
      return [p.name, planeNode(name, p.name, versionOf(s?.revision || p.ref.revision), s?.phase, s?.message)];
    })
  );
  // Shared infrastructure is drawn whole.
  const end = (plane: string) => (c.kind ? root : nodes.get(plane));
  const detached: TreeNode[] = [];
  planes.forEach((p) =>
    (p.dependsOn || []).forEach((d) => {
      const from = nodes.get(d);
      const reads = flows.filter(
        (f) => f.from.of === name && f.to.of === name && f.from.plane === d && f.to.plane === p.name
      );
      from &&
        detached.push(
          passing(
            from,
            nodes.get(p.name)!,
            reads.flatMap((f) => f.items)
          )
        );
    })
  );
  const others = new Map(clusters.filter((x) => x !== c).map((x) => [x.metadata.name, spokeOf(x)]));
  const shown = new Set<TreeNode>();
  pairs(c).forEach((x) => {
    const from = others.get(x);
    if (!from) {
      return;
    }
    shown.add(from);
    const reads = flows.filter((f) => f.from.of === x && f.to.of === name && end(f.to.plane));
    reads.forEach((f) => detached.push(passing(from, end(f.to.plane)!, f.items)));
    !reads.length && detached.push(passing(from, root, []));
  });
  // The version it is on and the one it goes to may lack the same thing, which is shown once.
  uniqBy(
    [...lost(c), ...unmet(c)].filter((r) => !r.clusters?.length),
    (r) => `${r.blueprint} ${r.version}`
  ).forEach((r) => {
    const from: TreeNode = {
      nodeType: 'spoke',
      resource: { name: r.blueprint, kind: 'Requirement', namespace: `${r.revision}/${r.name}` },
      spoke: { tone: 'suspended', label: 'Missing', line: r.version, blueprint: true, message: r.message },
    };
    detached.push(from, passing(from, root, []));
  });
  others.forEach((to, x) => {
    const user = clusters.find((y) => y.metadata.name === x)!;
    if (!pairs(user).includes(name)) {
      return;
    }
    shown.add(to);
    const reads = flows.filter((f) => f.from.of === name && f.to.of === x && end(f.from.plane));
    new Set(reads.map((f) => f.from.plane)).forEach((p) =>
      detached.push(
        passing(
          end(p)!,
          to,
          into(
            user,
            reads.filter((f) => f.from.plane === p)
          )
        )
      )
    );
    !reads.length && detached.push(passing(root, to, []));
  });
  root.leafNodes = planes.filter((p) => !p.dependsOn?.length).map((p) => nodes.get(p.name)!);
  root.detached = [
    ...planes.filter((p) => p.dependsOn?.length).map((p) => nodes.get(p.name)!),
    ...Array.from(shown),
    ...detached,
  ];
  return root;
}

// blueprintTree is a version of a blueprint between those it requires and those that require it.
export function blueprintTree(b: Blueprint, r: BlueprintRevision): TreeNode {
  const node = (name: string, line: string, here = false): TreeNode => ({
    nodeType: 'spoke',
    resource: { name, kind: 'ClusterBlueprint' },
    spoke: {
      tone: 'neutral',
      line,
      blueprint: true,
      to: here ? undefined : blueprintLink(name, b.metadata.namespace),
    },
  });
  const own = b.metadata.name;
  const flows = (from: string, to: string) =>
    inPlane((r.flows || []).filter((f) => f.from.of === from && f.to.of === to));
  const root = node(own, versionOf(r.name), true);
  // A blueprint can be required under several names, and is drawn once with every range.
  const once = (all: Array<{ blueprint: string; version: string }>): Array<[string, string]> =>
    [...new Set(all.map((q) => q.blueprint))].map((name) => [
      name,
      [...new Set(all.filter((q) => q.blueprint === name).map((q) => q.version))].join(', '),
    ]);
  root.detached = [
    ...once(r.spec.requires || []).flatMap(([name, version]) => {
      const from = node(name, version);
      return [from, passing(from, root, flows(name, own))];
    }),
    ...once(b.requiredBy || []).flatMap(([name, version]) => {
      const to = node(name, `${version} of ${own}`);
      return [to, passing(root, to, flows(own, name))];
    }),
  ];
  return root;
}

// unseen is the health of a resource that was not read where it is.
const unseen = (r: PlaneResource): ResourceTreeNode['healthStatus'] =>
  r.missing
    ? { statusCode: 'UnHealthy', reason: 'Missing', message: 'This resource is missing from the cluster' }
    : { statusCode: 'UnKnown', reason: 'Unread', message: 'Could not read this resource from the cluster' };

// resourceTree is what each plane made in a cluster, and what came of that.
export function resourceTree(c: FleetCluster, resources: PlaneResource[], only?: string): TreeNode {
  const node = (r: ResourceTreeNode): TreeNode => ({
    nodeType: r.kind === 'Pod' ? 'pod' : 'resource',
    resource: r,
    leafNodes: (r.leafNodes || []).map(node),
  });
  const made = (of: PlaneResource[]) =>
    of.map((r) => ({
      ...node(r.missing || r.unread ? { ...r.resourceTree, healthStatus: unseen(r) } : r.resourceTree),
      origin: { component: r.component },
    }));
  if (c.kind) {
    return { ...spokeOf(c, true), leafNodes: made(resources) };
  }
  const planes = (c.status.planes || []).filter((p) => !only || p.name === only);
  const names = Array.from(new Set([...planes.map((p) => p.name), ...resources.map((r) => r.plane)]));
  return {
    ...spokeOf(c, true),
    leafNodes: names.map((name) => {
      const p = planes.find((x) => x.name === name);
      return {
        ...planeNode(c.metadata.name, name, versionOf(p?.revision), p?.phase, p?.message),
        leafNodes: made(resources.filter((r) => r.plane === name)),
      };
    }),
  };
}

// planeTree is a plane's components between the sources and planes they read and the planes that read them. on is the
// cluster it is on: without one it is a version of the plane, which has no status.
export function planeTree(
  p: Pick<PlaneDetail, 'name' | 'revision' | 'phase' | 'message' | 'components' | 'reads'>,
  on?: FleetCluster
): TreeNode {
  const cluster = on?.metadata.name || '';
  const node = (kind: 'Plane' | 'Component', name: string, line: string, phase?: PlanePhase, message?: string) => {
    const made = planeNode(cluster, name, line, phase, message);
    return {
      ...made,
      resource: { ...made.resource, kind },
      plane: { ...made.plane!, component: kind === 'Component', health: on ? made.plane!.health : undefined },
    };
  };
  const root = node('Plane', p.name, versionOf(p.revision), p.phase, p.message);
  const nodes = new Map<string, TreeNode>(
    p.components.map((x) => [`component/${x.name}`, node('Component', x.name, x.type, x.phase, x.message)])
  );
  const outside: TreeNode[] = [];
  const source = (name: string): TreeNode => {
    // Shared infrastructure is one plane, whatever it is called here.
    const is = on?.kind ? on.status.planes?.[0] : on?.status.planes?.find((x) => x.name === p.name);
    const at = is?.sources?.find((x) => x.name === name);
    const state = sourceState(at);
    return {
      nodeType: 'spoke',
      resource: { name, kind: 'Source' },
      spoke: {
        tone: state.tone,
        label: on && state.label,
        line: 'Source',
        source: true,
        message: at?.message,
      },
    };
  };
  const end = (e: PlaneRead['from']) => {
    const [kind, name] = e.component
      ? ['component', e.component]
      : e.plane
      ? ['plane', e.plane]
      : ['source', e.source || ''];
    const key = `${kind}/${name}`;
    if (!nodes.has(key)) {
      const other = on?.status.planes?.find((x) => x.name === name);
      const made =
        kind === 'source'
          ? source(name)
          : node(
              kind === 'plane' ? 'Plane' : 'Component',
              name,
              versionOf(other?.revision),
              other?.phase,
              other?.message
            );
      nodes.set(key, made);
      outside.push(made);
    }
    return nodes.get(key)!;
  };
  const reads = p.reads || [];
  const lines = reads.map((r) => passing(end(r.from), end(r.to), r.items));
  const at = (name: string) => nodes.get(`component/${name}`);
  p.components.forEach((x) => {
    at(x.name)!.after = (x.dependsOn || [])
      .filter((d) => at(d) && !reads.some((r) => r.from.component === d && r.to.component === x.name))
      .map((d) => nodeKey(at(d)!));
  });
  root.leafNodes = p.components.filter((x) => !x.dependsOn?.length).map((x) => at(x.name)!);
  root.detached = [...p.components.filter((x) => x.dependsOn?.length).map((x) => at(x.name)!), ...outside, ...lines];
  return root;
}
