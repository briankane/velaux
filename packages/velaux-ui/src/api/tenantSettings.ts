import { get, post, put, rdelete } from './request';

export interface Subject {
  kind: string;
  apiGroup?: string;
  name: string;
}

export interface Member {
  subject: Subject;
  role?: string;
  assume?: string[];
}

/** TenantAdmin holds tenant-admin, or with assume, takes it for a session. */
export interface TenantAdmin {
  subject: Subject;
  assume?: boolean;
}

export interface SessionLimits {
  maxDuration?: string;
  requireReason?: boolean;
  limits?: Array<{ count: number; per: string; scope?: string }>;
  approval?: {
    approvers: { subjects?: Subject[]; projectAdmins?: boolean; roleHolders?: boolean };
    count?: number;
    expiresAfter?: string;
  };
}

export interface TargetSelector {
  cluster?: string;
  clusterSelector?: { matchLabels?: Record<string, string> };
  envs: string[];
}

/** TenantSettings are a Tenant and what the person may change of it. */
export interface TenantSettings {
  /** platform is set for the Tenant holding the system namespace. */
  platform?: boolean;
  name: string;
  alias: string;
  parent?: string;
  path: string[];
  admins?: TenantAdmin[];
  members?: Member[];
  children: Array<{ name: string; alias: string; projects: number }>;
  projects?: string[];
  home: string;
  sessions?: Record<string, SessionLimits>;
  targets?: TargetSelector[];
  attributes?: Record<string, string>;
  can: { people: boolean; children: boolean; projects: boolean; policies: boolean };
}

const base = '/api/v1/tenant_settings';

export const loadTenantSettings = (name: string): Promise<TenantSettings> =>
  get(`${base}/${name}`, { customError: true });

export const setPeople = (name: string, people: { admins: TenantAdmin[]; members: Member[] }): Promise<TenantSettings> =>
  put(`${base}/${name}/people`, people, true);

export const setPolicies = (
  name: string,
  policies: { sessions: Record<string, SessionLimits>; targets: TargetSelector[]; attributes: Record<string, string> }
): Promise<TenantSettings> => put(`${base}/${name}/policies`, policies, true);

export const addChild = (name: string, child: { name: string; alias?: string }): Promise<TenantSettings> =>
  post(`${base}/${name}/children`, child, true);

export const removeChild = (name: string, child: string): Promise<TenantSettings> =>
  rdelete(`${base}/${name}/children/${child}`, {}, true);

export const addProject = (name: string, project: string): Promise<TenantSettings> =>
  post(`${base}/${name}/projects`, { name: project }, true);

export const removeProject = (name: string, project: string): Promise<TenantSettings> =>
  rdelete(`${base}/${name}/projects/${project}`, {}, true);

export const createTopTenant = (child: { name: string; alias?: string }): Promise<TenantSettings> =>
  post(base, child, true);
