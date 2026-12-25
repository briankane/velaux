// The parts of KubeVela's cluster infrastructure kinds (core.oam.dev/v1beta1) the screens read, as the API has them.

import type {
  DataFlowItem,
  ResourceTreeNode,
  UIParam,
  WorkflowMode,
  WorkflowStep,
  WorkflowStepStatus,
} from '@velaux/data';

import type { OperationPhase, StepStatus, TemplateStep } from '../Operations/types';

export interface Meta {
  name: string;
  namespace?: string;
  creationTimestamp?: string;
  labels?: Record<string, string>;
  // deleting is where it was deleted and is not gone yet.
  deleting?: boolean;
}

export interface Condition {
  type: string;
  status: 'True' | 'False' | 'Unknown';
  reason?: string;
  message?: string;
  lastTransitionTime?: string;
}

export interface BlueprintRef {
  name: string;
  revision?: string;
}

export type PlanePhase = 'Waiting' | 'Progressing' | 'Healthy' | 'Degraded' | 'Failed' | 'Held' | 'Removing';

export interface ClusterPlaneStatus {
  name: string;
  revision?: string;
  phase: PlanePhase;
  message?: string;
  outputs?: Record<string, string>;
  // sources are what the plane reads from outside it, without what they gave.
  sources?: SourceStatus[];
  // application is the Application on the hub that sets the plane up on the cluster.
  application?: string;
  components?: Array<{ name: string; phase?: PlanePhase; message?: string }>;
}

// TriggerStatus is an Operation that a plane starts on a cluster, on a schedule or when an object on the hub changes.
export interface TriggerStatus {
  plane: string;
  name: string;
  // schedule is cron, and a trigger that watches an object has watches instead: its kind and name.
  schedule?: string;
  timeZone?: string;
  watches?: string;
  template: string;
  // message is why it can't fire.
  message?: string;
  nextFire?: string;
  // history is the last few times it fired, the latest first.
  history?: TriggerFiring[];
}

export interface TriggerFiring {
  time: string;
  result: 'Started' | 'Skipped' | 'Failed';
  operation?: string;
  message?: string;
}

// ClusterApplication is an application in one environment, by what it has on a cluster.
export interface ClusterApplication {
  name: string;
  alias?: string;
  project: string;
  env: string;
  health: 'Healthy' | 'Unhealthy' | 'Progressing' | 'Unknown';
  components: Array<{ name: string; message?: string }>;
  // alsoOn are the other clusters it is on.
  alsoOn: string[];
  deployedAt?: string;
}

// SourceStatus is how a source of a plane was last read for a cluster.
export interface SourceStatus {
  name: string;
  // readAt is when the value in use was read. One that is applied as it changes has none.
  readAt?: string;
  // updateAvailable is that it has another value now, which the cluster gets when the plane's workflow next runs.
  updateAvailable?: boolean;
  // message is why it could not be read again.
  message?: string;
}

// Kind says that what is listed with clusters is something else, and is left out for a cluster.
export type Kind = 'SharedInfrastructure';

// Break is a cluster, or a pool, that would lose what it requires, and the blueprint it follows.
export interface Break {
  cluster: string;
  kind?: Kind | 'ClusterPool';
  blueprint?: string;
  version?: string;
}

