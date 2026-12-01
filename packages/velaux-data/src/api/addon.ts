import type { ApplicationStatus, UIParam } from './application';
import type { NameAlias } from './env';
import { KeyValue } from '../types';

export interface Addon {
  name: string;
  version?: string;
  icon?: string;
  description?: string;
  detail?: string;
  tags?: string[];
  createTime?: string;
  deployTo?: { controlPlane: boolean; runtimeCluster: boolean };
  dependencies?: Array<{ name: string }>;
  definitions?: Definition[];
  uiSchema?: UIParam[];
  registryName?: string;
  availableVersions?: string[];
  url?: string;
  system?: {
    vela?: string;
    kubernetes?: string;
  };
  uxPlugins?: KeyValue<string>;
  conditions?: { scenarios?: Record<string, AddonScenario> };
}

export interface AddonStatus {
  args: any;
  phase: 'disabled' | 'enabled' | 'enabling' | 'suspend' | 'disabling' | '';
  name: string;
  appStatus: ApplicationStatus;
  clusters?: Record<string, AddonClusterInfo>;
  installedVersion: string;
  allClusters?: NameAlias[];
  renderDrift?: AddonRenderDrift;
  renderDriftError?: string;
  managedBy?: AddonManager;
}

// AddonManager is the Application whose addon component installed an addon; the
// addon is enabled, upgraded and disabled there.
export interface AddonManager {
  name: string;
  namespace: string;
}

export interface AddonClusterInfo {
  domain: string;
  access: string;
  loadBalancerIP: string;
  serviceExternalIP: string;
}

export interface Definition {
  name: string;
  type: string;
  description: string;
}

export interface RegistryGitSource {
  url: string;
  path: string;
  token: string;
}

export interface RegistryOssSource {
  end_point: string;
  bucket: string;
  path: string;
}

export interface RegistryHelmSource {
  url: string;
}
export interface AddonRegistry {
  name: string;
  git: RegistryGitSource;
  gitee: RegistryGitSource;
  gitlab: RegistryGitSource & { repo: string };
  oss: RegistryOssSource;
  helm: RegistryHelmSource;
}

export interface AddonBaseStatus {
  name: string;
  phase: 'disabled' | 'enabled' | 'enabling' | 'suspend' | 'disabling';
  managedBy?: AddonManager;
  /** The version installed. */
  version?: string;
}

export interface EnableAddonRequest {
  name: string;
  version: string;
  properties: Record<string, any>;
  clusters?: string[];
  registry?: string;
}

// AddonPlanStatus is what an enable does with one row of its plan.
export type AddonPlanStatus = 'install' | 'installed' | 'skip' | 'met' | 'incompatible';

// AddonPlanRow is one requirement, addon, crate, crate line or definition of a
// plan, with what the enable does with it and why.
export interface AddonPlanRow {
  name: string;
  detail?: string;
  status: AddonPlanStatus;
  reason?: string;
  lines?: AddonPlanRow[];
}

// AddonPlan is what enabling an addon with some values would install.
export interface AddonPlan {
  ready: boolean;
  requirements?: AddonPlanRow[];
  addons?: AddonPlanRow[];
  crates?: AddonPlanRow[];
  definitions?: AddonPlanRow[];
  checked?: string[];
  error?: string;
}

// AddonFactChange is one cluster fact as an addon rendered with it and as it
// is now.
export interface AddonFactChange {
  fact: string;
  from: string;
  to: string;
}

// AddonPlanDiff is what rendering an addon again would change in its plan.
export interface AddonPlanDiff {
  scenariosOn?: string[];
  scenariosOff?: string[];
  definitionsAdded?: string[];
  definitionsLeftOut?: string[];
  dependenciesAdded?: string[];
  dependenciesLeftOut?: string[];
  crateLinesAdded?: string[];
  crateLinesLeftOut?: string[];
}

// AddonRenderDrift is how the hub has changed since an addon last rendered.
export interface AddonRenderDrift {
  changes: AddonFactChange[];
  planUnaffected: boolean;
  plan?: AddonPlanDiff;
  planUnknown?: string;
  unmet?: string;
  appliesAt: AddonRenderTrigger[];
}

// AddonRenderTrigger is something that next renders an addon against the
// cluster; application is the Application that installs it, if one does.
export interface AddonRenderTrigger {
  kind: 'AddonUpgrade' | 'AddonEnableChangedParameters' | 'ComponentChange' | 'ApplicationRestart' | 'DefinitionChange' | string;
  application?: { namespace: string; name: string };
}

// AddonScenario is a scenario an addon's metadata.cue declares.
export interface AddonScenario {
  label?: string;
  description?: string;
  hidden?: boolean;
}
