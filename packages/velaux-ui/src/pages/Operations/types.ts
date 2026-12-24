// The parts of KubeVela's Operation and OperationTemplate (core.oam.dev/v2alpha1) the screens read, as the API has them.

export type Impact = 'Safe' | 'Disruptive' | 'Irreversible';
export type OperationPhase = 'Pending' | 'Running' | 'Suspended' | 'Succeeded' | 'Failed' | 'Cancelled';
export type OperationAction = 'restart' | 'resume' | 'suspend' | 'terminate' | 'approve';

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
  // notAlone is whether it is refused only because the step can't run without those after it.
  notAlone?: boolean;
  needsForce?: boolean;
  // reasons are why it needs force, or can't run alone, in KubeVela's words.
  reasons?: string[];
}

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

export interface Operation {
  metadata: { name: string; namespace: string; creationTimestamp: string; labels?: Record<string, string> };
  spec: {
    template: string;
    target?: { kind: 'Component' | 'Application'; name: string; application?: string };
    invoker?: { user: string };
    clusters: string[];
    migration?: { from: string; to: string; revision: string; changedBy?: string };
  };
  status: {
    // phase is empty until KubeVela has taken the Operation up.
    phase?: OperationPhase;
    message?: string;
    startTime?: string;
    completionTime?: string;
    startsAt?: string;
    starting?: StepRef[];
    template?: {
      name: string;
      namespace: string;
      spec: {
        description?: string;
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
  };
  // The rest is VelaUX's: where the Operation is, and what the person asking may do to it now.
  env: string;
  // sharedNamespace is whether other environments have its namespace too, with nothing to say which it is for.
  sharedNamespace?: boolean;
  // appName is VelaUX's name for the application it runs against, where that is one of VelaUX's.
  appName?: string;
  project: string;
  may: OperationAction[];
  // approvalRefused is why the person may not give the approval it waits for.
  approvalRefused?: string;
  you: string;
  // loops are its forEach steps by cluster, then by step: their items and labels, and the item each pass ran for.
  loops?: Record<string, Record<string, Loop>>;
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
