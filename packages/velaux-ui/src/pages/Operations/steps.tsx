import { Button, Input } from '@alifd/next';
import { Link } from 'dva/router';
import React, { useState } from 'react';
import { AiOutlineDown, AiOutlineRight } from 'react-icons/ai';
import { BsArrowRepeat, BsCollection } from 'react-icons/bs';

import type { WorkflowStepStatus } from '@velaux/data';
import { groupOpensItself } from '../../components/PipelineGraph/dependencies';
import { loopProgress } from '../../components/PipelineGraph/loop';
import { stepStatus } from '../../components/PipelineGraph/status';
import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import { Logs } from './logs';
import type { Item, ItemState } from './model';
import {
  badgeOf,
  clock,
  impactTone,
  isHeld,
  itemsOf,
  itemState,
  operationLink,
  phaseTone,
  stepsOf,
  subStepMode,
  templateOf,
  templateSteps,
  took,
  waitingOn,
  workflowMode,
} from './model';
import type { Impact, Operation, OperationWorkflow, StepMode, StepStatus, TemplateStep } from './types';

// ImpactTag marks a step that is more than Safe.
export const ImpactTag = (props: { impact?: Impact; always?: boolean }) =>
  !props.always && (!props.impact || props.impact === 'Safe') ? null : (
    <span className={`op-impact tone-${impactTone(props.impact)}`}>
      <Translation>{props.impact || 'Safe'}</Translation>
    </span>
  );

export type Run = { op: Operation; w: OperationWorkflow };

export const childrenOf = (w: OperationWorkflow, step: string) => (w.children || []).filter((c) => c.step === step);

// Children are the Operations a step started, each a link.
export const Children = ({ op, w, step }: Run & { step: string }) => (
  <>
    {childrenOf(w, step).map((c) => (
      <div key={c.name} className="op-child">
        <span className="op-child-name">
          <Link to={operationLink(op, c.name)} title={c.name}>
            {c.template}
          </Link>{' '}
          <Translation>on</Translation> {c.component}
          {c.cluster !== w.cluster && (
            <>
              {' '}
              <Translation>in</Translation> {c.cluster}
            </>
          )}
          {c.message && <span className="op-error">{c.message}</span>}
        </span>
        <StatusBadge tone={phaseTone(c.phase)} label={c.phase || 'Not Started'} />
      </div>
    ))}
  </>
);

// StepDetails is what there is to know of one step, in the list and beside the graph alike.
export const StepDetails = ({ op, w, step }: Run & { step: WorkflowStepStatus }) => {
  const template = templateOf(op, w, step.name);
  const attempts = (step as unknown as StepStatus).attempts || [];
  const approval = isHeld(op, w.cluster, step.name) ? op.status.approval : undefined;
  return (
    <div className="op-step-detail">
      {template?.meta?.description && <p>{template.meta.description}</p>}
      {approval && (
        <p>
          {approval.approvals?.length || 0} <Translation>of</Translation> {approval.needed || 1}{' '}
          <Translation>approvals given</Translation>
          {approval.approvals?.length ? `: ${approval.approvals.map((a) => a.by).join(', ')}` : ''}
        </p>
      )}
      {step.message && !childrenOf(w, step.name).some((c) => c.message) && (
        <p className={step.phase === 'failed' ? 'op-error' : ''}>{step.message}</p>
      )}
      {template?.if && (
        <p>
          <Translation>Runs only if</Translation> <code>{template.if}</code>
        </p>
      )}
      <div className="op-step-facts">
        <Translation>Step</Translation> <code>{step.name}</code> · <Translation>Type</Translation>{' '}
        <code>{step.type}</code>
      </div>
      {attempts.length > 1 && (
        <div className="op-tries">
          {[...attempts].reverse().map((a) => (
            <div key={a.attemptNumber}>
              <span>
                <Translation>Attempt</Translation> {a.attemptNumber}
              </span>
              <span className="row-list-muted">{clock(a.startTime)}</span>
              <StatusBadge {...stepStatus({ phase: a.phase })} />
            </div>
          ))}
        </div>
      )}
      <Logs op={op} w={w} step={step} />
    </div>
  );
};

const Tag = (props: { loop?: boolean }) => (
  <span className={`op-kind ${props.loop ? 'loop' : ''}`}>
    {props.loop ? <BsArrowRepeat /> : <BsCollection />}
    <Translation>{props.loop ? 'Loop' : 'Group'}</Translation>
  </span>
);

