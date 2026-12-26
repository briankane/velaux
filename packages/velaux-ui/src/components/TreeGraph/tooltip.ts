import { splitType } from '../../utils/definitionVersion';
import type {
  ApplicationSourceStatus,
  ApplicationTrigger,
  ApplicationTriggerStatus,
  ResourceTreeNode,
  SourceConsumer,
} from '@velaux/data';
import { actionSummary, sourceSummary } from '../../utils/appTrigger';
import { observedSummary } from '../../utils/triggerStatus';
import type { StatusTooltipProps } from '../StatusTooltip';
import type { ResourceOrigin, TreeNode } from './interface';
import { summaryEntries } from '../../utils/status';

// resourceTooltip summarises a resource on the graph: what and where it is, its
// health, and for a pod how it is running.
export function resourceTooltip(resource: ResourceTreeNode): StatusTooltipProps {
  const code = resource.healthStatus?.statusCode;
  const info = resource.additionalInfo || {};
  const text = (v: unknown) => (v === undefined || v === null || v === '' ? undefined : String(v));
  const pod = resource.kind === 'Pod';
  return {
    title: resource.name,
    healthy: code === 'Healthy' ? true : code === 'UnHealthy' ? false : undefined,
    progressing: code === 'Progressing',
    summary: summaryEntries([
      ['Kind', resource.kind],
      ['API Version', resource.apiVersion],
      ['Namespace', resource.namespace],
      ['Cluster', resource.cluster],
      ['Status', pod ? text(info.Status) : undefined],
      ['Ready', pod ? text(info.Ready) : undefined],
      ['Restarts', pod ? text(info.Restarts) : undefined],
      ['Age', pod ? text(info.Age) : undefined],
      ['EIP', resource.kind === 'Service' ? text(info.EIP) : undefined],
      ['Reason', text(resource.healthStatus?.reason)],
    ]),
    message: text(resource.healthStatus?.message),
    ...(resource.healthStatus?.source ? { healthSource: resource.healthStatus.source } : {}),
  };
}

// clusterTooltip summarises a cluster on the resource graph.
export function clusterTooltip(name: string): StatusTooltipProps {
  return { title: name, summary: [{ key: 'Kind', value: 'Cluster' }] };
}

// targetTooltip summarises a target, named cluster/namespace, on the service graph.
export function targetTooltip(name: string): StatusTooltipProps {
  const [cluster, namespace] = name.split('/');
  return {
    title: name,
    summary: summaryEntries([
      ['Cluster', cluster],
      ['Namespace', namespace],
    ]),
  };
}

// planeTooltip summarises a plane the Platform set up in a place, named cluster/namespace, on a Tenant's graph.
export function planeTooltip(name: string, place: string, plane: NonNullable<TreeNode['plane']>): StatusTooltipProps {
  const [cluster, namespace] = place.split('/');
  return {
    title: name,
    healthy: plane.health === 'healthy' ? true : plane.health === 'notReady' ? false : undefined,
    progressing: plane.health === 'progressing',
    summary: summaryEntries([
      ['Kind', plane.component ? 'Component' : 'Plane'],
      [plane.component ? 'Type' : 'Version', plane.version],
      ['Cluster', cluster],
      ['Namespace', namespace],
    ]),
    message: plane.message,
  };
}

// traitTooltip summarises a trait on the service graph.
export function traitTooltip(trait: {
  type: string;
  healthy: boolean;
  pending?: boolean;
  message?: string;
  details?: Record<string, string>;
}): StatusTooltipProps {
  return {
    title: trait.type,
    healthy: trait.healthy,
    pending: trait.pending,
    summary: [{ key: 'Kind', value: 'Trait' }],
    message: trait.message,
    details: trait.details,
  };
}

// sourceTooltip summarises a source binding on the service graph: its
// definition and phase, and its readers that have no node on the graph.
export function sourceTooltip(source: ApplicationSourceStatus, elsewhere: SourceConsumer[] = []): StatusTooltipProps {
  const phase = source.phase;
  return {
    title: source.name,
    healthy: phase === 'Resolved' ? true : phase === 'Failed' ? false : undefined,
    progressing: phase === 'Stale',
    summary: summaryEntries([
      ['Kind', 'Source'],
      ['Definition', source.type],
      ['Phase', phase],
      ['Auto update', source.autoUpdate === undefined ? undefined : source.autoUpdate ? 'On' : 'Off'],
      ['Readers', String((source.consumedBy || []).length)],
      ['Also read by', elsewhere.map((c) => `${c.name} (${c.definitionKind})`).join(', ') || undefined],
    ]),
    message: source.message || (source.resolutions || []).find((r) => r.message)?.message,
  };
}

// triggerTooltip describes a trigger as the environment runs it: what fires
// it and what it does, when it last fired and how, and when it fires next.
// The node's badge carries its state, so the tooltip claims no health.
export function triggerTooltip(status: ApplicationTriggerStatus, spec?: ApplicationTrigger): StatusTooltipProps {
  const local = (t?: string) => (t ? new Date(t).toLocaleString() : undefined);
  return {
    title: status.name,
    summary: summaryEntries([
      ['Kind', 'Trigger'],
      ['When', spec ? sourceSummary(spec) : undefined],
      ['Does', spec ? actionSummary(spec) : undefined],
      ['Suspended', status.suspended ? 'Yes' : undefined],
      ['Last fired', local(status.lastFired)],
      ['Last result', status.lastResult],
      ['Next', local(status.nextFire)],
      ['Found', observedSummary(status.observed)],
    ]),
    message: status.message,
  };
}

// componentOriginTooltip describes the component that deployed a resource:
// its health, its type, and the revision its definition resolves to.
export function componentOriginTooltip(origin: ResourceOrigin, revision: string): StatusTooltipProps {
  return {
    title: origin.component,
    healthy: origin.healthy,
    message: origin.message,
    summary: summaryEntries([
      ['Type', origin.type ? splitType(origin.type).name : undefined],
      ['Revision', origin.type ? revision : undefined],
    ]),
  };
}

// traitOriginTooltip describes the trait that deployed a resource, on the
// component it is attached to: its health, and the revision its definition
// resolves to.
export function traitOriginTooltip(origin: ResourceOrigin, revision: string): StatusTooltipProps {
  return {
    title: origin.trait || '',
    on: origin.component,
    healthy: origin.traitHealthy,
    pending: origin.traitPending,
    message: origin.traitMessage,
    summary: summaryEntries([['Revision', revision]]),
  };
}
