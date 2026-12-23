import type { AccessLevel, AccessNode } from '../../api/tenantSettings';

/** covers is whether everything in b is in a, now and later, and a is not b. It mirrors Level.covers on the server. */
export const covers = (a: AccessLevel, b: AccessLevel) => {
  if (a.tree !== b.tree || a.name) {
    return false;
  }
  if ((['module', 'type', 'set', 'version'] as const).some((k) => a[k] && a[k] !== b[k])) {
    return false;
  }
  if (a.tree === 'definition' && a.module && !!a.prerelease !== !!b.prerelease) {
    return false;
  }
  if ((a.groups || []).some((g) => !(b.groups || []).includes(g))) {
    return false;
  }
  return (
    !!b.name ||
    (a.module || '') !== (b.module || '') ||
    (a.type || '') !== (b.type || '') ||
    (a.set || '') !== (b.set || '') ||
    (a.version || '') !== (b.version || '') ||
    !!a.prerelease !== !!b.prerelease ||
    (a.groups || []).length !== (b.groups || []).length
  );
};

/** isLevel is whether n selects by exactly these fields; a package's catalogue mark is no field of its own. */
export const isLevel = (n: AccessNode, want: AccessLevel) =>
  !n.name &&
  n.tree === want.tree &&
  (n.module || '') === (want.module || '') &&
  (n.type || '') === (want.type || '') &&
  (n.version || '') === (want.version || '') &&
  !!n.prerelease === !!want.prerelease &&
  (n.groups || []).join() === (want.groups || []).join() &&
  (n.tree === 'package' || (n.set || '') === (want.set || ''));

/** uniq are the values there are, in order. */
export const uniq = (values: Array<string | undefined>) =>
  Array.from(new Set(values.filter(Boolean) as string[])).sort((a, b) => a.localeCompare(b));