const time = (step: { phase?: string; firstExecuteTime?: string; lastExecuteTime?: string }) =>
  step.phase && !['pending', 'skipped'].includes(step.phase) && step.firstExecuteTime
    ? took(step.firstExecuteTime, step.phase === 'running' ? undefined : step.lastExecuteTime)
    : '';

// Row is one line of the list, opening to what is under it.
const Row = (props: {
  name: React.ReactNode;
  note?: React.ReactNode;
  below?: React.ReactNode;
  aside?: React.ReactNode;
  badge: { tone: any; label: string };
  time?: string;
  dim?: boolean;
  open: boolean;
  onToggle: () => void;
  under?: React.ReactNode;
  children?: React.ReactNode;
}) => (
  <div className={`op-step ${props.open ? 'open' : ''} ${props.dim ? 'waiting' : ''}`}>
    <div className="op-step-main" onClick={props.onToggle}>
      <span className="row-list-chevron">{props.open ? <AiOutlineDown /> : <AiOutlineRight />}</span>
      <span className="op-step-name">
        <span>{props.name}</span>
        {props.note && <span className="op-step-note">{props.note}</span>}
        {props.below && <span className="op-step-below">{props.below}</span>}
      </span>
      <span className="op-step-time">
        {props.aside}
        {props.time && <span>{props.time}</span>}
      </span>
      <StatusBadge {...props.badge} />
    </div>
    {props.under}
    {props.open && props.children}
  </div>
);

const itemBadges: Record<ItemState, { tone: any; label: string }> = {
  failed: { tone: 'failed', label: 'Failed' },
  running: { tone: 'progressing', label: 'Running' },
  waiting: { tone: 'neutral', label: 'Not Started' },
  skipped: { tone: 'neutral', label: 'Skipped' },
  succeeded: { tone: 'healthy', label: 'Succeeded' },
};

const ItemRow = ({ op, w, item, group }: Run & { item: Item; group?: TemplateStep }) => {
  const s = itemState(item);
  const [open, setOpen] = useState(!!group && (s === 'failed' || s === 'running'));
  const [pass] = item.passes;
  const last = item.passes[item.passes.length - 1];
  return (
    <Row
      name={item.label}
      note={
        <>
          <Translation>item</Translation> {item.index}
        </>
      }
      badge={itemBadges[s]}
      time={
        pass?.firstExecuteTime
          ? took(pass.firstExecuteTime, s === 'running' ? undefined : last.lastExecuteTime || pass.lastExecuteTime)
          : ''
      }
      dim={s === 'waiting' || s === 'skipped'}
      open={open}
      onToggle={() => setOpen(!open)}
      under={!group && <Children op={op} w={w} step={pass.name} />}
    >
      {group ? (
        <div className="op-nested">
          <Steps op={op} w={w} steps={item.passes} mode={subStepMode(op, group)} />
        </div>
      ) : (
        <StepDetails op={op} w={w} step={pass} />
      )}
    </Row>
  );
};

// batch is how many items of a state show before asking for more; past searchable items, a loop can be searched.
const batch = 10;
const searchable = 20;
const order: ItemState[] = ['failed', 'running', 'waiting', 'skipped', 'succeeded'];
const words: Record<ItemState, string> = {
  failed: 'failed',
  running: 'running',
  waiting: 'not started',
  skipped: 'skipped',
  succeeded: 'succeeded',
};

const ItemGroup = (props: Run & { state: ItemState; items: Item[]; group?: TemplateStep; folded: boolean }) => {
  const { state: s, items } = props;
  const [shown, setShown] = useState(props.folded ? 0 : batch);
  const left = items.length - shown;
  return (
    <>
      {items.slice(0, shown).map((i) => (
        <ItemRow key={i.index} op={props.op} w={props.w} item={i} group={props.group} />
      ))}
      {left > 0 && (
        <div className="op-more" data-more={s}>
          <span className={`op-more-dot tone-${itemBadges[s].tone}`} />
          <span>
            {left} {shown > 0 && <Translation>more</Translation>} <Translation>{words[s]}</Translation>
          </span>
          <Button text type="primary" onClick={() => setShown(shown + batch)}>
            <Translation>{shown > 0 && left > batch ? `Show ${batch} More` : 'Show'}</Translation>
          </Button>
        </div>
      )}
    </>
  );
};

