import type { DefinitionBase, WorkflowStep } from '@velaux/data';
import type {
  Blueprint,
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
import { get, post, put } from './request';

const base = `${getDomain().APIBASE}/api/v1/cluster_infra`;

export const listFleet = (): Promise<{ clusters: FleetCluster[] }> => get(`${base}/clusters`, {});
export const getFleetCluster = (name: string): Promise<FleetCluster> => get(`${base}/clusters/${name}`, {});
export const setClusterBlueprint = (name: string, ref?: BlueprintRef) =>
  put(`${base}/clusters/${name}/blueprint`, { ref });

// getFleetMap is every cluster with what passes between them; getClusterMap one, with those it requires or is required by.
export const getFleetMap = (): Promise<ClusterMap> => get(`${base}/graph`, {});
export const getClusterMap = (name: string): Promise<ClusterMap> => get(`${base}/clusters/${name}/graph`, {});
export const listClusterResources = (name: string): Promise<{ resources: PlaneResource[] }> =>
  get(`${base}/clusters/${name}/resources`, {});

export const listPools = (): Promise<{ pools: Pool[] }> => get(`${base}/pools`, {});
export const scalePool = (ns: string, name: string, size: { replicas?: number; min?: number; max?: number }) =>
  put(`${base}/pools/${ns}/${name}/scale`, size);

export const listClusterBlueprints = (): Promise<{ blueprints: Blueprint[] }> => get(`${base}/blueprints`, {});
export const getClusterBlueprint = (ns: string, name: string): Promise<Blueprint> =>
  get(`${base}/blueprints/${ns}/${name}`, {});
export const listPlanes = (): Promise<{ planes: Plane[] }> => get(`${base}/planes`, {});
export const getPlane = (ns: string, name: string): Promise<Plane> => get(`${base}/planes/${ns}/${name}`, {});

export const listStrategies = (): Promise<{ strategies: Strategy[] }> => get(`${base}/strategies`, {});
export const getStrategy = (ns: string, name: string): Promise<Strategy> => get(`${base}/strategies/${ns}/${name}`, {});
export const createStrategy = (strategy: StrategyDraft) => post(`${base}/strategies`, strategy);
export const updateStrategy = (ns: string, name: string, strategy: Omit<StrategyDraft, 'name'>) =>
  put(`${base}/strategies/${ns}/${name}`, strategy);
// listRolloutStepTypes lists the step types a rollout can run: those of any workflow, and those only a rollout has.
export const listRolloutStepTypes = (): Promise<{ definitions: DefinitionBase[] }> => get(`${base}/step_types`, {});

export const listRollouts = (): Promise<{ rollouts: Rollout[] }> => get(`${base}/rollouts`, {});
export const getRollout = (ns: string, name: string): Promise<Rollout> => get(`${base}/rollouts/${ns}/${name}`, {});
export const startRollout = (request: {
  blueprint?: string;
  namespace?: string;
  revision?: string;
  strategy?: string;
  // breakRequirements moves the clusters though others require what they are on.
  breakRequirements?: boolean;
  // steps are the rollout's own, in place of a strategy's.
  steps?: WorkflowStep[];
}) => post(`${base}/rollouts`, request);
export const actOnRollout = (ns: string, name: string, action: RolloutAction) =>
  post(`${base}/rollouts/${ns}/${name}/${action}`, {});
