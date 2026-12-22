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

/** DestinationSelector takes in the clusters named and those with every label. */
export interface DestinationSelector {
  clusters?: string[];
  clusterSelector?: { matchLabels?: Record<string, string> };
  envs: string[];
}

/** TenantCluster is a cluster a Tenant may be given. */
export interface TenantCluster {
  name: string;
  alias?: string;
  labels?: Record<string, string>;
}

/** SharingRule shares objects, by name with globs, with other Tenants or their projects. */
export interface SharingRule {
  with: { tenants?: string[]; projects?: string[] };
  configs?: string[];
  configMaps?: string[];
  secrets?: string[];
  objects?: Array<{ kind: string; names: string[]; verbs: string[] }>;
}

/** Sharing is a rule of a project or, with none named, of the Tenant; closed says what of it reaches nobody. */
export interface Sharing {
  project?: string;
  rule: SharingRule;
  closed?: string[];
}

/** Connection is what the Platform lets one Tenant share with another. */
export interface Connection {
  name: string;
  from: string;
  to: string;
  configs?: boolean;
  configMaps?: boolean;
  secrets?: boolean;
  rules?: Array<{ kinds: string[]; verbs: string[] }>;
}

/** TenantChild is a Tenant directly below. */
export interface TenantChild {
  name: string;
  alias: string;
  projects: number;
  allowedDestinations?: DestinationSelector[];
  hubOnly?: boolean;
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
  children: TenantChild[];
  projects?: string[];
  /** home is the namespace of the Tenant's shared Configs and definitions, homeProject the project sharing it. */
  home: string;
  homeProject?: string;
  sharing?: Sharing[];
  connections?: Connection[];
  sessions?: Record<string, SessionLimits>;
  allowedDestinations?: DestinationSelector[];
  /** hubOnly is set when neither it nor a Tenant above was allowed any destination. */
  hubOnly?: boolean;
  attributes?: Record<string, string>;
  /** clusters are those the person may give the Tenant, local being the hub. */
  clusters?: TenantCluster[];
  can: { people: boolean; children: boolean; projects: boolean; policies: boolean };
}

const base = '/api/v1/tenant_settings';

export const loadTenantSettings = (name: string): Promise<TenantSettings> =>
  get(`${base}/${name}`, { customError: true });

export const setPeople = (
  name: string,
  people: { admins: TenantAdmin[]; members: Member[] }
): Promise<TenantSettings> => put(`${base}/${name}/people`, people, true);

export const setPolicies = (
  name: string,
  policies: { sessions: Record<string, SessionLimits>; allowedDestinations: DestinationSelector[]; attributes: Record<string, string> }
): Promise<TenantSettings> => put(`${base}/${name}/policies`, policies, true);

export const setSharing = (name: string, project: string, rules: SharingRule[]): Promise<TenantSettings> =>
  put(`${base}/${name}/sharing`, { project: project || undefined, rules }, true);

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

/** AccessState is what a Tenant's projects, or one of them, may do with a thing. */
export type AccessState = 'notAllowed' | 'canBeGiven' | 'given';

/** AccessThing is one definition or package function, by the role that grants it. */
export interface AccessThing {
  role: string;
  kind: string;
  name: string;
  group?: string;
  privileged?: boolean;
  /** effect is what a function does: read, list or write. */
  effect?: string;
  state: AccessState;
  why: string;
  /** allowedAbove is false where a Tenant above does not allow it; givenAbove is set where a level above gives it. */
  allowedAbove: boolean;
  givenAbove: boolean;
}

export interface TenantAccess {
  tenant: string;
  project?: string;
  projects: string[];
  /** hubDefault is the role every project no Tenant limits holds. */
  hubDefault?: string;
  things: AccessThing[];
  canLimit: boolean;
  canGive: boolean;
}

export const loadAccess = (name: string, project?: string): Promise<TenantAccess> =>
  get(`${base}/${name}/access`, { params: { project }, customError: true });

export const setAccess = (
  name: string,
  change: { project?: string; roles: string[]; state: AccessState }
): Promise<TenantAccess> => put(`${base}/${name}/access`, change, true);

/** Readable is something a Tenant's projects, or one of them, may read from outside their own namespaces. */
export interface Readable {
  kind: string;
  name: string;
  alias?: string;
  template?: string;
  /** from is who holds it, and namespace where. */
  from: string;
  namespace: string;
  /** private keeps one the Tenant holds itself (own) from the projects below. */
  private?: boolean;
  own?: boolean;
  /** use is set where it may be changed too. */
  use?: boolean;
}

export interface TenantReadables {
  items: Readable[];
  canShare: boolean;
}

export const loadReadables = (name: string, project?: string): Promise<TenantReadables> =>
  get(`${base}/${name}/readables`, { params: { project }, customError: true });

export const setPrivate = (
  name: string,
  change: { kind: string; name: string; private: boolean }
): Promise<TenantReadables> => put(`${base}/${name}/readables`, change, true);