// FleetCluster is a cluster, or infrastructure that several share, which has a blueprint and planes as a cluster does.
export interface FleetCluster {
  kind?: Kind;
  metadata: Meta;
  spec: { blueprintRef?: BlueprintRef };
  status: {
    connection?: 'Connected' | 'Disconnected' | 'Unknown';
    conditions?: Condition[];
    clusterInfo?: {
      kubernetesVersion?: string;
      platform?: string;
      region?: string;
      nodes?: { total?: number; ready?: number };
    };
    lastProbeTime?: string;
    cloud?: {
      phase?: string;
      version?: string;
      issues?: Array<{ code?: string; message?: string; severity?: string }>;
    };
    assignedBlueprint?: BlueprintRef;
    // dispatchedRevision is the revision last sent to it, which its planes and health are of.
    dispatchedRevision?: string;
    health?: { status?: string; message?: string; planesHealthy?: number; planesTotal?: number };
    planes?: ClusterPlaneStatus[];
    // requirements are those of the revision it is on, then those of the one it is to go to.
    requirements?: RequirementStatus[];
    triggers?: TriggerStatus[];
    // operations are the phases of the Operations the triggers started, of those that are still kept.
    operations?: Record<string, OperationPhase>;
    // rollout is the last that had it.
    rollout?: { name: string; step?: string; from?: string; to: string; putBack?: boolean };
  };
  // The rest is VelaUX's.
  alias?: string;
  // unmanaged is a cluster joined without a SpokeCluster: nothing is known of it but that it is joined.
  unmanaged?: boolean;
  pool?: { name: string; namespace: string };
  // blueprint is the revision it is on, as it was published.
  blueprint?: BlueprintSpec;
  // newest is the newest revision of its blueprint.
  newest?: string;
  // rolling is whether status.rollout is still going.
  rolling?: boolean;
  // shared is what only shared infrastructure has: the names of the settings it sets on each plane, and what requires it.
  shared?: { deletionPolicy: 'delete' | 'orphan'; settings?: Record<string, string[]>; requiredBy: Break[] };
}

export interface BlueprintPlane {
  name: string;
  ref: BlueprintRef;
  dependsOn?: string[];
  // settings are the values the blueprint sets, by name. A value can be a password, so in its place is a number, which two
  // versions share where they set the same.
  settings?: Record<string, number>;
}

// Requirement is a cluster of another blueprint that has to be there, and at which versions of it.
export interface Requirement {
  // name is what the planes read its outputs by.
  name: string;
  blueprint: string;
  version: string;
  // sameLabels are the labels both clusters have to have the same value of.
  sameLabels?: string[];
  use?: 'one' | 'all';
}

export interface RequirementStatus {
  name: string;
  // revision is that of the cluster's blueprint which requires it.
  revision: string;
  blueprint: string;
  version: string;
  use?: 'one' | 'all';
  // clusters are those it was matched with, and the outputs last read of their planes.
  clusters?: Array<{
    name: string;
    kind?: Kind;
    revision?: string;
    planes?: Array<{ name: string; outputs?: Record<string, string> }>;
  }>;
  met: boolean;
  message?: string;
}

// FlowEnd is a plane of a cluster or, between blueprints, of a blueprint.
export interface FlowEnd {
  of: string;
  plane: string;
}

// PlaneFlow is what one plane reads of another. With no items it only waits for it.
export interface PlaneFlow {
  from: FlowEnd;
  to: FlowEnd;
  items: DataFlowItem[];
}

// ClusterMap is clusters and what passes between their planes.
export interface ClusterMap {
  clusters: FleetCluster[];
  flows: PlaneFlow[];
}

// PlaneResource is an object a plane made in a cluster. A Secret has its name and no more.
export interface PlaneResource {
  plane: string;
  component: string;
  cluster: string;
  apiVersion: string;
  kind: string;
  namespace?: string;
  name: string;
  // missing is one that was made and is not there, and unread one that could not be read.
  missing?: boolean;
  unread?: boolean;
  resourceTree: ResourceTreeNode;
}

// HistoryEntry is a rollout that had a cluster, and what it did to it.
export interface HistoryEntry extends RolloutCluster {
  rollout: { name: string; phase?: RolloutPhase; startTime?: string; by?: string };
}

export interface History {
  // entries are the newest first.
  entries: HistoryEntry[];
  // revisions are the blueprint versions the entries name, for what changed between them.
  revisions: Record<string, BlueprintSpec>;
}

// BlueprintChoice is a blueprint a cluster can follow, with its versions, the newest first.
export interface BlueprintChoice {
  name: string;
  latest?: string;
  revisions: Array<{ name: string; version: string }>;
}

export interface BlueprintSpec {
  description?: string;
  requires?: Requirement[];
  planes: BlueprintPlane[];
}

export interface Revision<T> {
  name: string;
  // version is without the v that the name has before it.
  version: string;
  created: string;
  spec: T;
}

export interface BlueprintRevision extends Revision<BlueprintSpec> {
  // flows are what its planes read of the blueprints it requires, and what those that require it read of its own.
  flows?: PlaneFlow[];
  // breaks are the clusters, and the blueprint each follows, that would lose what they require if this blueprint's clusters moved to this version.
  breaks?: Break[];
}

