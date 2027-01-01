import { allProjects } from './currentProject';

/** hubRoles stands for a project where the roles over the whole hub are asked for. */
export const hubRoles = '_hub';

/** everyProject stands for a project where all the person may assume, and all they hold, is asked for. */
export const everyProject = '_all';

/** AssumableRole is a role the person may assume, in the project named or over the whole hub. */
export interface AssumableRole {
  name: string;
  project?: string;
  role?: string;
  namespaces: string[];
  maxDuration?: string;
  requireReason?: boolean;
  requireApproval?: boolean;
  limited?: boolean;
}

/** HeldSession is a session the person holds, or waits on (phase Pending). */
export interface HeldSession {
  project?: string;
  namespace: string;
  role: string;
  name: string;
  phase: string;
  message?: string;
  expiresAt?: string;
}

/** roleKey tells a role from one of the same name in another project. */
export const roleKey = (r: AssumableRole) => `${r.project}/${r.name}`;

/**
 * offeredRoles are the roles to offer by project, the picked project's first and those over the whole hub last. Roles in
 * every project come from a list of those naming the person; the picked project's own list may have more.
 */
export function offeredRoles(
  current: string,
  everywhere: AssumableRole[] = [],
  here: AssumableRole[] = []
): Array<{ project: string; roles: AssumableRole[] }> {
  const by = new Map<string, Map<string, AssumableRole>>();
  for (const r of [...here, ...everywhere]) {
    const project = r.project || current;
    by.set(project, (by.get(project) || new Map()).set(r.name, { ...r, project }));
  }
  const place = (p: string) => (p === current ? 0 : p === hubRoles ? 2 : 1);
  return Array.from(by.entries())
    .sort(([a], [b]) => place(a) - place(b) || a.localeCompare(b))
    .map(([project, roles]) => ({
      project,
      roles: Array.from(roles.values()).sort((a, b) => a.name.localeCompare(b.name)),
    }));
}

/** countsHere is whether a session is the picked project's, or over the whole hub and so counts in every one. */
export function countsHere(current: string, o: HeldSession): boolean {
  return o.project === hubRoles || (current !== allProjects && o.project === current);
}

/** shownSession is the one to show of those the person holds: one that counts here, and an open one, come first. */
export function shownSession(current: string, held: HeldSession[] = []): HeldSession | undefined {
  const rank = (o: HeldSession) => (countsHere(current, o) ? 0 : 2) + (o.phase === 'Open' ? 0 : 1);
  return [...held].sort((a, b) => rank(a) - rank(b))[0];
}

/** nowOpen are the names of the sessions that are open, for telling when what the person may do has changed. */
export const nowOpen = (held: HeldSession[] = []) =>
  held
    .filter((o) => o.phase === 'Open')
    .map((o) => `${o.namespace}/${o.name}`)
    .sort()
    .join();
