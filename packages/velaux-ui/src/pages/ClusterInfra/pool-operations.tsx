import { Button, Select } from '@alifd/next';
import { Link } from 'dva/router';
import React, { useState } from 'react';

import type { Placed } from '../../api/clusterInfra';
import { getOperation } from '../../api/operation';
import { Translation } from '../../components/Translation';
import { translated } from '../../extends/ExpressionEditor/translated';
import { usePolled } from '../../utils/polling';
import { ActButton, useActs } from '../Operations/actions';
import { operationLink, points, state } from '../Operations/model';
import { RestartDialog } from '../Operations/restart';
import { messageOf, sentence } from '../Operations/restarts';
import { SkipDialog } from '../Operations/skip';
import { lost, Refused } from '../Operations/state';
import type { Operation, Point } from '../Operations/types';
import { askDelete, asYAML, CodeField, EditDialog, Field, fromYAML, RowEdit, TextField } from './editing';
import { blank, suggestParameters } from './edits';
import { waitedFor } from './model';
import { isDuration, shortDuration } from './pool-edits';
import { Badge, Heads, Section, t } from './shared';
import type { PoolOperation, PoolRun, WrittenPoolOperation } from './types';

const OperationDialog = (props: {
  operation?: WrittenPoolOperation;
  labels?: Record<string, string>;
  onSave: (o: WrittenPoolOperation) => Promise<unknown>;
  onClose: () => void;
}) => {
  const was = props.operation;
  const [when, setWhen] = useState<Point>(was?.when || 'join');
  const [template, setTemplate] = useState(was?.template || '');
  const [account, setAccount] = useState(was?.serviceAccountName || '');
  const [timeout, setTimeout] = useState(shortDuration(was?.timeout) || '');
  const [parameters, setParameters] = useState(asYAML(was?.parameters));
  const [tried, setTried] = useState(false);
  const given = fromYAML(parameters);
  const needs = (v: string) => tried && !v.trim() && 'This field is required.';
  const badTimeout = !!timeout.trim() && !isDuration(timeout);
  return (
    <EditDialog
      title={was ? 'Edit Operation' : 'New Operation'}
      onSave={async () => {
        setTried(true);
        if (!template.trim() || !account.trim() || badTimeout || !given) {
          throw { Message: t('Check the highlighted fields') };
        }
        await props.onSave({
          when,
          template: template.trim(),
          serviceAccountName: account.trim(),
          ...(!blank(given) && { parameters: given }),
          ...(timeout.trim() && { timeout: timeout.trim() }),
        });
      }}
      onClose={props.onClose}
    >
      <Field label="When" required>
        <Select
          value={when}
          style={{ width: '100%' }}
          aria-label="When"
          dataSource={Object.entries(points).map(([value, label]) => ({ value, label: t(label) }))}
          onChange={(v: Point) => setWhen(v)}
        />
      </Field>
      <TextField
        label="Operation Template"
        required
        value={template}
        onChange={setTemplate}
        error={needs(template)}
        help={t("In the pool's namespace or vela-system")}
      />
      <TextField
        label="Service Account"
        required
        value={account}
        onChange={setAccount}
        error={needs(account)}
        help={t("In the pool's namespace")}
      />
      <TextField
        label="Timeout"
        value={timeout}
        onChange={setTimeout}
        placeholder="10m"
        error={badTimeout && 'A duration, such as 10m or 1h30m'}
      />
      <Field
        label="Operation Parameters"
        wide
        error={!given && 'This is not valid YAML'}
        help={
          <>
            {t('Such as')} <code>$(context.cluster.name)</code>
          </>
        }
      >
        <CodeField
          language="yaml"
          value={parameters}
          onChange={setParameters}
          suggest={(before) => translated(suggestParameters(before, props.labels))}
        />
      </Field>
    </EditDialog>
  );
};

const shown = (o: WrittenPoolOperation): PoolOperation => ({
  when: o.when,
  template: o.template,
  serviceAccount: o.serviceAccountName,
  timeout: o.timeout,
  sets: Object.keys(o.parameters || {}).sort(),
});

