import type {
  ComponentStatus,
  CompositionPart,
  CompositionPlanChange,
  CompositionRecord,
  HeldCompositionPlan,
} from '@velaux/data';

import type { StatusTooltipProps } from '../components/StatusTooltip';
import type { Tone } from '../components/StatusBadge';

import { summaryEntries } from './status';

// A composition's inner parts are reported beside its components, named by
// their path: orders/db is the db part of the orders component.
const parentOf = (name: string) => (name.includes('/') ? name.slice(0, name.lastIndexOf('/')) : '');

const samePlacement = (a: ComponentStatus, b: ComponentStatus) =>
  (a.cluster || 'local') === (b.cluster || 'local') && (a.namespace || '') === (b.namespace || '');

// topServices are the components the Application itself lists.
export function topServices(services: ComponentStatus[]): ComponentStatus[] {
  return services.filter((s) => parentOf(s.name) === '');
}

// innerServices are the parts directly under parent, on parent's placement.
export function innerServices(services: ComponentStatus[], parent: ComponentStatus): ComponentStatus[] {
  return services.filter((s) => parentOf(s.name) === parent.name && samePlacement(s, parent));
}

// PartRole is what a composition part is on the graph: a composition, which
// runs parts of its own, or a part that keeps an object outside the cluster.
export type PartRole = 'composition' | 'external';

// partRole is a part's role, undefined for one that is neither, such as a
// plain component a composition dispatches.
export function partRole(part?: CompositionPart): PartRole | undefined {
  if (!part) {
    return undefined;
  }
  if ((part.children || []).length > 0) {
    return 'composition';
  }
  return (part.records || []).length > 0 ? 'external' : undefined;
}

// recordId is a record's identity alone, its values joined in order.
export function recordId(record: CompositionRecord): string {
  return Object.values(record.id || {})
    .map((v) => String(v))
    .join('/');
}

// recordLabel names an object outside the cluster by its kind and identity.
export function recordLabel(record: CompositionRecord): string {
  const id = recordId(record);
  return id ? `${record.kind} ${id}` : record.kind;
}

// observedAge is how long ago the part's object was read.
export function observedAge(observedAt: string | undefined, now: Date = new Date()): string {
  if (!observedAt) {
    return 'not read yet';
  }
  const seconds = Math.max(0, (now.getTime() - new Date(observedAt).getTime()) / 1000);
  if (seconds < 60) {
    return 'just now';
  }
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) {
    return `${minutes}m ago`;
  }
  const hours = Math.floor(minutes / 60);
  if (hours < 24) {
    return `${hours}h ago`;
  }
  return `${Math.floor(hours / 24)}d ago`;
}

// partTone is how a part's health reads: failed is final, unsettled is
// still being made.
export type PartTone = Extract<Tone, 'healthy' | 'unhealthy' | 'failed' | 'progressing'>;

export function partTone(part: CompositionPart): PartTone {
  if (part.failed) {
    return 'failed';
  }
  if (!part.settled) {
    return 'progressing';
  }
  return part.healthy ? 'healthy' : 'unhealthy';
}

// recordTooltip describes an object a part made or adopted outside the cluster.
export function recordTooltip(
  part: CompositionPart,
  record: CompositionRecord,
  now: Date = new Date()
): StatusTooltipProps {
  return {
    title: recordLabel(record),
    healthy: part.settled ? part.healthy && !part.failed : undefined,
    progressing: !part.settled && !part.failed,
    message: part.message,
    summary: summaryEntries([
      ['Part', part.path],
      ['Definition', part.type],
      ['Read', observedAge(part.observed?.observedAt, now)],
      ['Drifted', part.observed?.drift],
      ['Drift', part.driftHeld ? 'Reported, not corrected' : undefined],
      ['On delete', part.orphan ? 'Kept' : undefined],
      ['URL', record.at],
    ]),
  };
}

// planSign is how vela plan marks an action.
export function planSign(action: CompositionPlanChange['action']): string {
  return { create: '+', update: '~', delete: '-', forget: '!' }[action] || '?';
}

// planCounts counts the changes of every held plan by action.
export function planCounts(plans: HeldCompositionPlan[]): Record<CompositionPlanChange['action'], number> {
  const counts = { create: 0, update: 0, delete: 0, forget: 0 };
  plans.forEach((p) => p.changes.forEach((c) => (counts[c.action] = (counts[c.action] || 0) + 1)));
  return counts;
}