export interface Blueprint {
  metadata: Meta;
  latest?: string;
  revisions: BlueprintRevision[];
  // clusters are those that follow the blueprint, with the revision each is on: none for one that is still to be sent it.
  clusters: Array<{ name: string; kind?: Kind; revision?: string; pinned?: boolean; health?: string }>;
  // rollout is the one moving its clusters now.
  rollout?: string;
  // requiredBy is every blueprint whose newest version requires this one.
  requiredBy?: Array<{ blueprint: string; version: string; clusters: number }>;
  unpublished: Publication & { spec: BlueprintSpec };
}

// SpecChange is a part of a plane or a blueprint that differs from the newest version.
export interface SpecChange {
  // section is the list it is in, or details for what is about the whole.
  section: string;
  name?: string;
  kind: 'added' | 'removed' | 'changed' | 'moved';
  // A value that can be a password is left out of from and to.
  fields?: Array<{ path: string; kind: 'added' | 'removed' | 'changed'; from?: unknown; to?: unknown }>;
}

// Publication is how what is written now stands to what is published.
export interface Publication {
  changed?: boolean;
  changes?: SpecChange[];
  // publishing is a version that was asked for and is not there yet, and problem is why.
  publishing?: string;
  problem?: string;
  // What the person asking may do. A list does not say.
  editable?: boolean;
  publishable?: boolean;
}

export type ParameterType = 'string' | 'int' | 'number' | 'bool';

export interface Parameter {
  name: string;
  // type is left out for anything but a plain value.
  type?: ParameterType;
  required?: boolean;
  description?: string;
  default?: string | number | boolean;
}

// SpecToEdit is all that a plane or a blueprint is written as, for whoever may change it.
export interface SpecToEdit<T> {
  spec: T;
  published?: T;
  steps?: WorkflowStep[];
  // parameters is null where a plane's are more than plain values.
  parameters: Parameter[] | null;
  definitions?: Array<{ name: string; kind: string; usedBy: string[]; version?: string; latest?: boolean }>;
  changes?: SpecChange[];
  version: string;
}

export interface WrittenTrait {
  type: string;
  properties?: any;
}

export interface WrittenComponent {
  name: string;
  type: string;
  properties?: any;
  dependsOn?: string[];
  traits?: WrittenTrait[];
}

export interface WrittenTrigger {
  name: string;
  source: { type: 'cronjob' | 'resource-watcher'; properties?: Record<string, any> };
  filter?: string;
  cooldown?: string;
  operation: { template: string; serviceAccountName: string; parameters?: any };
}

export interface WrittenOutput {
  name: string;
  valueFrom: { component: string; kind?: string; fieldPath: string };
}

// WrittenPlane is a ClusterPlane's spec.
export interface WrittenPlane {
  description?: string;
  namespace?: string;
  parameter?: string;
  components: WrittenComponent[];
  sources?: Array<{ name: string; type: string; properties?: any; autoUpdate?: boolean }>;
  policies?: Array<{ name: string; type: string; properties?: any }>;
  triggers?: WrittenTrigger[];
  outputs?: WrittenOutput[];
  workflow?: { mode?: { steps?: WorkflowMode; subSteps?: WorkflowMode }; steps?: unknown[] };
}

export interface WrittenBlueprintPlane {
  name: string;
  ref: BlueprintRef;
  dependsOn?: string[];
  values?: Record<string, any>;
}

// WrittenBlueprint is a ClusterBlueprint's spec.
export interface WrittenBlueprint {
  description?: string;
  planes?: WrittenBlueprintPlane[];
  requires?: Requirement[];
}

export interface PlaneRead {
  from: { component?: string; plane?: string; source?: string };
  to: { component?: string; plane?: string };
  items: DataFlowItem[];
}

export interface PlaneComponent {
  name: string;
  type: string;
  dependsOn?: string[];
  phase?: PlanePhase;
  message?: string;
  traits?: Array<{ type: string; healthy: boolean; message?: string }>;
}

export interface PlaneWorkflow {
  mode: string;
  phase?: string;
  message?: string;
  suspend: boolean;
  startTime?: string;
  endTime?: string;
  // steps are those the run has reached, and spec every step as written.
  steps: WorkflowStepStatus[];
  spec: TemplateStep[];
}