// LifecycleOperations are the Operations that each cluster of a pool waits for. They can be changed where written is there,
// which has what of holds back.
export const LifecycleOperations = (props: {
  of?: PoolOperation[];
  written?: WrittenPoolOperation[];
  // labels are those that the pool gives its clusters.
  labels?: Record<string, string>;
  onSave?: (all: WrittenPoolOperation[]) => Promise<unknown>;
}) => {
  const { written, onSave } = props;
  // open is the place of the one in the dialog, which for a new one is after the last.
  const [open, setOpen] = useState<number>();
  const edits = !!onSave && !!written;
  const all = written?.map(shown) || props.of || [];
  if (!all.length && !edits) {
    return null;
  }
  return (
    <Section
      title="Lifecycle Operations"
      aside={
        edits && (
          <Button onClick={() => setOpen(all.length)} data-add="operation">
            <Translation>New Operation</Translation>
          </Button>
        )
      }
    >
      {all.length ? (
        <div className={`row-list ci-pool-operations ${edits ? 'editable' : ''}`}>
          <Heads
            of={['When', 'Operation Template', 'Service Account', 'Timeout', 'Parameters', ...(edits ? [''] : [])]}
          />
          {all.map((o, i) => (
            <div className="row-list-row" key={i} data-operation={`${o.when}/${o.template}`}>
              <div className="row-list-main">
                <span>{t(points[o.when])}</span>
                <span className="row-list-title">{o.template}</span>
                <span>{o.serviceAccount}</span>
                <span>{shortDuration(o.timeout) || <span className="row-list-muted">{t('None')}</span>}</span>
                <span className="row-list-type">{o.sets?.join(', ') || '-'}</span>
                {edits && (
                  <RowEdit
                    name={`${o.when}/${o.template}`}
                    onEdit={() => setOpen(i)}
                    onDelete={() =>
                      askDelete(
                        o.template,
                        () => onSave!(written!.filter((_, j) => j !== i)),
                        t('Clusters no longer wait for it.')
                      )
                    }
                  />
                )}
              </div>
            </div>
          ))}
        </div>
      ) : (
        <div className="ci-none">{t('No operations')}</div>
      )}
      {edits && open !== undefined && (
        <OperationDialog
          operation={written![open]}
          labels={props.labels}
          onSave={(o) => onSave!([...written!.slice(0, open), o, ...written!.slice(open + 1)])}
          onClose={() => setOpen(undefined)}
        />
      )}
    </Section>
  );
};

const runState = (r: PoolRun) =>
  r.result === 'Refused'
    ? { tone: 'failed' as const, label: 'Could Not Start' }
    : { tone: r.result === 'Failed' ? ('failed' as const) : ('progressing' as const), label: r.result || 'Running' };

const WaitRow = (props: { run: PoolRun; op?: Operation; children?: React.ReactNode; to?: string }) => {
  const { run, op, to } = props;
  const is = op ? state(op) : runState(run);
  return (
    <div className="ci-waits" data-waits={run.operation || run.template}>
      <span>{t(points[run.when])}</span>
      {to ? <Link to={to}>{op?.spec.template || run.template}</Link> : <span>{run.template}</span>}
      <Badge state={is} />
      <span className="row-list-type ci-waits-message">{op ? messageOf(op) : sentence(run.message || '')}</span>
      {props.children}
    </div>
  );
};

const Acting = ({ run, op, to, reload }: { run: PoolRun; op: Operation; to: string; reload: () => Promise<void> }) => {
  const { failure, ...acts } = useActs(op, reload);
  const [asking, setAsking] = useState<'restart' | 'skip'>();
  const close = () => setAsking(undefined);
  return (
    <>
      <WaitRow run={run} op={op} to={to}>
        <span className="ci-waits-actions">
          <ActButton op={op} acts={acts} action="restart" label="Restart" onClick={() => setAsking('restart')} />
          <ActButton op={op} acts={acts} action="skip" label="Skip" onClick={() => setAsking('skip')} />
        </span>
      </WaitRow>
      <Refused failure={asking ? undefined : failure} />
      {asking === 'skip' && <SkipDialog op={op} failure={failure} onSkip={() => acts.ask('skip')} onClose={close} />}
      {asking === 'restart' && (
        <RestartDialog
          op={op}
          failure={failure}
          onRestart={(request) => acts.ask('restart', request)}
          onClose={close}
        />
      )}
    </>
  );
};

const Started = ({ on, run, reload }: { on: Placed; run: PoolRun; reload: () => Promise<void> }) => {
  const read = usePolled(`${on.of}/${on.namespace}/${on.name}/${run.operation}`, {
    load: () => getOperation('', run.operation!, on),
    every: 10 * 1000,
    going: () => true,
    gone: lost,
  });
  const to = operationLink({ on, env: '' }, run.operation!);
  return read.data ? (
    <Acting
      run={run}
      op={read.data}
      to={to}
      reload={() => Promise.all([read.reload(), reload()]).then(() => undefined)}
    />
  ) : (
    <WaitRow run={run} to={to} />
  );
};

// WaitsFor is the Operation that a cluster waits for, its pool's or the platform's, with what may be done about it. on is whose page it is on.
export const WaitsFor = (props: { on: Placed; runs?: PoolRun[]; reload: () => Promise<void> }) => {
  const run = waitedFor(props.runs);
  if (!run) {
    return null;
  }
  return run.operation && run.result !== 'Refused' ? (
    <Started key={run.operation} on={props.on} run={run} reload={props.reload} />
  ) : (
    <WaitRow run={run} />
  );
};
