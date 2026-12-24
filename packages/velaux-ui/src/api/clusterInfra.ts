import type {
  Blueprint,
  BlueprintRef,
  FleetCluster,
  Plane,
  Pool,
  Rollout,
  RolloutAction,
} from '../pages/ClusterInfra/types';
import { getDomain } from '../utils/common';
import { get, post, put } from './request';

const base = `${getDomain().APIBASE}/api/v1/cluster_infra`;

export const listFleet = (): Promise<{ clusters: FleetCluster[] }> => get(`${base}/clusters`, {});
export const getFleetCluster = (name: string): Promise<FleetCluster> => get(`${base}/clusters/${name}`, {});
export const setClusterBlueprint = (name: string, ref?: BlueprintRef) =>
  put(`${base}/clusters/${name}/blueprint`, { ref });

export const listPools = (): Promise<{ pools: Pool[] }> => get(`${base}/pools`, {});
export const scalePool = (ns: string, name: string, size: { replicas?: number; min?: number; max?: number }) =>
  put(`${base}/pools/${ns}/${name}/scale`, size);

export const listClusterBlueprints = (): Promise<{ blueprints: Blueprint[] }> => get(`${base}/blueprints`, {});
export const getClusterBlueprint = (ns: string, name: string): Promise<Blueprint> =>
  get(`${base}/blueprints/${ns}/${name}`, {});
export const listPlanes = (): Promise<{ planes: Plane[] }> => get(`${base}/planes`, {});

export const listStrategies = (): Promise<{
  strategies: Array<{ name: string; description?: string; steps: string[] }>;
}> => get(`${base}/strategies`, {});
export const listRollouts = (): Promise<{ rollouts: Rollout[] }> => get(`${base}/rollouts`, {});
export const getRollout = (ns: string, name: string): Promise<Rollout> => get(`${base}/rollouts/${ns}/${name}`, {});
export const startRollout = (request: {
  blueprint: string;
  namespace?: string;
  revision?: string;
  strategy?: string;
}) => post(`${base}/rollouts`, request);
export const actOnRollout = (ns: string, name: string, action: RolloutAction) =>
  post(`${base}/rollouts/${ns}/${name}/${action}`, {});
