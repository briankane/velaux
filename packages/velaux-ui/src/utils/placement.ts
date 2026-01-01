import type { ComponentPlacement } from '@velaux/data';

import type { Tone } from '../components/StatusBadge';

export interface PlacementState {
  tone: Tone;
  label: string;
  // has and needs are given where there are too few clusters.
  has?: number;
  needs?: number;
}

// placementState is how the clusters of a component stand: too few of them, held on one that no longer suits it, still
// leaving one, or as asked.
export function placementState(p: ComponentPlacement): PlacementState {
  const has = p.clusters?.length || 0;
  if (has < (p.minClusters || 0)) {
    return { tone: 'suspended', label: '{{has}} of {{needs}} Clusters', has, needs: p.minClusters };
  }
  if (p.staying?.length) {
    return { tone: 'suspended', label: 'Kept' };
  }
  if (p.leaving?.length) {
    return { tone: 'progressing', label: 'Moving' };
  }
  return has ? { tone: 'healthy', label: 'Placed' } : { tone: 'neutral', label: 'No Clusters' };
}

// placementNote says what a badge has no room for.
export function placementNote(p: ComponentPlacement): { text: string; clusters: string } | undefined {
  if (p.staying?.length) {
    return {
      text: 'Stays on {{clusters}}, which no longer has the labels it asks for',
      clusters: p.staying.join(', '),
    };
  }
  if (p.leaving?.length) {
    return { text: 'Leaving {{clusters}}', clusters: p.leaving.join(', ') };
  }
  return undefined;
}
