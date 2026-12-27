import type { Operation, OperationWorkflow, StepStatus, TemplateStep } from '../types';

type Parts = {
  template?: TemplateStep[];
  mode?: 'StepByStep' | 'DAG';
  steps?: StepStatus[];
  workflows?: OperationWorkflow[];
  spec?: Partial<Operation['spec']>;
  status?: Partial<Operation['status']>;
} & Partial<Omit<Operation, 'spec' | 'status'>>;

// operation is one niamh runs on the payments application's database in prod.
export function operation({
  template = [],
  mode,
  steps = [],
  workflows,
  spec,
  status,
  ...rest
}: Parts = {}): Operation {
  return {
    metadata: { name: 'rotate-1', namespace: 'payments', creationTimestamp: '2026-12-23T10:00:00Z' },
    spec: {
      template: 'rotate',
      target: { kind: 'Component', name: 'db', application: 'payments' },
      invoker: { user: 'niamh' },
      clusters: ['local'],
      ...spec,
    },
    status: {
      phase: 'Running',
      startTime: '2026-12-23T10:00:00Z',
      template: {
        name: 'rotate',
        namespace: 'vela-system',
        spec: { workflow: { steps: template, mode: mode && { steps: mode } } },
      },
      workflows: workflows || [{ cluster: 'local', status: 'executing', steps }],
      ...status,
    },
    env: 'prod',
    appName: 'payments',
    project: 'shop',
    may: [],
    you: 'niamh',
    ...rest,
  };
}
