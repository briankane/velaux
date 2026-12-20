import type { CompositionPart } from '@velaux/data';

import type { TreeNode } from '../../../../components/TreeGraph/interface';
import { recordLabel } from '../../../../utils/compositions';

// recordNodes are the objects outside the cluster that composition parts on
// cluster recorded, one node each, named by kind and identity.
export function recordNodes(parts: CompositionPart[], cluster: string): TreeNode[] {
  return parts
    .filter((p) => (p.cluster || 'local') === cluster)
    .flatMap((part) =>
      (part.records || []).map((record) => ({
        nodeType: 'record' as const,
        // A create still running is recorded as its operation until it is done.
        resource: {
          name: record.kind.endsWith('/operation')
            ? `${record.kind.replace(/\/operation$/, '')} (creating)`
            : recordLabel(record),
          kind: record.kind,
          cluster: part.cluster,
          namespace: part.namespace,
        },
        record: { part, record },
      }))
    );
}

// recordClusters are the clusters composition parts recorded objects on.
export function recordClusters(parts: CompositionPart[]): string[] {
  return [...new Set(parts.filter((p) => (p.records || []).length > 0).map((p) => p.cluster || 'local'))];
}
