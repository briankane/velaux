import type { ApplicationTrigger, ApplicationTriggerStatus } from '@velaux/data';

import type { TreeNode } from '../../../../components/TreeGraph/interface';

// triggerGroup is the Application's triggers as this environment runs them,
// drawn as one node with a row each and linked once to the Application, which
// every action acts on. A trigger the spec no longer has, but status still
// reports, is drawn without its action.
export function triggerGroup(
  statuses: ApplicationTriggerStatus[] | undefined,
  specs: ApplicationTrigger[],
  appKey: string
): TreeNode | undefined {
  if (!statuses || statuses.length === 0) {
    return undefined;
  }
  return {
    nodeType: 'triggers',
    resource: { name: 'triggers', kind: 'Triggers' },
    triggerRows: statuses.map((status) => ({ status, spec: specs.find((s) => s.name === status.name) })),
    links: [appKey],
  };
}
