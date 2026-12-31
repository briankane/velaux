import type { ResourceTreeNode, UIParam } from '@velaux/data';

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

/** Removal is how the removal of a Tenant or a Project stands. Until it is Going, all of it is as it was. */
export interface Removal {
  state: 'Going' | 'Waiting' | 'Running' | 'Failed';
  deleted: string;
  /** reason is what it waits for, where that is no Operation. */
  reason?: string;
  operation?: string;
  canOpen?: boolean;
  canRestart?: boolean;
  restartRefused?: boolean;
}

/** TenantUpgrade is a Tenant's move to a later version of its blueprint that waits. Until it goes on, the Tenant stays at from. */
export interface TenantUpgrade {
  state: 'Waiting' | 'Running' | 'Failed';
  from: string;
  /** to is left out where nothing says which version it moves to. */
  to?: string;
  started: string;
  /** reason is what it waits for, where that is no Operation. */
  reason?: string;
  operation?: string;
  canOpen?: boolean;
  canRestart?: boolean;
  restartRefused?: boolean;
}

/** UpgradeHook is the OperationTemplate that runs before a Tenant moves to a version, and the step in which it moves. */
export interface UpgradeHook {
  template: string;
  step: string;
  from: string;
  to: string;
}

/** RemovalHook is the OperationTemplate that runs first, and the step in which the Tenant or Project goes. */
export interface RemovalHook {
  template: string;
  step: string;
}

/** TenantChild is a Tenant directly below. */
export interface TenantChild {
  name: string;
  alias: string;
  projects: number;
  allowedDestinations?: DestinationSelector[];
  hubOnly?: boolean;
  removal?: Removal;
  upgrade?: TenantUpgrade;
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
  removal?: Removal;
  projectRemovals?: Record<string, Removal>;
  upgrade?: TenantUpgrade;
  /** childHook and projectHook are what runs before a Tenant below, or a project, is removed. */
  childHook?: RemovalHook;
  projectHook?: RemovalHook;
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
  policies: {
    sessions: Record<string, SessionLimits>;
    allowedDestinations: DestinationSelector[];
    attributes: Record<string, string>;
  }
): Promise<TenantSettings> => put(`${base}/${name}/policies`, policies, true);

export const setSharing = (name: string, project: string, rules: SharingRule[]): Promise<TenantSettings> =>
  put(`${base}/${name}/sharing`, { project: project || undefined, rules }, true);

export const addChild = (name: string, child: { name: string; alias?: string }): Promise<TenantSettings> =>
  post(`${base}/${name}/children`, child, true);

export const removeChild = (name: string, child: string): Promise<TenantSettings> =>
  rdelete(`${base}/${name}/children/${child}`, {}, true);

/** restartRemoval runs the failed Operation that removes a Tenant, or one of its projects, again. */
export const restartRemoval = (name: string, project?: string): Promise<unknown> =>
  post(`${base}/${name}/removal/restart${project ? `?project=${encodeURIComponent(project)}` : ''}`, {}, true);

/** restartUpgrade runs the failed Operation that a Tenant's upgrade waits for again. */
export const restartUpgrade = (name: string): Promise<unknown> => post(`${base}/${name}/upgrade/restart`, {}, true);

export const addProject = (name: string, project: string): Promise<TenantSettings> =>
  post(`${base}/${name}/projects`, { name: project }, true);

export const removeProject = (name: string, project: string): Promise<TenantSettings> =>
  rdelete(`${base}/${name}/projects/${project}`, {}, true);

export const createTopTenant = (child: { name: string; alias?: string }): Promise<TenantSettings> =>
  post(base, child, true);

/** AccessLevel is what a role selects: everything matching each field set. A single definition or function has a name. */
export interface AccessLevel {
  tree: 'definition' | 'package' | 'template' | 'operation';
  /** module is a definition's module, or a package. */
  module?: string;
  /** type is a definition's type, what a function does, or an operation's impact. */
  type?: string;
  groups?: string[];
  set?: string;
  /** version is the API version a module's definition is shipped under. */
  version?: string;
  /** prerelease is an alpha or beta. A module's level with neither is its stable versions. */
  prerelease?: boolean;
  name?: string;
}

/** AccessNode is a level or a single thing there is to tick, with the role that grants it. */
export interface AccessNode extends AccessLevel {
  role: string;
  /** deprecated is "true", or what to use instead. */
  deprecated?: string;
}

/** AccessScope is what the Tenant may use, what all its projects get, or what one gets on top. */
export type AccessScope = 'limit' | 'tenant' | 'project';

