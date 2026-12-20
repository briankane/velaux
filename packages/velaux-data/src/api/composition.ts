// A composition's parts and held plans, as VelaUX's server reads them from
// the Application's ResourceTracker and its plan Secret (KubeVela
// compositions, KEP-2.40).

export interface CompositionRecord {
  kind: string;
  id?: Record<string, any>;
  // at is the URL the object is read at.
  at?: string;
}

export interface CompositionObservation {
  observedAt?: string;
  exists: boolean;
  drift?: string[];
}

export interface CompositionPart {
  // path is the part's place: the component's name, then each inner name.
  path: string;
  component: string;
  cluster?: string;
  namespace?: string;
  type: string;
  settled: boolean;
  healthy: boolean;
  failed?: boolean;
  message?: string;
  records?: CompositionRecord[];
  observed?: CompositionObservation;
  children?: string[];
  // orphan is set when deleting the part leaves what it made.
  orphan?: boolean;
  // driftHeld is set when drift is reported and no longer corrected.
  driftHeld?: boolean;
}

export interface CompositionPlanCall {
  method: string;
  url: string;
}

export interface CompositionPlanChange {
  path: string;
  cluster?: string;
  type: string;
  action: 'create' | 'update' | 'delete' | 'forget';
  fields?: string[];
  calls?: CompositionPlanCall[];
}

export interface HeldCompositionPlan {
  component: string;
  cluster: string;
  approved: string;
  planned: string;
  changes: CompositionPlanChange[];
  waiting?: string[];
}