// PlaneDetail is a plane on a cluster in full. The Application that sets it up is in namespace on the hub.
export interface PlaneDetail {
  name: string;
  revision?: string;
  phase?: PlanePhase;
  message?: string;
  application?: string;
  namespace?: string;
  components: PlaneComponent[];
  policies?: Array<{ name: string; type: string }>;
  workflow?: PlaneWorkflow;
  // reads are what its components read of each other, of sources and of other planes, and what other planes read of them.
  reads?: PlaneRead[];
}

export interface PlaneSpec {
  description?: string;
  namespace?: string;
  components: Array<{ name: string; type: string; dependsOn?: string[]; traits?: string[] }>;
  policies?: Array<{ name: string; type: string }>;
  // workflow is its own, or the one it is set up by without one.
  workflow?: { mode: string; steps: TemplateStep[] };
  reads?: PlaneRead[];
  outputs?: Array<{ name: string; component?: string }>;
  parameters?: Parameter[];
  // autoUpdate is that a changed value is applied at once.
  sources?: Array<{ name: string; type: string; autoUpdate?: boolean }>;
  triggers?: Array<{ name: string; type: string; template: string; serviceAccount: string }>;
}

export interface Plane {
  metadata: Meta;
  latest?: string;
  revisions: Array<Revision<PlaneSpec>>;
  // usedBy is every published blueprint version that has the plane, the newest first, and the plane's revision in each.
  usedBy: Array<{ blueprint: string; revision: string; newest?: boolean; plane: string }>;
  // clusters are those the plane is on, and at which of its revisions.
  clusters: Array<{ name: string; kind?: Kind; revision: string }>;
  unpublished: Publication & { spec: PlaneSpec };
}

// RolloutStep is a step as everybody may see it, without what it is set to.
export type RolloutStep = TemplateStep & { alias?: string };

// Strategy is a ClusterRolloutStrategy.
export interface Strategy {
  metadata: Meta;
  description?: string;
  steps: RolloutStep[];
  // rollouts is how many have gone by it. Those running have their steps already, and those waiting take them as they start.
  rollouts?: number;
  running?: string[];
  waiting?: string[];
  lastUsed?: string;
  // editable is whether the person asking may change it. A list does not say.
  editable?: boolean;
}

export interface StrategyDraft {
  namespace?: string;
  name: string;
  description?: string;
  steps: WorkflowStep[];
}

// RolloutDraft is a rollout whose steps are edited before it starts.
export interface RolloutDraft {
  namespace?: string;
  // targets are the blueprints it is for, and strategy the one its steps are a copy of.
  targets: BlueprintRef[];
  strategy?: string;
  breakRequirements?: boolean;
  steps: WorkflowStep[];
}

export type MemberPhase = 'Creating' | 'Joining' | 'Ready' | 'NotReady' | 'Leaving';

// PoolUpdateStrategy bounds how clusters made from another template are replaced. A bound is a number, or a part such as 25%.
export interface PoolUpdateStrategy {
  type?: 'RollingUpdate' | 'OnDelete';
  maxSurge?: number | string;
  maxUnavailable?: number | string;
}

export interface Pool {
  metadata: Meta;
  spec: {
    replicas?: number;
    autoscaling?: { minReplicas: number; maxReplicas: number; scaleDownAfter?: string };
    updateStrategy?: PoolUpdateStrategy;
    template: { spec: { blueprintRef?: BlueprintRef } };
  };
  status: {
    replicas: number;
    readyReplicas: number;
    desiredReplicas: number;
    outdatedReplicas?: number;
    metrics?: Array<{ resource: string; average: number; target: number }>;
    lastScaleTime?: string;
    message?: string;
    // A member's requires is the shared infrastructure it was made with.
    members?: Array<{
      name: string;
      index?: number;
      phase: MemberPhase;
      outdated?: boolean;
      requires?: string[];
      message?: string;
    }>;
    // requirements are what its clusters' blueprint requires. No cluster is made until all are met.
    requirements?: RequirementStatus[];
  };
}

export type RolloutPhase = 'Pending' | 'Progressing' | 'Paused' | 'RollingBack' | 'Succeeded' | 'Failed' | 'RolledBack';
export type RolloutClusterStatus = 'Waiting' | 'Moving' | 'Moved' | 'Failed' | 'PassedOver';
// resume lets a step that waits go on, and unpause a rollout that was paused.
export type RolloutAction = 'pause' | 'unpause' | 'resume' | 'terminate';

