// The parts of KubeVela's Operation and OperationTemplate (core.oam.dev/v2alpha1) the screens read, as the API has them.

import type { Placed } from '../../api/clusterInfra';
import type { UIParam } from '@velaux/data';

// noEnvironment stands for the environment of an Operation that is in none. No environment can have the name.
export const noEnvironment = '-';

export type Impact = 'Safe' | 'Disruptive' | 'Irreversible';
export type OperationPhase = 'Pending' | 'Running' | 'Suspended' | 'Succeeded' | 'Failed' | 'Cancelled';
export type OperationAction = 'restart' | 'resume' | 'suspend' | 'terminate' | 'approve' | 'skip';

// ActionRequest is how far an action goes: which cluster and step, and how a restart is to go about it.
export interface ActionRequest {
  cluster?: string;
  step?: string;
  only?: boolean;
  failedOnly?: boolean;
  refreshInputs?: boolean;
  force?: boolean;
}

// RestartCheck is what KubeVela would say to a restart. An empty one goes ahead.
export interface RestartCheck {
  refused?: string;
  needsForce?: boolean;
  // reason is why it needs force, in KubeVela's words.
  reason?: string;
  // causes are what is in the way, one at a time, where KubeVela says.
  causes?: OperationCause[];
}

export interface OperationCause {
  type: string;
  cluster?: string;
  step?: string;
  message?: string;
}

export type TargetKind = 'Component' | 'Application' | 'Tenant' | 'Project' | 'Addon' | 'Cluster';

// Point is where in a cluster's life its pool runs an Operation that it waits for.
export type Point = 'join' | 'beforeUpdate' | 'afterUpdate' | 'beforeRemove';

export type StepMode = 'StepByStep' | 'DAG';

export interface TemplateStep {
  name: string;
  type: string;
  meta?: { alias?: string; description?: string; impact?: Impact };
  if?: string;
  dependsOn?: string[];
  inputs?: Array<{ from: string }>;
  outputs?: Array<{ name: string }>;
  mode?: StepMode;
  subSteps?: TemplateStep[];
  forEach?: { items?: unknown; from?: string; key?: string[]; mode?: StepMode };
}

export interface StepAttempt {
  attemptNumber: number;
  phase: string;
  message?: string;
  startTime: string;
}

export interface StepStatus {
  name: string;
  type: string;
  phase?: string;
  message?: string;
  firstExecuteTime?: string;
  lastExecuteTime?: string;
  attempts?: StepAttempt[];
  // subSteps are a group's steps, or a loop's passes.
  subSteps?: StepStatus[];
}

export interface OperationChild {
  name: string;
  // step is the step that started it: in a loop, the pass.
  step: string;
  template: string;
  component: string;
  cluster: string;
  phase?: OperationPhase;
  message?: string;
}

export interface OperationWorkflow {
  cluster: string;
  status: string;
  suspend?: boolean;
  message?: string;
  mode?: { steps?: StepMode; subSteps?: StepMode };
  steps: StepStatus[];
  children?: OperationChild[];
}

export interface OperationAttempt {
  action: OperationAction;
  by?: string;
  // person is who was in the role that by is, where it is one.
  person?: string;
  cluster?: string;
  step?: string;
  failedOnly?: boolean;
  only?: boolean;
  refreshInputs?: boolean;
  startTime?: string;
  endTime?: string;
  refused?: string;
}

export interface StepRef {
  cluster: string;
  step: string;
}

// Actor is who did what an Operation is for, with who was in the role that user is, where it is one. It is empty where no one
// person did.
export interface Actor {
  user?: string;
  person?: string;
}

export interface Operation {
  metadata: {
    name: string;
    namespace: string;
    uid?: string;
    creationTimestamp: string;
    labels?: Record<string, string>;
    ownerReferences?: Array<{ kind: string; name: string; controller?: boolean; uid?: string }>;
  };
  spec: {
    template: string;
    target?: { kind: TargetKind; name: string; application?: string; tenant?: string };
    // person is who was in the role that user is, where it is one.
    invoker?: { user: string; person?: string };
    clusters: string[];
    // migration is a change of type: of the target, or of the part of it at the path that part is.
    migration?: { part?: string; from: string; to: string; revision: string; changedBy?: string };
    // removal is set where it removes its target.
    removal?: {
      uid: string;
      // removedBy is unset where nobody is on record, and status.removedBy is then whoever removes it again.
      removedBy?: Actor;
      application?: { clusters?: string[] };
      // component has a part where only that part of the component leaves.
      component?: { part?: string };
    };
    // upgrade is set where it upgrades its target, an addon, a Tenant or a cluster.
    upgrade?: { uid: string; from: string; to: string; changedBy?: Actor };
    // pool is set where a cluster of a pool waits for it.
    pool?: { name: string; cluster: string; when: Point };
  };
  status: {
    // phase is empty until KubeVela has taken the Operation up.
    phase?: OperationPhase;
    message?: string;
    startTime?: string;
    completionTime?: string;
    // waitsFor is the Operation that has the target, while this one is Pending on it.
    waitsFor?: { operation: string; cluster: string };
    startsAt?: string;
    starting?: StepRef[];
    template?: {
      name: string;
      namespace: string;
      spec: {
        description?: string;
        approval?: unknown;
        workflow: { steps: TemplateStep[]; mode?: { steps?: StepMode; subSteps?: StepMode } };
      };
    };
    resolved?: { parameters?: Record<string, unknown>; runAs?: string };
    approval?: {
      waitingFor?: StepRef[];
      needed?: number;
      since?: string;
      expiresAt?: string;
      approvals?: Array<{ by: string; time: string }>;
      restartedBy?: string;
    };
    workflows?: OperationWorkflow[];
    attempts?: OperationAttempt[];
    droppedAttempts?: number;
    request?: { action: OperationAction; by: string };
    removedBy?: Actor;
    // skipped is set once what waited for it goes on without it. It has no by where the template's timeout did it.
    skipped?: { by?: string; time: string };
  };
  // The rest is VelaUX's: where the Operation is, and what the person asking may do to it now.
  // env is empty for one that removes a Tenant, a Project or an addon, or upgrades an addon or a Tenant.
  env: string;
  // sharedNamespace is whether other environments have its namespace too, with nothing to say which it is for.
  sharedNamespace?: boolean;
  // appName is VelaUX's name for the application it runs against, where that is one of VelaUX's.
  appName?: string;
  // on is the cluster, pool or shared infrastructure it is shown under, where it is under one.
  on?: Placed;
  project: string;
  may: OperationAction[];
  // approvalRefused is why the person may not give the approval it waits for.
  approvalRefused?: string;
  // dropped is whether nothing waits for it any more: its application has moved on from the migration it did not finish, its
  // addon from the upgrade, or the cluster of a pool from the change that waited for it.
  dropped?: boolean;
  // targetAlias is what people call the Tenant it removes or upgrades.
  targetAlias?: string;
  you: string;
  // loops are its forEach steps by cluster, then by step: their items and labels, and the item each pass ran for.
  loops?: Record<string, Record<string, Loop>>;
  // logged are the names of the steps with logs, by cluster.
  logged?: Record<string, string[]>;
}

