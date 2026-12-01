import type { AddonRenderTrigger, AddonScenario } from '@velaux/data';

// triggerText is what next renders an addon against the cluster, in the
// terms of the addon drawer.
export function triggerText(t: AddonRenderTrigger): string {
  const app = t.application ? `${t.application.namespace}/${t.application.name}` : '';
  switch (t.kind) {
    case 'AddonUpgrade':
      return 'Upgrade';
    case 'AddonEnableChangedParameters':
      return 'Saving changed properties';
    case 'ComponentChange':
      return `A change to the addon component of ${app}`;
    case 'ApplicationRestart':
      return `A workflow restart of ${app}`;
    case 'DefinitionChange':
      return `A definition change, as ${app} auto-updates`;
  }
  return t.kind;
}

// scenarioName is a scenario's label from metadata.cue, else its key.
export function scenarioName(key: string, scenarios?: Record<string, AddonScenario>): string {
  return scenarios?.[key]?.label || key;
}
