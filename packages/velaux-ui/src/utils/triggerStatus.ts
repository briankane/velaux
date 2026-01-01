import type { ApplicationTriggerStatus } from '@velaux/data';
import type { Tone } from '../components/StatusBadge';

// firingResult is how one firing reads.
export function firingResult(result?: string): { label: string; tone: Tone } {
  switch (result) {
    case 'Succeeded':
      return { label: 'Fired', tone: 'healthy' };
    case 'Failed':
      return { label: 'Failed', tone: 'failed' };
    case 'Dropped':
      return { label: 'Dropped', tone: 'suspended' };
    default:
      return { label: result || '-', tone: 'neutral' };
  }
}

// triggerState is how a trigger reads now: suspended, waiting (its message says
// why), its last firing's result, or watching when it has not fired yet.
export function triggerState(t: ApplicationTriggerStatus): { label: string; tone: Tone } {
  if (t.suspended) {
    return { label: 'Suspended', tone: 'neutral' };
  }
  if (t.lastResult) {
    return firingResult(t.lastResult);
  }
  if (t.message) {
    return { label: 'Waiting', tone: 'progressing' };
  }
  return { label: 'Watching', tone: 'neutral' };
}

// observedSummary is what a registry source last found, in one line: the
// version, or the tag or commit when it follows those.
export function observedSummary(observed?: Record<string, string>): string | undefined {
  if (!observed) {
    return undefined;
  }
  const commit = observed.commit ? observed.commit.slice(0, 7) : undefined;
  return observed.version || observed.tag || commit;
}

// TriggerOverview is one trigger as the application overview shows it: its
// latest firing in any environment, and in which.
export type TriggerOverview = {
  name: string;
  lastFired?: string;
  lastResult?: string;
  lastEnv?: string;
  // failing are the environments whose last firing failed.
  failing: string[];
};

// triggerOverview reads each of the application's triggers across its
// environments' statuses, in spec order.
export function triggerOverview(
  names: string[],
  statuses: Array<{ envName: string; status?: { triggers?: ApplicationTriggerStatus[] } }>
): TriggerOverview[] {
  return names.map((name) => {
    const o: TriggerOverview = { name, failing: [] };
    (statuses || []).forEach((s) => {
      const t = s.status?.triggers?.find((x) => x.name === name);
      if (!t?.lastFired) {
        return;
      }
      if (t.lastResult === 'Failed') {
        o.failing.push(s.envName);
      }
      if (!o.lastFired || Date.parse(t.lastFired) > Date.parse(o.lastFired)) {
        o.lastFired = t.lastFired;
        o.lastResult = t.lastResult;
        o.lastEnv = s.envName;
      }
    });
    return o;
  });
}