// ContainerLogs are the last lines a container logged. One with no pod is what KubeVela itself logged for the step.
export interface ContainerLogs {
  cluster?: string;
  pod?: string;
  container?: string;
  lines: string[];
  // unread is why they could not be read, or not all of them.
  unread?: string;
}

export interface StepLogs {
  containers: ContainerLogs[];
  // url is where the logs are, where the step says they are at one.
  url?: string;
}

export interface Loop {
  mode: string;
  items?: unknown[];
  labels?: string[];
  iterations?: Record<string, number>;
}

export interface ListedOperations {
  operations: Operation[];
  // unreadable are the environments whose Operations could not be read.
  unreadable: string[];
}

// Offer is an OperationTemplate the person may run on an application, in one of its environments.
export interface Offer {
  // id is the template's name with the namespace it is in.
  id: string;
  env: string;
  name: string;
  description?: string;
  impact: Impact;
  approval?: OfferedApproval;
  startSuspended?: boolean;
  startDelay?: string;
  // suspendTargetReconciliation is whether KubeVela leaves the target as the steps make it until a run is over.
  suspendTargetReconciliation?: boolean;
  // runOnce is whether it runs once, on the hub, whichever clusters the application is in.
  runOnce?: boolean;
  // targets are the components it may be run on, or the whole application where one names none.
  targets: Array<{ component?: string; type?: string }>;
}

export interface OfferedApproval {
  count?: number;
  // before is the step a run waits before, or empty for the first.
  before?: string;
  rules?: Array<{ when: string; count?: number }>;
  expiresAfter?: string;
}

export interface OfferedStep {
  name: string;
  type: string;
  alias?: string;
  description?: string;
  impact?: Impact;
  if?: string;
  loop?: boolean;
  // parallelPasses is whether a loop runs for its items at the same time.
  parallelPasses?: boolean;
  // dependsOn are the steps it waits for, where the steps run in parallel.
  dependsOn?: string[];
  // parallel is whether a group's steps run at the same time.
  parallel?: boolean;
  steps?: OfferedStep[];
}

export interface OfferedCluster {
  name: string;
  alias?: string;
  // labels are only those the platform shows to projects: a cluster may have others.
  labels?: Record<string, string>;
  // disconnected is set where KubeVela knows it is down, so a run on several clusters fails there at once.
  disconnected?: boolean;
}

export interface OfferDetail extends Offer {
  uiSchema?: UIParam[];
  // parallel is whether steps run at the same time, but for those that wait for others.
  parallel?: boolean;
  steps: OfferedStep[];
  clusters: OfferedCluster[];
  // account is the template's own ServiceAccount, where its steps run as one.
  account?: string;
}

// AccessRule is access to Kubernetes resources, as RBAC writes it.
export interface AccessRule {
  apiGroups: string[];
  resources: string[];
  verbs: string[];
  resourceNames?: string[];
}

// Access is what gives a template's account its access in an environment's namespace.
export interface Access {
  account: string;
  namespace: string;
  // application is the one that gives it, or empty where VelaUX leaves what is there alone.
  application?: string;
  // rules are all the account may do there afterwards.
  rules: AccessRule[];
  // added are the rules the application doesn't have yet, which the namespaces in alsoIn get too.
  added?: AccessRule[];
  alsoIn?: string[];
  mayGrant: boolean;
  why?: string;
  yaml: string;
  revision: string;
  // state is empty until it has been granted.
  state?: 'Applying' | 'Ready' | 'Failed';
  message?: string;
}

export interface ListedOffers {
  offers: Offer[];
  // unreadable are the environments whose templates could not be read.
  unreadable: string[];
}

export interface RunRequest {
  env: string;
  template: string;
  component?: string;
  // clusters is left out for each the target is in that the template allows.
  clusters?: string[];
  parameters?: Record<string, unknown>;
  ttlSeconds?: number;
  deleteFailed?: boolean;
}

// RunCheck is what KubeVela would say to a run. One with no refused goes ahead.
export interface RunCheck {
  refused?: string;
  // onlyParameters is whether nothing but its parameters is wrong.
  onlyParameters?: boolean;
  // lacks is what the account it runs as may not do.
  lacks?: { runsAs?: string; namespace?: string; access: string[] };
  warnings?: string[];
  clusters?: string[];
}
