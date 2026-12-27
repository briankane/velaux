import { get, post, rdelete } from './request';

/** hubRoles stands for a project where the roles over the whole hub are asked for. */
export const hubRoles = '_hub';

/** Sessions is what a person may assume in a project, and the sessions they hold or wait on there. */
export interface Sessions {
  standingGrants: boolean;
  roles?: Array<{
    name: string;
    role?: string;
    namespaces: string[];
    maxDuration?: string;
    requireReason?: boolean;
    requireApproval?: boolean;
    limited?: boolean;
  }>;
  open?: Array<{ namespace: string; role: string; name: string; phase: string; message?: string; expiresAt?: string }>;
}

/** ApprovalRequest is an assumption waiting for the person's answer. */
export interface ApprovalRequest {
  id: string;
  project: string;
  user: string;
  role: string;
  reason?: string;
  exemption?: boolean;
  message?: string;
  asked: string;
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

export function loadApprovals(): Promise<{ requests: ApprovalRequest[] } | undefined> {
  return get('/api/v1/approvals/', { customError: true });
}

export function decide(id: string, decision: 'Approve' | 'Deny'): Promise<{ requests: ApprovalRequest[] }> {
  return post(`/api/v1/approvals/${id}`, { decision });
}
