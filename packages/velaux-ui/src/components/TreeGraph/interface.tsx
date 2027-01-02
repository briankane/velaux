import type {
  ApplicationSourceStatus,
  CompositionPart,
  CompositionRecord,
  ApplicationTrigger,
  ApplicationTriggerStatus,
  DataFlow,
  SourceConsumer,
  TraitStatus,
  ResourceTreeNode,
} from '@velaux/data';

import type { Tone } from '../StatusBadge';
import type { PartTone } from '../../utils/compositions';
import type { DependencyItem } from '../../utils/dependencies';

export interface TreeNode {
  resource: ResourceTreeNode;
  nodeType:
    | 'app'
    | 'cluster'
    | 'component'
    | 'trait'
    | 'policy'
    | 'resource'
    | 'pod'
    | 'target'
    | 'source'
    | 'flow'
    | 'tenant'
    | 'plane'
    | 'spoke'
    | 'record'

    | 'triggers';
  leafNodes?: TreeNode[];
  // For a component node: what it depends on and what depends on it.
  dependencies?: DependencyItem[];
  // links are the graph keys of nodes this one feeds outside the tree, and
  // linksFrom those feeding it, drawn dotted: a source's readers, a flow's ends.
  links?: string[];
  linksFrom?: string[];
  // after are the graph keys of nodes this one waits for with nothing read of them, drawn as a plain line.
  after?: string[];
  // detached are nodes on the graph with no parent in the tree, placed by their
  // links alone: the flows between producers and readers.
  detached?: TreeNode[];
  // For a flow node: what moves along it.
  flow?: DataFlow;
  // For a source node: the binding's status, and its readers with no node here.
  source?: ApplicationSourceStatus;
  readersElsewhere?: SourceConsumer[];
  // For the triggers node: each trigger as the environment runs it, and the
  // spec it came from.
  triggerRows?: Array<{ status: ApplicationTriggerStatus; spec?: ApplicationTrigger }>;
  // For a resource a component applied: that component, and the trait if one did.
  origin?: ResourceOrigin;
  // caption is what a target node is, in place of Target, and to where a tenant node leads.
  caption?: string;
  to?: string;
  // For a plane node: its version and how it is there, where it is somewhere. component is one of a plane's components,
  // whose version is its type.
  plane?: {
    version: string;
    health?: 'healthy' | 'progressing' | 'notReady' | 'waiting' | 'unknown';
    message?: string;
    component?: boolean;
  };
  // For a spoke node, a cluster or a blueprint on the cluster graph: how it is, the line under its name, and where it leads.
  // shared is infrastructure that clusters share, and source something a plane reads, in place of a cluster.
  spoke?: {
    tone: Tone;
    label?: string;
    line?: string;
    to?: string;
    blueprint?: boolean;
    shared?: boolean;
    source?: boolean;
    message?: string;
  };
  // For a component node that is a composition part: a composition, or a
  // part keeping an object outside the cluster; each has its own icon.
  partRole?: 'composition' | 'external';
  // For a composition part: its health from the engine, where failed and
  // still settling read apart from unhealthy.
  partTone?: PartTone;
  // For an object outside the cluster: the composition part that recorded it.
  record?: { part: CompositionPart; record: CompositionRecord };
}

// ResourceOrigin is the component that applied a resource, its type, and the
// trait that applied it where a trait did, each with its health.
export interface ResourceOrigin {
  component: string;
  type?: string;
  trait?: string;
  // healthy and message are the component's health, where it is reported on
  // the resource's cluster; the trait ones the trait's.
  healthy?: boolean;
  message?: string;
  traitHealthy?: boolean;
  traitPending?: boolean;
  traitMessage?: string;
}

export interface Node {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface GraphNode extends Node, TreeNode {}

export interface TraitGraphNode extends Node {
  trait?: TraitStatus;
}

export interface GraphEdge {
  points?: Array<{ x: number; y: number }>;
  [key: string]: any;
}

export interface Line {
  x1: number;
  y1: number;
  x2: number;
  y2: number;
}
