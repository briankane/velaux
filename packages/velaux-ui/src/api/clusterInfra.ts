import type { DefinitionBase, ResourceObject, ResourceTreeNode, WorkflowMode, WorkflowStep } from '@velaux/data';
import type { StepProblem } from '../components/WorkflowStudio/condition';
import type {
  Blueprint,
  BlueprintChoice,
  BlueprintRef,
  ClusterData,
  ClusterApplication,
  ClusterMap,
  CredentialProvider,
  FleetCluster,
  History,
  Meta,
  Parameter,
  Plane,
  PlaneDetail,
  PlaneResource,
  Pool,
  Rollout,
  RolloutAction,
  RolloutPreview,
  SetupToEdit,
  SpecToEdit,
  Strategy,
  StrategyDraft,
} from '../pages/ClusterInfra/types';
import { getDomain } from '../utils/common';
import { get, post, put, rdelete } from './request';

const base = `${getDomain().APIBASE}/api/v1/cluster_infra`;

// The pages show why a call failed themselves.
const own = { customError: true };

export const listFleet = (): Promise<{ clusters: FleetCluster[] }> => get(`${base}/clusters`, own);
export const getFleetCluster = (name: string): Promise<FleetCluster> => get(`${base}/clusters/${name}`, own);
// setClusterBlueprint has a cluster follow ref, or no blueprint, which removes all that its blueprint set up there.
export const setClusterBlueprint = (name: string, ref?: BlueprintRef) =>
  put(`${base}/clusters/${name}/blueprint`, { ref: ref || null }, true);
const withData = (deleteData?: boolean) => (deleteData ? { params: { deleteData: true } } : {});
// deleteFleetCluster deletes a cluster that its blueprint made and that is in no pool. One with data goes only with deleteData.
export const deleteFleetCluster = (name: string, deleteData?: boolean) =>
  rdelete(`${base}/clusters/${name}`, withData(deleteData), true);
// getClusterData and getPoolData are what would be deleted with one, for whoever may delete it.
export const getClusterData = (name: string): Promise<{ data: ClusterData[] }> =>
  get(`${base}/clusters/${name}/data`, own);
export const getPoolData = (m: Meta): Promise<{ data: ClusterData[] }> => get(`${setupOf('pools', m)}/data`, own);
// listBlueprintChoices is the blueprints a cluster can follow, for whoever may change which it does.
export const listBlueprintChoices = (name: string): Promise<{ blueprints: BlueprintChoice[] }> =>
  get(`${base}/clusters/${name}/blueprint`, own);

// getFleetMap is every cluster with what passes between them; getClusterMap one, with those it requires or is required by.
export const getFleetMap = (): Promise<ClusterMap> => get(`${base}/graph`, own);
export const getClusterMap = (name: string): Promise<ClusterMap> => get(`${base}/clusters/${name}/graph`, own);
// hidden is how many applications on the cluster the person may not see.
export const listClusterApplications = (
  name: string
): Promise<{ applications: ClusterApplication[]; hidden?: number }> =>
  get(`${base}/clusters/${name}/applications`, own);
export const listClusterResources = (name: string): Promise<{ resources: PlaneResource[] }> =>
  get(`${base}/clusters/${name}/resources`, own);

// Shared infrastructure is read as a cluster is, but by its namespace too. No rollout moves it, so it has no history.
export const listShared = (): Promise<{ sharedInfrastructure: FleetCluster[] }> => get(`${base}/shared`, own);
export const getShared = (ns: string, name: string): Promise<FleetCluster> => get(`${base}/shared/${ns}/${name}`, own);
export const getSharedMap = (ns: string, name: string): Promise<ClusterMap> =>
  get(`${base}/shared/${ns}/${name}/graph`, own);
export const listSharedResources = (ns: string, name: string): Promise<{ resources: PlaneResource[] }> =>
  get(`${base}/shared/${ns}/${name}/resources`, own);

