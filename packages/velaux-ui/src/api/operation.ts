import { noEnvironment } from '../pages/Operations/types';
import type {
  Access,
  ActionRequest,
  Impact,
  ListedOffers,
  ListedOperations,
  Offer,
  OfferDetail,
  OfferedStep,
  Operation,
  OperationAction,
  RestartCheck,
  RunCheck,
  RunRequest,
  StepLogs,
} from '../pages/Operations/types';
import { getDomain } from '../utils/common';
import { application, operations, removals } from './productionLink';
import { get, post } from './request';

const base = getDomain().APIBASE;

// at is where one Operation is served: under its application where it has one, so a role over that application is enough. One
// that removes a Tenant or a Project is in no environment.
const at = (envName: string, name: string, appName?: string) =>
  !envName || envName === noEnvironment
    ? `${base}${removals}/${name}`
    : `${base}${appName ? `${application}/${appName}/operations` : operations}/${envName}/${name}`;

// complete fills in what KubeVela leaves out of an Operation when it is empty.
function complete(op: Operation): Operation {
  return {
    ...op,
    may: op.may || [],
    spec: { ...op.spec, clusters: op.spec.clusters || [] },
    status: { ...op.status, workflows: op.status?.workflows?.map((w) => ({ ...w, steps: w.steps || [] })) },
  };
}

const listed = (res?: ListedOperations): ListedOperations => ({
  operations: (res?.operations || []).map(complete),
  unreadable: res?.unreadable || [],
});

// listOperations lists a project's Operations, or with no project those of every project the person is in. It throws the
// server's error, as each of these does, for the page to show.
export function listOperations(project?: string): Promise<ListedOperations> {
  return get(base + operations, { params: { project: project || undefined }, customError: true }).then(listed);
}

export function listApplicationOperations(appName: string): Promise<ListedOperations> {
  return get(`${base}${application}/${appName}/operations`, { customError: true }).then(listed);
}

export function getOperation(envName: string, name: string, appName?: string): Promise<Operation> {
  return get(at(envName, name, appName), { customError: true }).then(complete);
}

// act asks KubeVela to do something to op, which it may not have done yet when this returns.
export function act(op: Operation, action: OperationAction, request: ActionRequest = {}): Promise<void> {
  return post(`${at(op.env, op.metadata.name, op.appName)}/${action}`, request, true);
}

// checkRestart is what KubeVela would say to a restart, which nothing comes of.
export function checkRestart(op: Operation, request: ActionRequest): Promise<RestartCheck> {
  return post(`${at(op.env, op.metadata.name, op.appName)}/check_restart`, request, true);
}

// getStepLogs is what a step logged, as far as the person may read it.
export function getStepLogs(op: Operation, cluster: string, step: string): Promise<StepLogs> {
  return get(`${at(op.env, op.metadata.name, op.appName)}/logs`, { params: { cluster, step }, customError: true });
}

const impactOf = (impact?: string) => (impact ? impact.charAt(0).toUpperCase() + impact.slice(1) : 'Safe') as Impact;

const offer = <T extends Offer>(o: T): T => ({ ...o, impact: impactOf(o.impact), targets: o.targets || [] });

const offeredStep = (s: OfferedStep): OfferedStep => ({
  ...s,
  impact: impactOf(s.impact),
  steps: s.steps?.map(offeredStep),
});

// listOffers lists what the person may run on an application, in each of its environments.
export function listOffers(appName: string): Promise<ListedOffers> {
  return get(`${base}${application}/${appName}/operation_templates`, { customError: true }).then((res) => ({
    offers: (res?.templates || []).map(offer),
    unreadable: res?.unreadable || [],
  }));
}

// getOffer is what running a template takes, on one component or on the whole application.
export function getOffer(appName: string, envName: string, id: string, component?: string): Promise<OfferDetail> {
  return get(`${base}${application}/${appName}/operation_templates/${envName}/${id}`, {
    params: { component },
    customError: true,
  }).then((res) => ({
    ...offer(res),
    steps: (res.steps || []).map(offeredStep),
    clusters: res.clusters || [],
  }));
}

export function runOperation(appName: string, request: RunRequest): Promise<Operation> {
  return post(`${base}${application}/${appName}/operations`, request, true);
}

// checkRun is what KubeVela would say to a run, which is not started.
export function checkRun(appName: string, request: RunRequest): Promise<RunCheck> {
  return post(`${base}${application}/${appName}/operations/check`, request, true);
}

const accessAt = (appName: string, envName: string, id: string, component?: string) =>
  `${base}${application}/${appName}/operation_templates/${envName}/${id}/access${
    component ? `?component=${encodeURIComponent(component)}` : ''
  }`;

// getAccess is what gives a template's account the access it lacks, and whether the person may grant it.
export function getAccess(appName: string, envName: string, id: string, component?: string): Promise<Access> {
  return get(accessAt(appName, envName, id, component), { customError: true });
}

// grantAccess grants what revision stands for. KubeVela may not have given it yet when this returns.
export function grantAccess(
  appName: string,
  envName: string,
  id: string,
  component: string | undefined,
  revision: string
): Promise<Access> {
  return post(accessAt(appName, envName, id, component), { revision }, true);
}
