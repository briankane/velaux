import { Button } from '@alifd/next';
import React, { useEffect, useRef, useState } from 'react';
import { AiOutlineClose, AiOutlineMinus, AiOutlinePlus } from 'react-icons/ai';

import type { WorkflowStepStatus } from '@velaux/data';
import PipelineGraph from '../../components/PipelineGraph';
import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import {
  badgeOf,
  isHeld,
  phaseTone,
  specOf,
  stepNamed,
  stepsOf,
  subStepMode,
  templateOf,
  templateSteps,
  workflowMode,
} from './model';
import type { Run } from './steps';
import { Children, childrenOf, ImpactTag, LoopItems, StepDetails, Steps } from './steps';

// smallest is how far the graph zooms out by itself, and tallest how much of the page it takes, in pixels.
const smallest = 0.6;
const tallest = 560;

// StepGraph is a cluster's steps as a graph, a step's details under it once it is clicked.
export const StepGraph = ({ op, w }: Run) => {
  const steps = stepsOf(op, w);
  const canvas = useRef<HTMLDivElement>(null);
  const [chosen, setChosen] = useState<number>();
  const [size, setSize] = useState({ width: 0, height: 0, room: 0 });
  const [openName, setOpen] = useState<string>();
  const open = openName ? stepNamed(op, w, openName) : undefined;

  useEffect(() => {
    const box = canvas.current;
    const graph = box?.querySelector<HTMLElement>('.run-graph');
    if (!box || !graph) {
      return undefined;
    }
    const measure = () => setSize({ width: graph.offsetWidth, height: graph.offsetHeight, room: box.clientWidth });
    const watcher = new ResizeObserver(measure);
    watcher.observe(graph);
    watcher.observe(box);
    return () => watcher.disconnect();
  }, []);

  // It starts fitted to the card, as far as its text stays readable.
  const fitted = size.width ? Math.max(smallest, Math.min(1, size.room / size.width)) : 1;
  const zoom = chosen ?? fitted;
  const template = open && templateOf(op, w, open.name);
  const loop = open?.loop;
  const group = !loop && open?.type === 'step-group';

  return (
    <div className="op-graph">
      <div className="op-graph-canvas" ref={canvas} style={{ height: Math.min(tallest, size.height * zoom) }}>
        <PipelineGraph
          name={w.cluster}
          steps={steps}
          spec={specOf(templateSteps(op))}
          mode={workflowMode(op)}
          subMode={subStepMode(op)}
          zoom={zoom}
          selected={openName}
          selectGroups
          startClosed
          badge={(s) => badgeOf(op, w.cluster, s)}
          marks={(s) => {
            const impact = templateOf(op, w, s.name)?.meta?.impact;
            const children = childrenOf(w, s.name);
            const held = isHeld(op, w.cluster, s.name);
            const failed = children.find((c) => c.phase === 'Failed');
            return (impact && impact !== 'Safe') || children.length || held ? (
              <>
                <ImpactTag impact={impact} />
                {held && (
                  <span>
                    {op.status.approval?.approvals?.length || 0} <Translation>of</Translation>{' '}
                    {op.status.approval?.needed || 1} <Translation>approvals</Translation>
                  </span>
                )}
                {children.length > 0 && (
                  <span className={`op-graph-children tone-${phaseTone((failed || children[0]).phase)}`}>
                    <span className="status-dot" />
                    {children.length === 1 ? children[0].template : `${children.length} Operations`}
                  </span>
                )}
              </>
            ) : null;
          }}
          onNodeClick={(s) => setOpen(s.name)}
        />
        <div className="op-graph-zoom">
          <Button size="small" title="Zoom Out" onClick={() => setChosen(Math.max(0.3, zoom - 0.1))}>
            <AiOutlineMinus />
          </Button>
          <Button size="small" title="Zoom In" onClick={() => setChosen(Math.min(1.5, zoom + 0.1))}>
            <AiOutlinePlus />
          </Button>
        </div>
      </div>
      {open && (
        <div className="op-graph-detail">
          <div className="op-graph-detail-head">
            <strong>{open.alias || open.name}</strong>
            <ImpactTag impact={template?.meta?.impact} />
            <StatusBadge {...badgeOf(op, w.cluster, open)} />
            <Button text onClick={() => setOpen(undefined)} title="Close">
              <AiOutlineClose />
            </Button>
          </div>
          {loop && <LoopItems key={open.name} op={op} w={w} step={open} template={template} />}
          {group && (
            <div className="op-nested" key={open.name}>
              <Steps
                op={op}
                w={w}
                steps={(open.subSteps || []) as WorkflowStepStatus[]}
                mode={subStepMode(op, template)}
              />
            </div>
          )}
          {!loop && !group && <Children op={op} w={w} step={open.name} />}
          {!loop && !group && <StepDetails op={op} w={w} step={open} />}
        </div>
      )}
    </div>
  );
};