// Placed is what a cluster, shared infrastructure or a pool is found by.
export type Placed = { of: 'clusters' | 'shared' | 'pools'; name: string; namespace?: string };
export const pathOf = ({ of, name, namespace }: Placed) =>
  [base, of, ...(of === 'clusters' ? [] : [namespace]), name].join('/');

// getPlaneOn is a plane as it is on a cluster: its components with their traits, its policies and its workflow.
export const getPlaneOn = (x: Placed, plane: string): Promise<PlaneDetail> => get(`${pathOf(x)}/planes/${plane}`, own);
export type PlaneWorkflowAction = 'resume' | 'restart' | 'terminate';
export const actOnPlaneWorkflow = (x: Placed, plane: string, action: PlaneWorkflowAction) =>
  post(`${pathOf(x)}/planes/${plane}/workflow/${action}`, {}, true);

export const getHistory = (cluster: string): Promise<History> => get(`${base}/clusters/${cluster}/history`, own);
// getYaml is the object as the person asking may read it. hidden is whether settings were taken out of it.
export const getYaml = (x: Placed): Promise<{ yaml: string; hidden?: boolean }> => get(`${pathOf(x)}/yaml`, own);
// getPlaneResource is an object a plane made, as it is where it was made.
export const getPlaneResource = (x: Placed, r: ResourceTreeNode): Promise<{ resource: ResourceObject }> =>
  get(`${pathOf(x)}/resource`, {
    params: { apiVersion: r.apiVersion, kind: r.kind, namespace: r.namespace, name: r.name },
    ...own,
  });

export const getPool = (ns: string, name: string): Promise<Pool> => get(`${base}/pools/${ns}/${name}`, own);
// getPoolMap is a pool's clusters, and those they require.
export const getPoolMap = (ns: string, name: string): Promise<ClusterMap> =>
  get(`${base}/pools/${ns}/${name}/graph`, own);
export const listPools = (): Promise<{ pools: Pool[] }> => get(`${base}/pools`, own);

// SetupKind is what of the two is set up as it is written: the calls are the same for both.
export type SetupKind = 'pools' | 'shared';
const setupOf = (of: SetupKind, m: Meta) => `${base}/${of}/${m.namespace || 'vela-system'}/${m.name}`;
export const getSetup = <T>(of: SetupKind, m: Meta): Promise<SetupToEdit<T>> => get(`${setupOf(of, m)}/spec`, own);
export const createSetup = (
  of: SetupKind,
  made: { namespace?: string; name: string; labels?: Record<string, string>; spec: unknown }
): Promise<{ name: string; namespace: string }> => post(`${base}/${of}`, made, true);
// editSetup is applied at once. labels, where they are given, are all it is to have.
export const editSetup = (
  of: SetupKind,
  m: Meta,
  to: { spec: unknown; labels?: Record<string, string>; version: string }
): Promise<{ version: string }> => put(`${setupOf(of, m)}/spec`, to, true);
export const deleteSetup = (of: SetupKind, m: Meta, deleteData?: boolean) =>
  rdelete(setupOf(of, m), withData(deleteData), true);
// listCredentialProviders is what can give KubeVela access to clusters. It is empty for whoever may not see which there are.
export const listCredentialProviders = (): Promise<{ providers: CredentialProvider[] }> =>
  get(`${base}/credential_providers`, own);

export const listClusterBlueprints = (): Promise<{ blueprints: Blueprint[] }> => get(`${base}/blueprints`, own);
export const getClusterBlueprint = (ns: string, name: string): Promise<Blueprint> =>
  get(`${base}/blueprints/${ns}/${name}`, own);
export const listPlanes = (): Promise<{ planes: Plane[] }> => get(`${base}/planes`, own);
export const getPlane = (ns: string, name: string): Promise<Plane> => get(`${base}/planes/${ns}/${name}`, own);

