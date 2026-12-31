import { Loading, Message } from '@alifd/next';
import React, { useEffect, useRef, useState } from 'react';

import type { WorkflowStepStatus } from '@velaux/data';
import PipelineGraph from '../../components/PipelineGraph';
import { StatusBadge } from '../../components/StatusBadge';
import type { Tone } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { usePolled } from '../../utils/polling';
import { OutOfDate, Unread } from '../Operations/state';
import { planeTone, versionOf } from './model';
import type { BlueprintPlane, ClusterPlaneStatus } from './types';
import '../Operations/index.less';
import './index.less';

export const t = (s: string) => i18n.t(s).toString();
export const say = (key: string, values: Record<string, unknown>) => i18n.t(key, values).toString();

// unread says that the choices of a dialog could not be read.
export const unread = (e: any) => Message.error(e?.Message || t('Could not load the options'));

// Loaded shows what load reads once it is read, and reads it again while it may still change.
export function Loaded<T>(props: {
  of: string;
  load: () => Promise<T>;
  going?: (data: T) => boolean;
  children: (data: T, reload: () => Promise<void>) => React.ReactNode;
}) {
  const { data, failure, reload } = usePolled(props.of, {
    load: props.load,
    every: 10 * 1000,
    going: props.going || (() => true),
    gone: (f) => f.code === 403 || f.code === 404,
  });
  if (!data) {
    return failure ? <Unread failure={failure} onRetry={reload} /> : <Loading visible className="op-loading" />;
  }
  return (
    <>
      <OutOfDate failure={failure} />
      {props.children(data, reload)}
    </>
  );
}

export const Fact = (props: { label: string; children: React.ReactNode }) => (
  <div>
    <dt>
      <Translation>{props.label}</Translation>
    </dt>
    <dd>{props.children}</dd>
  </div>
);

export const Section = (props: { title: string; aside?: React.ReactNode; children: React.ReactNode }) => (
  <section className="ci-section">
    <div className="ci-section-head">
      <h3>
        <Translation>{props.title}</Translation>
      </h3>
      {props.aside}
    </div>
    {props.children}
  </section>
);

// edge is the space around a graph, as the stylesheet has it.
const edge = 16;

// FitGraph draws a graph as large as fits, down to a size its text can still be read at.
export const FitGraph = (props: { children: (zoom: number) => React.ReactNode }) => {
  const canvas = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState({ width: 0, height: 0, room: 0 });
  useEffect(() => {
    const box = canvas.current;
    const graph = box?.querySelector<HTMLElement>('.run-graph');
    if (!box || !graph) {
      return undefined;
    }
    const watcher = new ResizeObserver(() =>
      setSize({ width: graph.offsetWidth, height: graph.offsetHeight, room: box.clientWidth - 2 * edge })
    );
    watcher.observe(graph);
    watcher.observe(box);
    return () => watcher.disconnect();
  }, []);
  const zoom = size.width ? Math.max(0.5, Math.min(1, size.room / size.width)) : 1;
  return (
    <div className="op-graph-canvas ci-graph" ref={canvas} style={{ height: size.height * zoom }}>
      {props.children(zoom)}
    </div>
  );
};

// PlaneGraph draws a blueprint's planes by what each waits for: how each is doing in a cluster, or its version where
// there is no cluster to ask.
export const PlaneGraph = (props: {
  planes: BlueprintPlane[];
  status?: ClusterPlaneStatus[];
  selected?: string;
  onPick?: (name: string) => void;
}) => {
  const steps = props.planes.map((p) => ({
    id: p.name,
    name: p.name,
    type: props.status ? versionOf(p.ref.revision) : p.ref.name === p.name ? '' : p.ref.name,
    phase: 'succeeded',
  }));
  const badge = (name: string): { tone: Tone; label: string } => {
    const at = props.status?.find((x) => x.name === name);
    if (at) {
      return { tone: planeTone[at.phase], label: at.phase };
    }
    return {
      tone: 'neutral',
      label: versionOf(props.planes.find((p) => p.name === name)?.ref.revision) || t('Latest'),
    };
  };
  return (
    <FitGraph>
      {(zoom) => (
        <PipelineGraph
          name="planes"
          steps={steps as unknown as WorkflowStepStatus[]}
          spec={props.planes.map((p) => ({ name: p.name, type: p.ref.name, dependsOn: p.dependsOn })) as any}
          mode="DAG"
          zoom={zoom}
          selected={props.selected}
          badge={(s) => badge(s.name || '')}
          onNodeClick={(s) => props.onPick?.(s.name || '')}
        />
      )}
    </FitGraph>
  );
};

export const Heads = ({ of }: { of: string[] }) => (
  <div className="row-list-head">
    {of.map((h) => (
      <span key={h}>
        <Translation>{h}</Translation>
      </span>
    ))}
  </div>
);

export const Tag = (props: { children: React.ReactNode; title?: string }) => (
  <span className="ci-tag" title={props.title}>
    {props.children}
  </span>
);

export const Badge = (props: { state: { tone: Tone; label: string }; title?: string }) => (
  <StatusBadge {...props.state} title={props.title} />
);