export interface RolloutCluster {
  name: string;
  kind?: Kind;
  step?: string;
  from?: string;
  to: string;
  movedAt?: string;
  healthySince?: string;
  putBack?: boolean;
  status: RolloutClusterStatus;
  message?: string;
}

export interface RolloutCounts {
  total: number;
  updated: number;
  putBack: number;
  failed: number;
}

// RolloutChild is a rollout that a step of another started, as that has it on record. One step may start several.
export interface RolloutChild {
  name: string;
  // step is the step that started it: in a loop, the pass.
  step: string;
  blueprint: string;
  revision: string;
  strategy?: string;
  phase?: RolloutPhase;
  message?: string;
  counts?: RolloutCounts;
  startTime?: string;
  completionTime?: string;
}

export interface Rollout {
  metadata: Meta;
  spec: {
    // targetBlueprint is left out where the rollout's steps start others, and targetBlueprints is what those are for.
    targetBlueprint?: BlueprintRef;
    targetBlueprints?: BlueprintRef[];
    strategyRef?: { name: string };
    // workflow is set where the steps are the rollout's own.
    workflow?: { steps: TemplateStep[] };
    paused?: boolean;
    invoker?: { user: string };
  };
  status: {
    phase?: RolloutPhase;
    message?: string;
    targetRevision?: string;
    // targetBlueprints are those of the spec, with the versions settled as it started.
    targetBlueprints?: BlueprintRef[];
    steps?: TemplateStep[];
    workflow?: { suspend?: boolean; steps?: StepStatus[] };
    counts?: RolloutCounts;
    clusters?: RolloutCluster[];
    // children are the rollouts its steps have started, in that order.
    children?: RolloutChild[];
    // parent is the rollout that started this one.
    parent?: { name: string; step: string };
    requests?: Array<{ action: 'Resume' | 'Terminate'; step?: string; by?: string; time?: string }>;
    startTime?: string;
    completionTime?: string;
  };
  // The rest is VelaUX's. childRollouts are its children in full, for their own steps and clusters.
  childRollouts?: Rollout[];
  // may is what the person asking may do to it now. A list does not say.
  may?: RolloutAction[];
}

export interface WrittenMetric {
  type: 'Utilization';
  resource: 'cpu' | 'memory';
  target: number;
  memberCapacity?: string;
}

export interface WrittenConnection {
  type: string;
  credentialProvider?: { name: string; config?: Record<string, any>; configFrom?: unknown[] };
  [other: string]: unknown;
}

// WrittenTemplate is what each cluster of a pool is made from.
export interface WrittenTemplate {
  namePrefix?: string;
  labels?: Record<string, string>;
  placementLabels?: Record<string, string>;
  components: WrittenComponent[];
  spec: {
    blueprintRef?: BlueprintRef;
    credential?: WrittenConnection;
    deletionPolicy?: 'detach' | 'orphan';
    probeIntervalSeconds?: number;
    probeTimeoutSeconds?: number;
    [other: string]: unknown;
  };
}

export interface WrittenPool {
  replicas?: number;
  autoscaling?: { minReplicas: number; maxReplicas: number; metrics: WrittenMetric[]; scaleDownAfter?: string };
  drainTimeout?: string;
  updateStrategy?: PoolUpdateStrategy;
  template: WrittenTemplate;
}

export interface WrittenShared {
  blueprintRef: BlueprintRef;
  // values are by the name of a plane.
  values?: Record<string, Record<string, any>>;
  deletionPolicy?: 'delete' | 'orphan';
}

// SetupToEdit is all that a pool or shared infrastructure is written as, for whoever may change it.
export interface SetupToEdit<T> {
  spec: T;
  labels?: Record<string, string>;
  // readBy is the pools that make their clusters with outputs of shared infrastructure, each as plane.output.
  readBy?: Array<{ pool: string; reads: string[]; waits?: boolean }>;
  version: string;
}

export interface CredentialProvider {
  name: string;
  // settings is the form for what it takes, or null where a form cannot hold all of it.
  settings?: UIParam[] | null;
}
