import type { AssumableRole, HeldSession } from '../utils/sessions';
import { get, post, rdelete } from './request';

/** Sessions is what a person may assume in a project, and the sessions they hold or wait on there. */
export interface Sessions {
  standingGrants: boolean;
  roles?: AssumableRole[];
  open?: HeldSession[];
}

/** ApprovalRequest is somebody else's assumption, waiting for the person's answer or open. */
export interface ApprovalRequest {
  id: string;
  project: string;
  user: string;
  role: string;
  reason?: string;
  exemption?: boolean;
  message?: string;
  asked: string;
  expiresAt?: string;
}

/** Approvals is what waits for the person's answer, and the open sessions of others that they may end. */
export interface Approvals {
  requests: ApprovalRequest[];
  open: ApprovalRequest[];
}

export function loadSessions(project: string): Promise<Sessions | undefined> {
  return get(`/api/v1/sessions/${project}`, { customError: true });
}

export function assumeRole(
  project: string,
  params: { role: string; duration?: string; reason?: string; exemption?: boolean }
): Promise<Sessions> {
  return post(`/api/v1/sessions/${project}`, params, true);
}

export function endSessions(project: string): Promise<Sessions> {
  return rdelete(`/api/v1/sessions/${project}`, {});
}

export function loadApprovals(): Promise<Approvals | undefined> {
  return get('/api/v1/approvals/', { customError: true });
}

export function decide(id: string, decision: 'Approve' | 'Deny'): Promise<Approvals> {
  return post(`/api/v1/approvals/${id}`, { decision });
}

export function endOther(id: string): Promise<Approvals> {
  return rdelete(`/api/v1/approvals/${id}`, {});
}