// SpecKind is what of the two is changed: the calls are the same for both.
export type SpecKind = 'planes' | 'blueprints';
const specOf = (of: SpecKind, m: Meta) => `${base}/${of}/${m.namespace || 'vela-system'}/${m.name}`;
export const createSpec = (
  of: SpecKind,
  made: { namespace?: string; name: string; spec: unknown }
): Promise<{ name: string; namespace: string }> => post(`${base}/${of}`, made, true);
export const getSpec = <T>(of: SpecKind, m: Meta): Promise<SpecToEdit<T>> => get(`${specOf(of, m)}/spec`, own);
// editSpec changes what the next version is to be. No cluster changes. steps and parameters are in place of the spec's.
export const editSpec = (
  of: SpecKind,
  m: Meta,
  to: { spec: unknown; steps?: WorkflowStep[]; parameters?: Parameter[]; version: string }
): Promise<{ version: string }> => put(`${specOf(of, m)}/spec`, to, true);
export const discardSpec = (of: SpecKind, m: Meta, version: string): Promise<{ version: string }> =>
  post(`${specOf(of, m)}/discard`, { version }, true);
export const publishSpec = (
  of: SpecKind,
  m: Meta,
  to: { publish: string; version: string }
): Promise<{ version: string }> => post(`${specOf(of, m)}/publish`, to, true);

export const listStrategies = (): Promise<{ strategies: Strategy[] }> => get(`${base}/strategies`, own);
export const getStrategy = (ns: string, name: string): Promise<Strategy> =>
  get(`${base}/strategies/${ns}/${name}`, own);
// getStrategySteps is the steps with what each is set to, for whoever may change them. A change to them names the version.
export const getStrategySteps = (ns: string, name: string): Promise<{ steps: WorkflowStep[]; version: string }> =>
  get(`${base}/strategies/${ns}/${name}/steps`, own);
// createStrategy makes one of steps, or of a copy of those of a rollout.
export const createStrategy = (
  strategy: Omit<StrategyDraft, 'steps'> & { steps?: WorkflowStep[]; rollout?: string }
): Promise<{ name: string; namespace: string }> => post(`${base}/strategies`, strategy, true);
export const updateStrategy = (
  ns: string,
  name: string,
  strategy: { description?: string; steps: WorkflowStep[]; version: string }
): Promise<{ version: string }> => put(`${base}/strategies/${ns}/${name}`, strategy, true);
export const deleteStrategy = (ns: string, name: string) => rdelete(`${base}/strategies/${ns}/${name}`, {}, true);
// listRolloutStepTypes lists the step types a rollout can run: those of any workflow, and those only a rollout has.
export const listRolloutStepTypes = (): Promise<{ definitions: DefinitionBase[] }> => get(`${base}/step_types`, own);

// checkSteps says which steps have an if that KubeVela would refuse. plane is whether they are a plane's.
export const checkSteps = (request: {
  plane: boolean;
  mode?: WorkflowMode;
  steps: WorkflowStep[];
}): Promise<{ problems: StepProblem[] }> => post(`${base}/steps/check`, request, true);

export const listRollouts = (): Promise<{ rollouts: Rollout[] }> => get(`${base}/rollouts`, own);
export const getRollout = (ns: string, name: string): Promise<Rollout> => get(`${base}/rollouts/${ns}/${name}`, own);
export const startRollout = (request: {
  namespace?: string;
  // targetBlueprint is the one whose clusters it moves, and targetBlueprints several that its steps start rollouts of.
  targetBlueprint?: BlueprintRef;
  targetBlueprints?: BlueprintRef[];
  strategy?: string;
  // breakRequirements moves the clusters though others require what they are on.
  breakRequirements?: boolean;
  // steps are the rollout's own, in place of a strategy's.
  steps?: WorkflowStep[];
}): Promise<{ name: string; namespace: string }> => post(`${base}/rollouts`, request, true);
// previewRollout is what a rollout to those versions would do to each cluster, were it to start now.
export const previewRollout = (request: { namespace?: string; targets: BlueprintRef[] }): Promise<RolloutPreview> =>
  post(`${base}/rollouts/preview`, request, true);
// actOnRollout can resume one step alone, of several that wait.
export const actOnRollout = (ns: string, name: string, action: RolloutAction, step?: string) =>
  post(`${base}/rollouts/${ns}/${name}/${action}`, { step }, true);
