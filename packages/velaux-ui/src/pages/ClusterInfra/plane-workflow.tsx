import { Button, Dialog, Message } from '@alifd/next';
import React, { useState } from 'react';

import type { WorkflowStepStatus } from '@velaux/data';
import { actOnPlaneWorkflow } from '../../api/clusterInfra';
import type { Placed, PlaneWorkflowAction } from '../../api/clusterInfra';
import Permission from '../../components/Permission';
import PipelineGraph from '../../components/PipelineGraph';
import { runMode } from '../../components/PipelineGraph/dependencies';
import { stepStatus } from '../../components/PipelineGraph/status';
import { Translation } from '../../components/Translation';
import { locale } from '../../utils/locale';
import { ago, took, when } from '../Operations/model';
import type { TemplateStep } from '../Operations/types';
import { planeWorkflowState, stepsOf, waitingIn, workflowOver } from './model';
import { Badge, Fact, FitGraph, Heads, Section, t } from './shared';
import type { PlaneWorkflow } from './types';

const asks: Partial<Record<PlaneWorkflowAction, { title: string; content: string }>> = {
  restart: { title: 'Restart the Workflow', content: 'Every step runs again.' },
  terminate: { title: 'Terminate the Workflow', content: 'Remaining steps are skipped.' },
};

// WrittenSteps is a workflow as it is written, where there is no run of it to show.
export const WrittenSteps = ({ name, steps, mode }: { name: string; steps: TemplateStep[]; mode: string }) => (
  <div className="row-list">
    <FitGraph>
      {(zoom) => (
        <PipelineGraph
          name={name}
          steps={steps.map((s) => ({ ...s, id: s.name, phase: 'succeeded' })) as unknown as WorkflowStepStatus[]}
          spec={steps as any}
          mode={runMode(mode)}
          zoom={zoom}
          badge={() => undefined}
          onNodeClick={() => undefined}
        />
      )}
    </FitGraph>
  </div>
);

// PlaneWorkflowOf is the steps that set a plane up on a cluster, how far they have got, and what may be done to them.
export const PlaneWorkflowOf = (props: {
  at: Placed;
  plane: string;
  workflow?: PlaneWorkflow;
  reload: () => Promise<void>;
}) => {
  const { at, plane, workflow: w, reload } = props;
  const [picked, setPicked] = useState<string>();
  const [asked, setAsked] = useState<PlaneWorkflowAction>();
  const steps = w ? stepsOf(w) : [];
  if (!w || !steps.length) {
    return <div className="ci-none">{t('The workflow has not started yet')}</div>;
  }
  const act = async (action: PlaneWorkflowAction) => {
    setAsked(action);
    try {
      await actOnPlaneWorkflow(at, plane, action);
      await reload();
    } catch (e: any) {
      Message.error(e?.Message || t('Could not save the change'));
    }
    setAsked(undefined);
  };
  const button = (action: PlaneWorkflowAction, label: string) => (
    <Permission request={{ resource: `cluster:${at.of === 'clusters' ? at.name : '*'}`, action: 'update' }} project="">
      <Button
        type={action === 'resume' ? 'primary' : 'normal'}
        warning={action === 'terminate'}
        loading={asked === action || w.requested === action}
        disabled={!!asked || (!!w.requested && action !== 'terminate')}
        data-action={action}
        onClick={() => {
          const ask = asks[action];
          ask
            ? Dialog.confirm({
                title: `${t(ask.title)}?`,
                content: t(ask.content),
                locale: locale().Dialog,
                onOk: () => {
                  act(action);
                },
              })
            : act(action);
        }}
      >
        <Translation>{label}</Translation>
      </Button>
    </Permission>
  );
  const over = workflowOver(w);
  const waiting = waitingIn(w);
  return (
    <>
      {w.suspend && !over && (
        <div className="op-held tone-suspended">
          <div className="op-held-head">
            <span className="op-held-title">
              {waiting ? (
                <>
                  <Translation>Waiting for approval at</Translation> {waiting.alias || waiting.name}
                </>
              ) : (
                <Translation>Waiting for approval</Translation>
              )}
            </span>
            {waiting?.firstExecuteTime && <span className="op-held-aside">{ago(waiting.firstExecuteTime)}</span>}
          </div>
          {(waiting?.message || w.message) && <p>{waiting?.message || w.message}</p>}
          <div className="op-held-actions">{button('resume', 'Approve')}</div>
        </div>
      )}
      <div className="environment-bar ci-workflow-bar">
        <dl className="op-facts ci-facts">
          <Fact label="Status">
            <Badge state={planeWorkflowState(w)} />
          </Fact>
          <Fact label="Started">{w.startTime ? when(w.startTime) : '-'}</Fact>
          <Fact label="Took">{w.startTime && w.endTime ? took(w.startTime, w.endTime) : '-'}</Fact>
          {!w.suspend && w.message && <Fact label="Message">{w.message}</Fact>}
        </dl>
        {over ? button('restart', 'Restart') : w.startTime && button('terminate', 'Terminate')}
      </div>
      <div className="row-list">
        <FitGraph>
          {(zoom) => (
            <PipelineGraph
              name={plane}
              steps={steps}
              spec={w.spec as any}
              mode={runMode(w.mode)}
              zoom={zoom}
              selected={picked}
              onNodeClick={(s) => setPicked(s.id === picked ? undefined : s.id)}
            />
          )}
        </FitGraph>
      </div>
      <Section title="Steps">
        <div className="row-list ci-plane-steps">
          <Heads of={['Step', 'Type', 'Status', 'Started', 'Took', 'Message']} />
          {steps.map((s) => (
            <div className={`row-list-row ${s.id === picked ? 'expanded' : ''}`} key={s.id} data-step={s.name}>
              <div className="row-list-main">
                <span className="row-list-title">{s.alias || s.name}</span>
                <span className="row-list-type">{s.type}</span>
                <span>
                  <Badge state={stepStatus(s)} />
                </span>
                <span className="row-list-muted">{s.firstExecuteTime ? when(s.firstExecuteTime) : '-'}</span>
                <span className="row-list-muted">
                  {s.firstExecuteTime && s.phase !== 'running' && s.phase !== 'suspending'
                    ? took(s.firstExecuteTime, s.lastExecuteTime)
                    : '-'}
                </span>
                <span className={s.phase === 'failed' ? 'op-error' : 'row-list-type'}>{s.message}</span>
              </div>
            </div>
          ))}
        </div>
      </Section>
    </>
  );
};