export interface TenantAccess {
  scope: AccessScope;
  project?: string;
  projects: string[];
  nodes: AccessNode[];
  ticked: string[];
  /** above is what a level above gives already, and who. */
  above: Array<AccessLevel & { from: string }>;
  limited?: boolean;
  can: boolean;
  canLimit?: boolean;
}

export const loadAccess = (name: string, scope: AccessScope, project?: string): Promise<TenantAccess> =>
  get(`${base}/${name}/access`, { params: { scope, project }, customError: true });

export const setAccess = (
  name: string,
  change: { scope: AccessScope; project?: string; was: string[]; ticked: string[]; limited?: boolean }
): Promise<TenantAccess> => put(`${base}/${name}/access`, change, true);

export type Impact = 'safe' | 'disruptive' | 'irreversible';

/** OperatingRole is what a project role runs and approves, by impact. */
export interface OperatingRole {
  role: string;
  run: Impact[];
  approve: Impact[];
}

/** OperatedCluster is a cluster a project deploys to and the project roles that run operations there. */
export interface OperatedCluster {
  name: string;
  roles: string[];
}

export interface TenantOperators {
  roles: OperatingRole[];
  clusters?: OperatedCluster[];
  canRoles: boolean;
  canClusters: boolean;
}

export const loadOperators = (name: string, project?: string): Promise<TenantOperators> =>
  get(`${base}/${name}/operators`, { params: { project }, customError: true });

export const setOperators = (
  name: string,
  change: {
    project?: string;
    wasRoles?: OperatingRole[];
    roles?: OperatingRole[];
    wasClusters?: OperatedCluster[];
    clusters?: OperatedCluster[];
  }
): Promise<TenantOperators> => put(`${base}/${name}/operators`, change, true);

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

/** PlatformRule is one of the Platform's rules: a cluster-wide kind, or a namespace of its own, that Tenants may use. */
export interface PlatformRule {
  kind: 'cluster' | 'namespace';
  config?: string;
  name: string;
  title?: string;
  write?: Array<{ kind: string; names?: string[] }>;
  read?: string[];
  namespaces?: string[];
  /** clusters are those it covers, or none for all. */
  clusters?: string[];
  /** ownNames holds what is written to names starting with the project's Tenant. */
  ownNames?: boolean;
  tenants?: string[];
  projects?: string[];
}

/** TenantRule is a rule a Tenant was given. from says who gives it already, where it is not chosen here. */
export interface TenantRule extends PlatformRule {
  taken?: boolean;
  from?: string;
}

export interface TenantRules {
  rules: TenantRule[];
  can: boolean;
}

export const loadRules = (name: string, scope: AccessScope, project?: string): Promise<TenantRules> =>
  get(`${base}/${name}/rules`, { params: { scope, project }, customError: true });

export const setRules = (
  name: string,
  change: { scope: AccessScope; project?: string; was: string[]; taken: string[] }
): Promise<TenantRules> => put(`${base}/${name}/rules`, change, true);

/** RulePlace is a Tenant a rule may be for, and its own projects. */
export interface RulePlace {
  name: string;
  alias: string;
  parent?: string;
  projects: string[];
}

export interface PlatformRules {
  rules: PlatformRule[];
  /** tenants come each after the one above it. */
  tenants: RulePlace[];
  /** can is whether the hub lets the person change whom one is for. */
  can: boolean;
}

const platformBase = '/api/v1/platform_rules';

export const loadPlatformRules = (): Promise<PlatformRules> => get(platformBase, { customError: true });

/** InUse is an application using what its project may no longer. */
export interface InUse {
  namespace: string;
  application: string;
  project: string;
  uses: string[];
  since: string;
}

export const loadInUse = (): Promise<{ applications: InUse[] }> => get(`${platformBase}/in_use`, { customError: true });

export const setRuleFor = (change: {
  kind: string;
  config: string;
  name: string;
  wasTenants: string[];
  wasProjects: string[];
  tenants: string[];
  projects: string[];
}): Promise<PlatformRules> => put(platformBase, change, true);

/** BlueprintRef names a Tenant blueprint, at a version or with none the newest. */
export interface BlueprintRef {
  name: string;
  namespace?: string;
  version?: string;
}

/** PlaneSets are the components a plane sets up once for a Tenant, for each project or for each destination. */
export interface PlaneSets {
  scope: 'tenant' | 'project' | 'destination';
  components: string[];
  /** exposed says of a component whether a Tenant's people are shown nothing of it or may read it. */
  exposed?: Record<string, 'Hidden' | 'Detail'>;
}

export interface BlueprintPlane {
  name: string;
  title: string;
  version: string;
  /** after names the planes that go first. */
  after?: string[];
  sets: PlaneSets[];
}