// LoopItems is a loop's items, what needs looking at first: failed, running, not started. What succeeded is folded away.
export const LoopItems = ({ op, w, step, template }: Run & { step: WorkflowStepStatus; template?: TemplateStep }) => {
  const [query, setQuery] = useState('');
  const items = itemsOf(step, template);
  if (items.length === 0) {
    return null;
  }
  const matching = items.filter((i) => i.label.toLowerCase().includes(query.toLowerCase()));
  return (
    <div className="op-nested">
      {step.message && step.phase === 'failed' && <p className="op-nested-message op-error">{step.message}</p>}
      {items.length > searchable && (
        <div className="op-nested-search">
          <Input hasClear placeholder="Search Items" value={query} onChange={(v: string) => setQuery(v)} />
        </div>
      )}
      {matching.length === 0 && (
        <div className="op-more">
          <Translation>No items match</Translation>
        </div>
      )}
      {order.map((s) => {
        const of = matching.filter((i) => itemState(i) === s);
        return of.length === 0 ? null : (
          <ItemGroup
            key={s + (query ? '-found' : '')}
            op={op}
            w={w}
            state={s}
            items={of}
            group={template?.subSteps && template}
            folded={!query && s === 'succeeded'}
          />
        );
      })}
    </div>
  );
};

const StepRow = ({ op, w, step, waits }: Run & { step: WorkflowStepStatus; waits?: string[] }) => {
  const template = templateOf(op, w, step.name);
  const items = step.loop ? itemsOf(step, template) : [];
  const nested = !!step.loop || step.type === 'step-group';
  const [open, setOpen] = useState(
    nested ? groupOpensItself(step) : step.phase === 'failed' || isHeld(op, w.cluster, step.name)
  );
  const badge = badgeOf(op, w.cluster, step);
  const progress = loopProgress(items);
  const reached = !!step.phase && step.phase !== 'pending' && step.phase !== 'skipped';
  const unknown = step.loop && items.length === 0 && step.phase !== 'skipped';
  return (
    <Row
      name={
        <>
          {step.alias || step.name} {nested && <Tag loop={!!step.loop} />}
          <ImpactTag impact={template?.meta?.impact} />
        </>
      }
      note={
        items.length > 0 && (
          <>
            {items.length} <Translation>{items.length === 1 ? 'item' : 'items'}</Translation>,{' '}
            <Translation>{step.loop?.mode === 'DAG' ? 'all at once' : 'one at a time'}</Translation>
          </>
        )
      }
      below={
        (waits?.length || unknown) && (
          <>
            {waits?.length ? (
              <>
                <Translation>Waits for</Translation> {waits.join(', ')}
              </>
            ) : null}
            {waits?.length && unknown ? ' · ' : ''}
            {unknown && <Translation>Items not known yet</Translation>}
          </>
        )
      }
      aside={
        items.length > 0 ? (
          <span>
            {progress.done} <Translation>of</Translation> {progress.total} <Translation>done</Translation>
          </span>
        ) : (
          step.type === 'step-group' &&
          !step.loop && (
            <span>
              {step.subSteps?.length} <Translation>steps</Translation>
            </span>
          )
        )
      }
      badge={badge}
      time={badge.label === 'Needs Checking' ? '' : time(step)}
      dim={!reached && badge.tone !== 'suspended'}
      open={open}
      onToggle={() => setOpen(!open)}
      under={!nested && <Children op={op} w={w} step={step.name} />}
    >
      {items.length > 0 ? (
        <LoopItems op={op} w={w} step={step} template={template} />
      ) : nested && !step.loop ? (
        <div className="op-nested">
          <Steps op={op} w={w} steps={step.subSteps as WorkflowStepStatus[]} mode={subStepMode(op, template)} />
        </div>
      ) : (
        <StepDetails op={op} w={w} step={step} />
      )}
    </Row>
  );
};

export const Steps = ({ op, w, steps, mode }: Run & { steps: WorkflowStepStatus[]; mode: StepMode }) => {
  const waits = waitingOn(
    steps,
    steps.map((s) => ({ ...(templateOf(op, w, s.name) as TemplateStep), name: s.name })),
    mode
  );
  return (
    <>
      {steps.map((s) => (
        <StepRow key={s.name} op={op} w={w} step={s} waits={waits.get(s.name)} />
      ))}
    </>
  );
};

// StepList is a cluster's steps as rows.
export const StepList = ({ op, w }: Run) =>
  templateSteps(op).length === 0 ? (
    <p className="op-no-steps">
      <Translation>Its steps show here once it starts.</Translation>
    </p>
  ) : (
    <Steps op={op} w={w} steps={stepsOf(op, w)} mode={workflowMode(op)} />
  );
