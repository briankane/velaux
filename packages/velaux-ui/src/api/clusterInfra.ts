import type { DefinitionBase, WorkflowStep } from '@velaux/data';
import type {
  Blueprint,
  BlueprintChoice,
  BlueprintRef,
  ClusterMap,
  FleetCluster,
  Plane,
  PlaneResource,
  Pool,
  Rollout,
  RolloutAction,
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
// listBlueprintChoices is the blueprints a cluster can follow, for whoever may change which it does.
export const listBlueprintChoices = (name: string): Promise<{ blueprints: BlueprintChoice[] }> =>
  get(`${base}/clusters/${name}/blueprint`, own);

// getFleetMap is every cluster with what passes between them; getClusterMap one, with those it requires or is required by.
export const getFleetMap = (): Promise<ClusterMap> => get(`${base}/graph`, own);
export const getClusterMap = (name: string): Promise<ClusterMap> => get(`${base}/clusters/${name}/graph`, own);
export const listClusterResources = (name: string): Promise<{ resources: PlaneResource[] }> =>
  get(`${base}/clusters/${name}/resources`, own);

// Shared infrastructure is read as a cluster is, but by its namespace too.
export const listShared = (): Promise<{ sharedInfrastructure: FleetCluster[] }> => get(`${base}/shared`, own);
export const getShared = (ns: string, name: string): Promise<FleetCluster> => get(`${base}/shared/${ns}/${name}`, own);
export const getSharedMap = (ns: string, name: string): Promise<ClusterMap> =>
  get(`${base}/shared/${ns}/${name}/graph`, own);
export const listSharedResources = (ns: string, name: string): Promise<{ resources: PlaneResource[] }> =>
  get(`${base}/shared/${ns}/${name}/resources`, own);

export const listPools = (): Promise<{ pools: Pool[] }> => get(`${base}/pools`, own);
export const scalePool = (ns: string, name: string, size: { replicas?: number; min?: number; max?: number }) =>
  put(`${base}/pools/${ns}/${name}/scale`, size, true);

export const listClusterBlueprints = (): Promise<{ blueprints: Blueprint[] }> => get(`${base}/blueprints`, own);
export const getClusterBlueprint = (ns: string, name: string): Promise<Blueprint> =>
  get(`${base}/blueprints/${ns}/${name}`, own);
export const listPlanes = (): Promise<{ planes: Plane[] }> => get(`${base}/planes`, own);
export const getPlane = (ns: string, name: string): Promise<Plane> => get(`${base}/planes/${ns}/${name}`, own);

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
// actOnRollout can resume one step alone, of several that wait.
export const actOnRollout = (ns: string, name: string, action: RolloutAction, step?: string) =>
  post(`${base}/rollouts/${ns}/${name}/${action}`, { step }, true);