export interface PlatformBlueprint {
  name: string;
  namespace: string;
  title: string;
  description?: string;
  /** revisions are the published versions, the newest first. */
  revisions: Array<{ version: string; planes: BlueprintPlane[] }>;
}

export interface PlatformPlane {
  name: string;
  namespace: string;
  title: string;
  description?: string;
  version: string;
  sets: PlaneSets[];
  usedBy: string[];
}

/** TenantFollows is the blueprint a Tenant follows and how that is doing. */
export interface TenantFollows {
  name: string;
  alias: string;
  depth: number;
  /** own is the blueprint named on the Tenant itself. */
  own?: BlueprintRef;
  title?: string;
  version?: string;
  /** from is the Tenant above that names it. */
  from?: string;
  fromDefault?: boolean;
  /** values is set where the Tenant differs from the blueprint. */
  values?: boolean;
  notReady?: number;
  problem?: string;
  /** upgrade is its move to version, where that waits. */
  upgrade?: TenantUpgrade;
}

export interface PlatformBlueprints {
  default?: BlueprintRef;
  tenants: TenantFollows[];
  blueprints: PlatformBlueprint[];
  planes: PlatformPlane[];
  can: boolean;
}

export type PlaneValues = Record<string, Record<string, any>>;

/** PlaneForm is what may be set on a plane: inherited is what a Tenant gets with nothing set, values what is set for it. */
export interface PlaneForm {
  name: string;
  title: string;
  uiSchema?: UIParam[];
  problem?: string;
  inherited?: Record<string, any>;
  values?: Record<string, any>;
}

const blueprintsBase = '/api/v1/platform_blueprints';

export const loadBlueprints = (): Promise<PlatformBlueprints> => get(blueprintsBase, { customError: true });

export const setDefaultBlueprint = (change: { was?: BlueprintRef; to?: BlueprintRef }): Promise<PlatformBlueprints> =>
  put(`${blueprintsBase}/default`, change, true);

export const loadBlueprintForm = (
  tenant: string,
  ref?: BlueprintRef
): Promise<{ planes: PlaneForm[]; upgradeHook?: UpgradeHook }> =>
  get(`${blueprintsBase}/tenants/${tenant}/form`, { params: ref || {}, customError: true });

export const setTenantBlueprint = (
  tenant: string,
  change: { was?: BlueprintRef; to?: BlueprintRef; wasValues: PlaneValues; values: PlaneValues }
): Promise<PlatformBlueprints> => put(`${blueprintsBase}/tenants/${tenant}`, change, true);

/** SetUpPlane is a plane the Platform set up for a Tenant, as the Tenant's own admins see it. */
export interface SetUpPlane {
  title: string;
  version: string;
  /** sharedWith is the Tenant above it is set up once for. */
  sharedWith?: string;
  sets: PlaneSets[];
  /** notReady are the places it is not set up in yet. */
  notReady?: string[];
  /** hidden is set, for the Platform's admins, where the Tenant's own people are shown nothing of it. */
  hidden?: boolean;
  /** settings are those marked for showing, and values what they came to. */
  settings?: UIParam[];
  values?: Record<string, any>;
}

export const loadSetUp = (name: string): Promise<{ planes: SetUpPlane[] }> =>
  get(`${base}/${name}/set_up`, { customError: true });

export interface GraphPlane {
  name: string;
  title: string;
  version: string;
  /** after names the planes there that go first. */
  after?: string[];
  health: 'healthy' | 'notReady' | 'unknown';
  message?: string;
}

/** TenantGraph is a Tenant, the Tenants directly below, and what the Platform set up in each place. */
export interface TenantGraph {
  name: string;
  alias: string;
  children: Array<{ name: string; alias: string }>;
  /** place is <cluster>/<namespace>; sharedWith is the Tenant above it is set up once for. */
  places: Array<{ place: string; project?: string; sharedWith?: string; planes: GraphPlane[] }>;
}

export const loadTenantGraph = (name: string): Promise<TenantGraph> =>
  get(`${base}/${name}/graph`, { customError: true });

/** TenantResource is an object the Platform set up for a Tenant, with what was made for it below. */
export interface TenantResource {
  plane?: string;
  component?: string;
  /** project is the project it was made for. */
  project?: string;
  /** exposed is how much of it the Tenant's own people are shown, and readAs the project it is read in. */
  exposed?: 'Hidden' | 'Name' | 'Detail';
  readAs?: string;
  missing?: boolean;
  unread?: boolean;
  tree: ResourceTreeNode;
}

export const loadTenantResources = (name: string): Promise<{ resources: TenantResource[]; all?: boolean }> =>
  get(`${base}/${name}/resources`, { customError: true });
