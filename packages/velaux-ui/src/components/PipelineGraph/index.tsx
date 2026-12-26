import React from 'react';
import Draggable from 'react-draggable';

import type { WorkflowStepStatus } from '@velaux/data';

import type { Tone } from '../StatusBadge';
import './index.less';
import { LoopStep, mostLanes } from './components/loop-step';
import type { GroupLabel } from './components/step';
import { Step } from './components/step';
import type { SpecStep } from './dependencies';
import { groupMode, groupOpensItself, stepEdges } from './dependencies';
import { StepEdges, stepWidth, useStepLayout } from './layout';
import { laneSpec, loopLanes } from './loop';
import { stepReached } from './status';

type GroupSpec = SpecStep & {
  type?: string;
  alias?: string;
  mode?: string;
  subSteps?: Array<SpecStep & { type: string; alias?: string }>;
  forEach?: { items?: unknown; from?: string };
};

type StepGraphProps = {
  name?: string;
  steps?: WorkflowStepStatus[];
  // spec and mode are the workflow the run follows, which its edges come from;
  // subMode is how a group's sub-steps run unless the group names its own.
  spec?: GroupSpec[];
  mode: 'StepByStep' | 'DAG';
  subMode?: 'StepByStep' | 'DAG';
  // selected is the id of the step whose details are open.
  selected?: string;
  // actions are drawn under a step waiting for approval.
  actions?: (step: WorkflowStepStatus) => React.ReactNode;
  onNodeClick: (step: WorkflowStepStatus) => void;
  // badge replaces a step's status, or leaves it out where it gives none, and marks are drawn under it, where given.
  badge?: (step: WorkflowStepStatus) => { tone: Tone; label: string } | undefined;
  marks?: (step: WorkflowStepStatus) => React.ReactNode;
  // groupLabel is what a group is, where it is not a step group. Its marks are then drawn too.
  groupLabel?: GroupLabel;
  // selectGroups makes a click on a group or a loop select it, as on a step.
  selectGroups?: boolean;
  // startClosed draws every group and loop as a summary until someone opens it.
  startClosed?: boolean;
  // onResize tells the graph drawing this one, inside an open group, that it
  // changed size.
  onResize?: () => void;
};

type PipelineGraphProps = StepGraphProps & { zoom: number };

// StepGraph draws steps left to right by what they wait on: a step sits right
// of every step it depends on, and steps that do not wait on each other share a
// column. An open step group draws its sub-steps the same way, inside it, and an
// open loop draws each item's passes the same way, a lane per item.
const StepGraph = (props: StepGraphProps) => {
  const { steps = [], spec, mode, subMode = 'DAG', name, selected, actions, onNodeClick, onResize } = props;
  const { badge, marks, selectGroups, startClosed, groupLabel } = props;
  // opened holds the groups someone opened or closed; the rest follow
  // groupOpensItself.
  const [opened, setOpened] = React.useState<Record<string, boolean>>({});
  const [, setNestedResizes] = React.useState(0);
  const edges = stepEdges(steps, spec, mode);
  const layout = useStepLayout(
    steps.map((s) => s.name),
    edges,
    onResize
  );
  const byName = new Map(steps.map((s) => [s.name, s]));
  const specOf = new Map((spec || []).map((s) => [s.name, s]));
  const nestedResized = React.useCallback(() => setNestedResizes((n) => n + 1), []);

  return (
    <div ref={layout.container} className="run-graph" style={layout.size}>
      <StepEdges
        layout={layout}
        edges={edges}
        className={(e) => {
          const target = byName.get(e.to);
          return target && stepReached(target) ? 'workflow-connector reached' : 'workflow-connector';
        }}
      />
      {steps.map((step) => {
        const group = step.type == 'step-group';
        const looped = !!step.loop;
        const lanes = looped
          ? loopLanes(
              step,
              specOf.get(step.name) && { ...specOf.get(step.name)!, type: specOf.get(step.name)!.type || step.type }
            )
          : [];
        const open =
          (group || looped) &&
          lanes.length <= mostLanes &&
          (opened[step.name] ?? (!startClosed && groupOpensItself(step)));
        // A group put in place of a written step brings what it holds as that is written.
        const groupSpec = (step as { written?: GroupSpec }).written || specOf.get(step.name);
        const bodyMode = groupMode(groupSpec?.mode, undefined, subMode);
        return (
          <div
            key={name + step.name}
            className="workflow-step"
            data-step-key={step.name}
            style={layout.place(step.name)}
          >
            {looped ? (
              <LoopStep
                step={step}
                lanes={lanes}
                width={stepWidth}
                badge={badge}
                marks={marks}
                selected={selected}
                onSelect={selectGroups ? () => onNodeClick(step) : undefined}
                open={open}
                onToggle={() => setOpened({ ...opened, [step.name]: !open })}
                lane={(lane) => (
                  <StepGraph
                    name={`${name}/${step.name}/${lane.index}`}
                    steps={lane.passes}
                    spec={group ? laneSpec(step.name, lane.key, groupSpec?.subSteps || []) : undefined}
                    mode={group ? bodyMode : 'StepByStep'}
                    selected={selected}
                    actions={actions}
                    badge={badge}
                    marks={marks}
                    groupLabel={groupLabel}
                    selectGroups={selectGroups}
                    startClosed={startClosed}
                    onNodeClick={onNodeClick}
                    onResize={nestedResized}
                  />
                )}
              />
            ) : (
              <Step
                step={step}
                width={stepWidth}
                group={group}
                open={open}
                onToggle={() => setOpened({ ...opened, [step.name]: !open })}
                selected={selected}
                actions={actions}
                badge={badge}
                marks={marks}
                groupLabel={groupLabel?.(step)}
                selectGroups={selectGroups}
                onNodeClick={onNodeClick}
              >
                {open && (
                  <StepGraph
                    name={`${name}/${step.name}`}
                    steps={step.subSteps}
                    spec={groupSpec?.subSteps}
                    mode={bodyMode}
                    selected={selected}
                    actions={actions}
                    badge={badge}
                    marks={marks}
                    groupLabel={groupLabel}
                    selectGroups={selectGroups}
                    startClosed={startClosed}
                    onNodeClick={onNodeClick}
                    onResize={nestedResized}
                  />
                )}
              </Step>
            )}
          </div>
        );
      })}
    </div>
  );
};

// PipelineGraph is a run's steps on a canvas that drags and zooms. The zoom has an element of its own, as Draggable sets
// the canvas's transform.
const PipelineGraph = (props: PipelineGraphProps) => (
  <Draggable>
    <div className="run-canvas">
      <div className="run-scale" style={{ transform: `scale(${props.zoom})` }}>
        <StepGraph {...props} />
      </div>
    </div>
  </Draggable>
);

export default PipelineGraph;
