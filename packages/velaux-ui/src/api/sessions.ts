import { get, post, rdelete } from './request';

/** Sessions is what a person may assume in a project, and the sessions they hold there. */
export interface Sessions {
  standingGrants: boolean;
  roles?: Array<{ name: string; role?: string; namespaces: string[]; maxDuration?: string; requireReason?: boolean }>;
  open?: Array<{ namespace: string; role: string; name: string; expiresAt: string }>;
}

export function loadSessions(project: string): Promise<Sessions | undefined> {
  return get(`/api/v1/sessions/${project}`, { customError: true });
}

export function assumeRole(project: string, params: { role: string; duration?: string; reason?: string }): Promise<Sessions> {
  return post(`/api/v1/sessions/${project}`, params);
}

export function endSessions(project: string): Promise<Sessions> {
  return rdelete(`/api/v1/sessions/${project}`, {});
}
