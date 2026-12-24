import type { ActionRequest, ListedOperations, Operation, OperationAction, RestartCheck } from '../pages/Operations/types';
import { getDomain } from '../utils/common';
import { application, operations } from './productionLink';
import { get, post } from './request';

const base = getDomain().APIBASE;

// at is where one Operation is served: under its application where it has one, so a role over that application is enough.
const at = (envName: string, name: string, appName?: string) =>
  `${base}${appName ? `${application}/${appName}/operations` : operations}/${envName}/${name}`;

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
