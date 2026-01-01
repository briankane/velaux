import { Button } from '@alifd/next';
import Ansi from 'ansi-to-react';
import React, { useEffect, useRef, useState } from 'react';
import { AiOutlineDown, AiOutlineRight } from 'react-icons/ai';

import type { WorkflowStepStatus } from '@velaux/data';
import { getStepLogs } from '../../api/operation';
import { Translation } from '../../components/Translation';
import { usePolled } from '../../utils/polling';
import { OutOfDate, Refused } from './state';
import type { ContainerLogs, Operation, OperationWorkflow, StepLogs } from './types';

export const hasLogs = (op: Operation, cluster: string, step: string) => !!op.logged?.[cluster]?.includes(step);

const Container = ({ c, named }: { c: ContainerLogs; named: boolean }) => {
  const box = useRef<HTMLDivElement>(null);
  // follow is whether the end of the log is on screen, and so is to stay there as it grows.
  const follow = useRef(true);
  useEffect(() => {
    if (box.current && follow.current) {
      box.current.scrollTop = box.current.scrollHeight;
    }
  }, [c.lines]);
  return (
    <div className="op-log">
      {named && (
        <div className="op-log-head">
          {[c.pod || 'KubeVela', c.container, c.cluster].filter(Boolean).join(' · ')}
        </div>
      )}
      {c.lines.length > 0 && (
        <div
          className="op-log-lines"
          ref={box}
          tabIndex={0}
          onScroll={({ currentTarget: t }) => (follow.current = t.scrollHeight - t.scrollTop - t.clientHeight < 8)}
        >
          {c.lines.map((line, i) => (
            <div key={i}>
              <Ansi useClasses>{line || ' '}</Ansi>
            </div>
          ))}
        </div>
      )}
      {c.unread ? (
        <div className="op-log-note">
          <Translation>These logs couldn&apos;t be read</Translation>: {c.unread}
        </div>
      ) : (
        c.lines.length === 0 && (
          <div className="op-log-note">
            <Translation>Nothing logged</Translation>
          </div>
        )
      )}
    </div>
  );
};

// ShownLogs is what a step logged. Only a web address is made a link, since the template says what it is.
export const ShownLogs = ({ logs }: { logs: StepLogs }) => (
  <>
    {logs.url && (
      <p>
        <Translation>Its logs are at</Translation>{' '}
        {/^https?:\/\//i.test(logs.url) ? (
          <a href={logs.url} target="_blank" rel="noopener noreferrer">
            {logs.url}
          </a>
        ) : (
          <code>{logs.url}</code>
        )}
      </p>
    )}
    {logs.containers.map((c) => (
      <Container key={`${c.cluster}/${c.pod}/${c.container}`} c={c} named={logs.containers.length > 1 || !!c.pod} />
    ))}
  </>
);

const Read = ({ op, w, step }: { op: Operation; w: OperationWorkflow; step: WorkflowStepStatus }) => {
  const running = step.phase === 'running';
  const { data, failure } = usePolled<StepLogs>(
    [op.metadata.name, w.cluster, step.name, step.phase, step.firstExecuteTime].join('/'),
    { load: () => getStepLogs(op, w.cluster, step.name), every: 5000, going: () => running, gone: (f) => !!f.code }
  );
  return (
    <>
      {data ? <OutOfDate failure={failure} /> : <Refused failure={failure} />}
      {data && <ShownLogs logs={data} />}
      {!data && !failure && (
        <div className="op-log-note">
          <Translation>Reading the logs</Translation>
        </div>
      )}
    </>
  );
};

// Logs are a step's logs, read once they are asked for and again while it runs.
export const Logs = (props: { op: Operation; w: OperationWorkflow; step: WorkflowStepStatus }) => {
  const [open, setOpen] = useState(false);
  if (!hasLogs(props.op, props.w.cluster, props.step.name)) {
    return null;
  }
  return (
    <div className="op-logs">
      <Button text type="primary" data-action="logs" aria-expanded={open} onClick={() => setOpen(!open)}>
        {open ? <AiOutlineDown /> : <AiOutlineRight />}
        <Translation className="op-logs-label">Logs</Translation>
      </Button>
      {open && <Read {...props} />}
    </div>
  );
};
